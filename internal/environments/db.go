package environments

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

const (
	defaultDBMaxRows = 200
	maxDBRowsCap     = 1000
	defaultDBTimeout = 30 * time.Second
)

var (
	maxLocalPsqlStdoutBytes = 8 * 1024 * 1024 // 8 MiB
	maxLocalPsqlStderrBytes = 256 * 1024      // 256 KiB
)

var (
	metaCmdArgPattern = regexp.MustCompile(`^[A-Za-z0-9_.*"?-]+$`)

	readOnlyAllowedStarts = map[string]bool{
		"SELECT":  true,
		"WITH":    true,
		"EXPLAIN": true,
		"SHOW":    true,
		"TABLE":   true,
	}
	readOnlyBlockedKeywords = map[string]bool{
		"INSERT":   true,
		"UPDATE":   true,
		"DELETE":   true,
		"DROP":     true,
		"ALTER":    true,
		"TRUNCATE": true,
		"CREATE":   true,
		"GRANT":    true,
		"REVOKE":   true,
		"COPY":     true,
		"MERGE":    true,
		"VACUUM":   true,
		"REINDEX":  true,
		"CLUSTER":  true,
		"CALL":     true,
		"DO":       true,
	}
	readOnlyBlockedFunctions = map[string]bool{
		"PG_READ_FILE":               true,
		"PG_READ_BINARY_FILE":        true,
		"PG_LS_DIR":                  true,
		"PG_STAT_FILE":               true,
		"PG_WRITE_FILE":              true,
		"PG_TERMINATE_BACKEND":       true,
		"PG_CANCEL_BACKEND":          true,
		"PG_RELOAD_CONF":             true,
		"PG_ROTATE_LOGFILE":          true,
		"PG_LOGICAL_EMIT_MESSAGE":    true,
		"LO_IMPORT":                  true,
		"LO_EXPORT":                  true,
		"LO_UNLINK":                  true,
		"DBLINK":                     true,
		"DBLINK_EXEC":                true,
		"DBLINK_CONNECT":             true,
		"DBLINK_CONNECT_U":           true,
		"DBLINK_SEND_QUERY":          true,
		"DBLINK_GET_RESULT":          true,
		"DBLINK_IS_BUSY":             true,
		"DBLINK_DISCONNECT":          true,
		"DBLINK_OPEN":                true,
		"DBLINK_FETCH":               true,
		"QUERY_TO_XML":               true,
		"QUERY_TO_XML_AND_XMLSCHEMA": true,
		"QUERY_TO_XMLSCHEMA":         true,
		"TABLE_TO_XML":               true,
		"TABLE_TO_XML_AND_XMLSCHEMA": true,
		"SCHEMA_TO_XML":              true,
		"DATABASE_TO_XML":            true,
		"CURSOR_TO_XML":              true,
		"SETVAL":                     true,
		"NEXTVAL":                    true,
		"SET_CONFIG":                 true,
	}
)

// ValidateSQLSafety checks that a SQL query is non-empty, contains no multi-statement semicolon chains,
// rejects psql backslash meta-commands (except standalone single-line \d, \dt, \d+, \dt+ with safe args),
// and when readOnly is true only permits safe read-only statements without mutating keywords or functions.
func ValidateSQLSafety(sql string, readOnly bool) error {
	trimmed := strings.TrimSpace(sql)
	if trimmed == "" {
		return errors.New("SQL query is empty")
	}

	// Allow psql read-only meta-commands (\d, \dt, \d+, \dt+) ONLY as standalone single-line commands.
	if strings.HasPrefix(trimmed, `\`) {
		if strings.ContainsAny(sql, "\r\v\f") || strings.ContainsAny(trimmed, "\n;") || strings.Contains(trimmed, `\!`) {
			return errors.New("multi-line, chained, or shell psql meta-commands are not allowed")
		}
		fields := strings.Fields(trimmed)
		cmd := fields[0]
		if cmd == `\d` || cmd == `\dt` || cmd == `\d+` || cmd == `\dt+` {
			if len(fields) == 1 {
				return nil
			}
			if len(fields) == 2 && metaCmdArgPattern.MatchString(fields[1]) {
				return nil
			}
			return fmt.Errorf("invalid argument for psql meta-command %q", cmd)
		}
		if readOnly {
			return fmt.Errorf("psql meta-command %q is not permitted in read-only mode", cmd)
		}
		return fmt.Errorf("psql meta-command %q is not allowed", cmd)
	}

	stripped, quotedIdents, hasUnicodeIdent, trailingSemiIdx := scanSQLCommentsAndLiterals(trimmed)
	cleaned := strings.TrimSpace(stripped)
	if cleaned == "" {
		return errors.New("SQL query contains no executable statement")
	}

	// Reject any backslash outside comments/literals (blocks \!, \gexec, \copy, \o, \i, \w, \setenv, etc.).
	if strings.Contains(cleaned, `\`) {
		return errors.New("psql backslash meta-commands are not allowed")
	}

	// Reject multi-statement semicolon chains (allow at most one trailing semicolon
	// followed only by whitespace and closed comments).
	withoutTrailing := cleaned
	if trailingSemiIdx >= 0 {
		withoutTrailing = strings.TrimSpace(stripped[:trailingSemiIdx])
	}
	if strings.Contains(withoutTrailing, ";") {
		return errors.New("multiple SQL statements (semicolon chaining) are not allowed")
	}
	if withoutTrailing == "" {
		return errors.New("SQL query contains no executable statement")
	}

	if !readOnly {
		return nil
	}

	if hasUnicodeIdent {
		return errors.New(`Unicode-escaped identifiers (U&"...") are not allowed in read-only mode`)
	}

	tokens := tokenizeSQLIdentifiers(withoutTrailing)
	if len(tokens) == 0 {
		return errors.New("SQL query contains no recognizable SQL keyword")
	}

	first := strings.ToUpper(tokens[0])
	if !readOnlyAllowedStarts[first] {
		return fmt.Errorf("read-only mode only allows SELECT, WITH, EXPLAIN, SHOW, TABLE, \\d, or \\dt (got %q)", first)
	}

	for _, tok := range tokens {
		upper := strings.ToUpper(tok)
		if readOnlyBlockedKeywords[upper] {
			return fmt.Errorf("keyword %q is blocked in read-only mode", upper)
		}
		if readOnlyBlockedFunctions[upper] {
			return fmt.Errorf("function %q is blocked in read-only mode", upper)
		}
	}
	for _, ident := range quotedIdents {
		upper := strings.ToUpper(ident)
		if readOnlyBlockedFunctions[upper] {
			return fmt.Errorf("function %q is blocked in read-only mode", upper)
		}
	}
	return nil
}

// scanSQLCommentsAndLiterals removes SQL comments (-- and /* */) and replaces string literals
// ('...', E'...', U&'...', $$...$$) and quoted identifiers ("...", U&"...") with spaces so keyword,
// backslash, and semicolon scanning cannot be bypassed or triggered by literal contents. It also
// extracts unquoted double-quoted identifier names, reports Unicode-escaped identifiers (U&"..."),
// and returns trailingSemiIdx in stripped when there is exactly one semicolon followed only by
// whitespace, line comments, and properly closed block comments (otherwise -1).
func scanSQLCommentsAndLiterals(s string) (stripped string, quotedIdents []string, hasUnicodeIdent bool, trailingSemiIdx int) {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	semiCount := 0
	trailingSemiIdx = -1
	for i := 0; i < n; {
		// Line comment --
		if i+1 < n && s[i] == '-' && s[i+1] == '-' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// Block comment /* ... */
		if i+1 < n && s[i] == '/' && s[i+1] == '*' {
			i += 2
			depth := 1
			for i < n && depth > 0 {
				if i+1 < n && s[i] == '/' && s[i+1] == '*' {
					depth++
					i += 2
				} else if i+1 < n && s[i] == '*' && s[i+1] == '/' {
					depth--
					i += 2
				} else {
					i++
				}
			}
			if depth > 0 {
				trailingSemiIdx = -1
			}
			b.WriteByte(' ')
			continue
		}
		// PostgreSQL C-style escape string E'...' / e'...'
		if (s[i] == 'E' || s[i] == 'e') && i+1 < n && s[i+1] == '\'' && !isPrecededBySQLIdentChar(s, i) {
			trailingSemiIdx = -1
			i += 2
			for i < n {
				if s[i] == '\\' {
					if i+1 < n {
						i += 2
						continue
					}
					i++
					continue
				}
				if s[i] == '\'' {
					if i+1 < n && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// PostgreSQL Unicode escape string U&'...' / u&'...'
		if (s[i] == 'U' || s[i] == 'u') && i+2 < n && s[i+1] == '&' && s[i+2] == '\'' && !isPrecededBySQLIdentChar(s, i) {
			trailingSemiIdx = -1
			i += 3
			for i < n {
				if s[i] == '\'' {
					if i+1 < n && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// PostgreSQL Unicode escape identifier U&"..." / u&"..."
		if (s[i] == 'U' || s[i] == 'u') && i+2 < n && s[i+1] == '&' && s[i+2] == '"' && !isPrecededBySQLIdentChar(s, i) {
			trailingSemiIdx = -1
			hasUnicodeIdent = true
			i += 3
			for i < n {
				if s[i] == '"' {
					if i+1 < n && s[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// Single-quoted string literal '...'
		if s[i] == '\'' {
			trailingSemiIdx = -1
			i++
			for i < n {
				if s[i] == '\'' {
					if i+1 < n && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// Double-quoted identifier "..."
		if s[i] == '"' {
			trailingSemiIdx = -1
			i++
			var ident strings.Builder
			for i < n {
				if s[i] == '"' {
					if i+1 < n && s[i+1] == '"' {
						ident.WriteByte('"')
						i += 2
						continue
					}
					i++
					break
				}
				ident.WriteByte(s[i])
				i++
			}
			if ident.Len() > 0 {
				quotedIdents = append(quotedIdents, ident.String())
			}
			b.WriteByte(' ')
			continue
		}
		// Dollar-quoted string $tag$...$tag$
		if s[i] == '$' {
			endTag := i + 1
			if endTag < n {
				firstR, _ := utf8.DecodeRuneInString(s[endTag:])
				if firstR != '$' && !(unicode.IsLetter(firstR) || firstR == '_') {
					trailingSemiIdx = -1
					b.WriteByte(s[i])
					i++
					continue
				}
			}
			for endTag < n {
				r, size := utf8.DecodeRuneInString(s[endTag:])
				if r == '$' || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
					break
				}
				endTag += size
			}
			if endTag < n && s[endTag] == '$' {
				trailingSemiIdx = -1
				tag := s[i : endTag+1]
				closeIdx := strings.Index(s[endTag+1:], tag)
				if closeIdx >= 0 {
					i = endTag + 1 + closeIdx + len(tag)
					b.WriteByte(' ')
					continue
				}
				// Unterminated dollar-quote: consume to end
				break
			}
		}
		// Statement separator ;
		if s[i] == ';' {
			semiCount++
			if semiCount == 1 {
				trailingSemiIdx = b.Len()
			} else {
				trailingSemiIdx = -1
			}
			b.WriteByte(';')
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			trailingSemiIdx = -1
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String(), quotedIdents, hasUnicodeIdent, trailingSemiIdx
}

func isPrecededBySQLIdentChar(s string, i int) bool {
	if i <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

func tokenizeSQLIdentifiers(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// RunPostgresQuery executes a SQL query against the environment's configured PostgreSQL database
// via direct psql, SSH local tunnel (with remote psql fallback), or kubectl exec over SSH.
func RunPostgresQuery(ctx context.Context, env Environment, sshStore *sshclient.Store, query string, maxRows int) DBQueryResult {
	start := time.Now()
	if !env.Database.Enabled {
		return DBQueryResult{
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      "database access is not enabled for this environment",
		}
	}

	effectiveReadOnly := env.Database.ReadOnly || env.Kind == KindProd || env.Protected
	if err := ValidateSQLSafety(query, effectiveReadOnly); err != nil {
		return DBQueryResult{
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}
	}

	if maxRows <= 0 {
		maxRows = defaultDBMaxRows
	}
	if maxRows > maxDBRowsCap {
		maxRows = maxDBRowsCap
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultDBTimeout)
		defer cancel()
	}

	db := env.Database
	mode := normalizeDBAccessMode(db.AccessMode)
	host := strings.TrimSpace(db.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := db.Port
	if port <= 0 || port > 65535 {
		port = 5432
	}
	sslMode := strings.TrimSpace(db.SSLMode)
	if sslMode == "" {
		sslMode = "prefer"
	}

	var (
		accessPath      string
		stdout          string
		stderr          string
		stdoutTruncated bool
		runErr          error
	)

	switch mode {
	case DBAccessDirect:
		accessPath = fmt.Sprintf("direct (%s:%d/%s)", host, port, db.Database)
		stdout, stderr, stdoutTruncated, runErr = runLocalPsql(ctx, host, port, db.Database, db.Username, db.Password, sslMode, query, effectiveReadOnly)

	case DBAccessSSHTunnel:
		if sshStore == nil {
			return DBQueryResult{OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "ssh store is required for ssh_tunnel mode"}
		}
		if strings.TrimSpace(db.SSHHostID) == "" {
			return DBQueryResult{OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "database.sshHostId is required for ssh_tunnel mode"}
		}
		remoteAddr := net.JoinHostPort(host, strconv.Itoa(port))
		if _, lookErr := exec.LookPath("psql"); lookErr == nil {
			localAddr, closeFn, tunErr := sshStore.OpenLocalTunnel(ctx, db.SSHHostID, remoteAddr)
			if tunErr != nil {
				return DBQueryResult{
					OK:         false,
					AccessPath: fmt.Sprintf("ssh_tunnel (%s -> %s)", db.SSHHostID, remoteAddr),
					DurationMs: time.Since(start).Milliseconds(),
					Error:      fmt.Sprintf("open ssh tunnel: %v", tunErr),
				}
			}
			defer closeFn()
			localHost, localPortStr, _ := net.SplitHostPort(localAddr)
			localPort, _ := strconv.Atoi(localPortStr)
			accessPath = fmt.Sprintf("ssh_tunnel (%s -> %s)", db.SSHHostID, remoteAddr)
			stdout, stderr, stdoutTruncated, runErr = runLocalPsql(ctx, localHost, localPort, db.Database, db.Username, db.Password, sslMode, query, effectiveReadOnly)
		} else {
			accessPath = fmt.Sprintf("ssh_remote_psql (%s -> %s)", db.SSHHostID, remoteAddr)
			remoteCmd, err := buildRemotePsqlCommand(host, port, db.Database, db.Username, db.Password, sslMode, query, effectiveReadOnly)
			if err != nil {
				return DBQueryResult{
					OK:         false,
					AccessPath: accessPath,
					DurationMs: time.Since(start).Milliseconds(),
					Error:      err.Error(),
				}
			}
			stdout, stderr, runErr = sshStore.RunRemoteCommand(ctx, db.SSHHostID, remoteCmd)
		}

	case DBAccessSSHK8sExec:
		if sshStore == nil {
			return DBQueryResult{OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "ssh store is required for ssh_k8s_exec mode"}
		}
		if strings.TrimSpace(db.SSHHostID) == "" {
			return DBQueryResult{OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "database.sshHostId is required for ssh_k8s_exec mode"}
		}
		ns := strings.TrimSpace(env.KubeNamespace)
		if ns == "" {
			ns = "default"
		}
		accessPath = fmt.Sprintf("ssh_k8s_exec (%s -> ns/%s)", db.SSHHostID, ns)
		remoteCmd, err := buildK8sExecPsqlCommand(env, query, effectiveReadOnly)
		if err != nil {
			return DBQueryResult{
				OK:         false,
				AccessPath: accessPath,
				DurationMs: time.Since(start).Milliseconds(),
				Error:      err.Error(),
			}
		}
		stdout, stderr, runErr = sshStore.RunRemoteCommand(ctx, db.SSHHostID, remoteCmd)
	}

	durationMs := time.Since(start).Milliseconds()
	if runErr != nil {
		errMsg := strings.TrimSpace(stderr)
		if errMsg == "" {
			errMsg = runErr.Error()
		} else {
			errMsg = fmt.Sprintf("%s (%v)", errMsg, runErr)
		}
		return DBQueryResult{
			OK:         false,
			AccessPath: accessPath,
			DurationMs: durationMs,
			Truncated:  stdoutTruncated,
			RawOutput:  truncateRawOutput(stdout),
			Error:      errMsg,
		}
	}

	cols, rows, truncated := ParseTSVResult(stdout, maxRows)
	if stdoutTruncated {
		truncated = true
	}
	return DBQueryResult{
		OK:         true,
		AccessPath: accessPath,
		Columns:    cols,
		Rows:       rows,
		RowCount:   len(rows),
		DurationMs: durationMs,
		Truncated:  truncated,
		RawOutput:  truncateRawOutput(stdout),
	}
}

// ListPostgresTables lists user tables and views from information_schema.tables.
func ListPostgresTables(ctx context.Context, env Environment, sshStore *sshclient.Store) ([]DBTableInfo, DBQueryResult) {
	const sql = `SELECT t.table_schema, t.table_name, t.table_type, COALESCE(s.n_live_tup::text, '') AS row_estimate
FROM information_schema.tables t
LEFT JOIN pg_stat_user_tables s ON s.schemaname = t.table_schema AND s.relname = t.table_name
WHERE t.table_schema NOT IN ('pg_catalog', 'information_schema')
ORDER BY t.table_schema, t.table_name`

	res := RunPostgresQuery(ctx, env, sshStore, sql, maxDBRowsCap)
	if !res.OK {
		return nil, res
	}
	tables := make([]DBTableInfo, 0, len(res.Rows))
	for _, row := range res.Rows {
		info := DBTableInfo{}
		if len(row) > 0 {
			info.Schema = row[0]
		}
		if len(row) > 1 {
			info.Name = row[1]
		}
		if len(row) > 2 {
			info.Type = row[2]
		}
		if len(row) > 3 {
			info.RowEstimate = row[3]
		}
		if info.Name != "" {
			tables = append(tables, info)
		}
	}
	return tables, res
}

// TestPostgresConnection verifies connectivity by running SELECT current_database(), current_user, version().
func TestPostgresConnection(ctx context.Context, env Environment, sshStore *sshclient.Store) DBQueryResult {
	return RunPostgresQuery(ctx, env, sshStore, "SELECT current_database(), current_user, version();", 10)
}

// ParseTSVResult parses tab-separated psql output (-A -F '\t' -P footer=off) into header columns and rows.
func ParseTSVResult(raw string, maxRows int) (columns []string, rows [][]string, truncated bool) {
	if maxRows <= 0 {
		maxRows = defaultDBMaxRows
	} else if maxRows > maxDBRowsCap {
		maxRows = maxDBRowsCap
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	// Trim trailing empty lines.
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return nil, nil, false
	}

	// Skip leading empty lines.
	startIdx := 0
	for startIdx < len(lines) && strings.TrimSpace(lines[startIdx]) == "" {
		startIdx++
	}
	if startIdx >= len(lines) {
		return nil, nil, false
	}

	// Strip trailing psql footer line like "(3 rows)" if present.
	endIdx := len(lines)
	if endIdx > startIdx+1 {
		last := strings.TrimSpace(lines[endIdx-1])
		if strings.HasPrefix(last, "(") && (strings.HasSuffix(last, " row)") || strings.HasSuffix(last, " rows)")) {
			endIdx--
		}
	}

	columns = strings.Split(lines[startIdx], "\t")
	dataLines := lines[startIdx+1 : endIdx]
	capHint := len(dataLines)
	if capHint > maxRows {
		capHint = maxRows
	}
	if capHint < 0 {
		capHint = 0
	}
	rows = make([][]string, 0, capHint)
	for _, line := range dataLines {
		if len(rows) >= maxRows {
			truncated = true
			break
		}
		rows = append(rows, strings.Split(line, "\t"))
	}
	return columns, rows, truncated
}

func runLocalPsql(ctx context.Context, host string, port int, database, username, password, sslMode, query string, readOnly bool) (string, string, bool, error) {
	psqlPath, err := exec.LookPath("psql")
	if err != nil {
		return "", "", false, errors.New("psql binary not found in PATH")
	}

	args := []string{
		"-X",
		"--no-psqlrc",
		"-v", "ON_ERROR_STOP=1",
		"-A",
		"-F", "\t",
		"-P", "footer=off",
		"-h", host,
		"-p", strconv.Itoa(port),
	}
	if username != "" {
		args = append(args, "-U", username)
	}
	if database != "" {
		args = append(args, "-d", database)
	}
	args = append(args, "-c", query)

	cmd := exec.CommandContext(ctx, psqlPath, args...)
	cmd.Env = buildPsqlEnv(os.Environ(), password, sslMode, readOnly)

	stdoutBuf := gitops.NewLimitedBuffer(maxLocalPsqlStdoutBytes)
	stderrBuf := gitops.NewLimitedBuffer(maxLocalPsqlStderrBytes)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	stderr := stderrBuf.String()
	if stderrBuf.Truncated() {
		stderr += "\n... (stderr truncated)"
	}
	return stdoutBuf.String(), stderr, stdoutBuf.Truncated(), runErr
}

func buildPsqlEnv(base []string, password, sslMode string, readOnly bool) []string {
	envVars := make([]string, 0, len(base)+3)
	for _, entry := range base {
		if password != "" && strings.HasPrefix(entry, "PGPASSWORD=") {
			continue
		}
		if sslMode != "" && strings.HasPrefix(entry, "PGSSLMODE=") {
			continue
		}
		if readOnly && strings.HasPrefix(entry, "PGOPTIONS=") {
			continue
		}
		envVars = append(envVars, entry)
	}
	if password != "" {
		envVars = append(envVars, "PGPASSWORD="+password)
	}
	if sslMode != "" {
		envVars = append(envVars, "PGSSLMODE="+sslMode)
	}
	if readOnly {
		envVars = append(envVars, "PGOPTIONS=-c default_transaction_read_only=on")
	}
	return envVars
}

func buildRemotePsqlCommand(host string, port int, database, username, password, sslMode, query string, readOnly bool) (string, error) {
	b64SQL := base64.StdEncoding.EncodeToString([]byte(query))
	parts := make([]string, 0, 5)
	var envParts []string
	if password != "" {
		var err error
		pgHost := "*"
		if host != "" {
			pgHost, err = escapePgpassField(host)
			if err != nil {
				return "", fmt.Errorf("invalid pgpass host: %w", err)
			}
		}
		pgPort := "*"
		if port > 0 {
			pgPort = strconv.Itoa(port)
		}
		pgDB := "*"
		if database != "" {
			pgDB, err = escapePgpassField(database)
			if err != nil {
				return "", fmt.Errorf("invalid pgpass database: %w", err)
			}
		}
		pgUser := "*"
		if username != "" {
			pgUser, err = escapePgpassField(username)
			if err != nil {
				return "", fmt.Errorf("invalid pgpass username: %w", err)
			}
		}
		pgPassword, err := escapePgpassField(password)
		if err != nil {
			return "", fmt.Errorf("invalid pgpass password: %w", err)
		}
		pgpassLine := fmt.Sprintf("%s:%s:%s:%s:%s", pgHost, pgPort, pgDB, pgUser, pgPassword)
		parts = append(parts,
			"umask 077",
			`PGPASS=$(mktemp) || exit 1`,
			`trap 'rm -f "$PGPASS"' EXIT INT TERM HUP`,
			fmt.Sprintf(`printf '%%s\n' %s > "$PGPASS" || exit 1`, fsutil.ShellQuote(pgpassLine)),
		)
		envParts = append(envParts, `PGPASSFILE="$PGPASS"`)
	}
	if sslMode != "" {
		envParts = append(envParts, "PGSSLMODE="+fsutil.ShellQuote(sslMode))
	}
	if readOnly {
		envParts = append(envParts, "PGOPTIONS="+fsutil.ShellQuote("-c default_transaction_read_only=on"))
	}

	parts = append(parts, fmt.Sprintf(`SQL=$(printf '%%s' %s | base64 -d) || exit 1`, fsutil.ShellQuote(b64SQL)))

	var psqlArgs []string
	psqlArgs = append(psqlArgs,
		"psql", "-X", "--no-psqlrc",
		"-v", "ON_ERROR_STOP=1",
		"-A", "-F", `"$(printf '\t')"`,
		"-P", "footer=off",
		"-h", fsutil.ShellQuote(host),
		"-p", fsutil.ShellQuote(strconv.Itoa(port)),
	)
	if username != "" {
		psqlArgs = append(psqlArgs, "-U", fsutil.ShellQuote(username))
	}
	if database != "" {
		psqlArgs = append(psqlArgs, "-d", fsutil.ShellQuote(database))
	}
	psqlArgs = append(psqlArgs, "-c", `"$SQL"`)

	psqlCmd := strings.Join(psqlArgs, " ") + " </dev/null"
	if len(envParts) > 0 {
		psqlCmd = strings.Join(envParts, " ") + " " + psqlCmd
	}
	parts = append(parts, psqlCmd)
	return strings.Join(parts, "; "), nil
}

func buildK8sExecPsqlCommand(env Environment, query string, readOnly bool) (string, error) {
	db := env.Database
	ns := strings.TrimSpace(env.KubeNamespace)
	if ns == "" {
		ns = "default"
	}
	b64SQL := base64.StdEncoding.EncodeToString([]byte(query))

	kubectlBase := "kubectl"
	if ctxName := strings.TrimSpace(env.KubeContext); ctxName != "" {
		kubectlBase += " --context " + fsutil.ShellQuote(ctxName)
	}
	kubectlBase += " -n " + fsutil.ShellQuote(ns)

	// Resolve target pod safely on the jump host.
	var resolvePod string
	switch {
	case strings.TrimSpace(db.K8sPodSelector) != "":
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l %s --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}')`,
			kubectlBase, fsutil.ShellQuote(db.K8sPodSelector))
	case strings.TrimSpace(db.K8sService) != "":
		svc := strings.TrimSpace(db.K8sService)
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l %s --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}'); if [ -z "$POD" ]; then POD=%s; fi`,
			kubectlBase, fsutil.ShellQuote("app="+svc), fsutil.ShellQuote("svc/"+svc))
	default:
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l app=postgres --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}')`,
			kubectlBase)
	}

	containerFlag := ""
	if c := strings.TrimSpace(db.K8sContainer); c != "" {
		containerFlag = " -c " + fsutil.ShellQuote(c)
	}

	innerParts := make([]string, 0, 6)
	var envVars []string
	if db.Password != "" {
		innerParts = append(innerParts,
			"umask 077",
			`PGPASS=$(mktemp) || exit 1`,
			`trap 'rm -f "$PGPASS"' EXIT INT TERM HUP`,
			`cat > "$PGPASS" || exit 1`,
		)
		envVars = append(envVars, `PGPASSFILE="$PGPASS"`)
	}
	if db.SSLMode != "" {
		envVars = append(envVars, "PGSSLMODE="+fsutil.ShellQuote(db.SSLMode))
	}
	if readOnly {
		envVars = append(envVars, "PGOPTIONS="+fsutil.ShellQuote("-c default_transaction_read_only=on"))
	}

	innerParts = append(innerParts, fmt.Sprintf(`SQL=$(printf '%%s' %s | base64 -d) || exit 1`, fsutil.ShellQuote(b64SQL)))

	var psqlArgs []string
	psqlArgs = append(psqlArgs,
		"psql", "-X", "--no-psqlrc",
		"-v", "ON_ERROR_STOP=1",
		"-A", "-F", `"$(printf '\t')"`,
		"-P", "footer=off",
	)
	if db.Username != "" {
		psqlArgs = append(psqlArgs, "-U", fsutil.ShellQuote(db.Username))
	}
	if db.Database != "" {
		psqlArgs = append(psqlArgs, "-d", fsutil.ShellQuote(db.Database))
	}
	psqlArgs = append(psqlArgs, "-c", `"$SQL"`)

	psqlCmd := strings.Join(psqlArgs, " ") + " </dev/null"
	if len(envVars) > 0 {
		psqlCmd = strings.Join(envVars, " ") + " " + psqlCmd
	}
	innerParts = append(innerParts, psqlCmd)
	innerScript := strings.Join(innerParts, "; ")

	if db.Password != "" {
		var err error
		pgDB := "*"
		if db.Database != "" {
			pgDB, err = escapePgpassField(db.Database)
			if err != nil {
				return "", fmt.Errorf("invalid pgpass database: %w", err)
			}
		}
		pgUser := "*"
		if db.Username != "" {
			pgUser, err = escapePgpassField(db.Username)
			if err != nil {
				return "", fmt.Errorf("invalid pgpass username: %w", err)
			}
		}
		pgPassword, err := escapePgpassField(db.Password)
		if err != nil {
			return "", fmt.Errorf("invalid pgpass password: %w", err)
		}
		pgpassLine := fmt.Sprintf("*:*:%s:%s:%s", pgDB, pgUser, pgPassword)
		return fmt.Sprintf(`%s; if [ -z "$POD" ]; then echo %s >&2; exit 1; fi; printf '%%s\n' %s | %s exec -i "$POD"%s -- sh -c %s`,
			resolvePod,
			fsutil.ShellQuote("no running postgres pod found in namespace "+ns),
			fsutil.ShellQuote(pgpassLine),
			kubectlBase,
			containerFlag,
			fsutil.ShellQuote(innerScript),
		), nil
	}
	return fmt.Sprintf(`%s; if [ -z "$POD" ]; then echo %s >&2; exit 1; fi; %s exec "$POD"%s -- sh -c %s`,
		resolvePod,
		fsutil.ShellQuote("no running postgres pod found in namespace "+ns),
		kubectlBase,
		containerFlag,
		fsutil.ShellQuote(innerScript),
	), nil
}

func escapePgpassField(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n") {
		return "", errors.New("pgpass field must not contain newline characters")
	}
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, ":", `\:`)
	return s, nil
}

func truncateRawOutput(s string) string {
	const maxRaw = 32 * 1024
	if len(s) <= maxRaw {
		return s
	}
	return s[:maxRaw] + "\n... (truncated)"
}
