package environments

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

const (
	defaultDBMaxRows = 200
	maxDBRowsCap     = 1000
	defaultDBTimeout = 30 * time.Second
)

var (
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
)

// ValidateSQLSafety checks that a SQL query is non-empty, contains no multi-statement semicolon chains,
// and when readOnly is true only permits safe read-only statements without any mutating keywords.
func ValidateSQLSafety(sql string, readOnly bool) error {
	trimmed := strings.TrimSpace(sql)
	if trimmed == "" {
		return errors.New("SQL query is empty")
	}
	// psql reads stdin lines as C strings: a NUL hides the rest of its line from psql, not from these checks.
	if strings.ContainsRune(trimmed, 0) {
		return errors.New("NUL bytes are not allowed in SQL queries")
	}

	// Allow psql read-only meta-commands (\d, \dt, \d+, \dt+) when single-line without semicolons.
	if strings.HasPrefix(trimmed, `\`) {
		// A second backslash starts another meta-command; backquotes run shell commands in meta-command args.
		if strings.ContainsAny(trimmed, "\n\r;`") || strings.Count(trimmed, `\`) > 1 {
			return errors.New("multi-line or chained psql meta-commands are not allowed")
		}
		cmd := strings.Fields(trimmed)[0]
		if cmd == `\d` || cmd == `\dt` || cmd == `\d+` || cmd == `\dt+` {
			return nil
		}
		return fmt.Errorf("psql meta-command %q is not permitted", cmd)
	}
	// psql runs backslash meta-commands (\!, \o |cmd, \copy ... program) anywhere in its stdin, and its
	// lexer's view of E'..' escapes can differ from stripSQLCommentsAndLiterals, so no backslash at all.
	if strings.Contains(trimmed, `\`) {
		return errors.New("backslashes (psql meta-commands) are not allowed in SQL queries")
	}

	stripped := stripSQLCommentsAndLiterals(trimmed)
	cleaned := strings.TrimSpace(stripped)
	if cleaned == "" {
		return errors.New("SQL query contains no executable statement")
	}

	// Reject multi-statement semicolon chains (allow at most one trailing semicolon).
	withoutTrailing := strings.TrimRight(cleaned, " \t\n\r")
	if strings.HasSuffix(withoutTrailing, ";") {
		withoutTrailing = strings.TrimSpace(strings.TrimSuffix(withoutTrailing, ";"))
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
	}
	return nil
}

// stripSQLCommentsAndLiterals removes SQL comments (-- and /* */) and replaces string literals
// ('...', $$...$$) and quoted identifiers ("...") with spaces so keyword and semicolon scanning
// cannot be bypassed or triggered by literal contents.
func stripSQLCommentsAndLiterals(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		// Line comment --
		if i+1 < n && s[i] == '-' && s[i+1] == '-' {
			i += 2
			// The PostgreSQL lexer also ends a line comment at a bare CR.
			for i < n && s[i] != '\n' && s[i] != '\r' {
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
			b.WriteByte(' ')
			continue
		}
		// Single-quoted string literal '...'
		if s[i] == '\'' {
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
			i++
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
		// Dollar-quoted string $tag$...$tag$. Inside an identifier (x$a$) or as $1 the lexer sees no
		// quote, and a tag cannot start with a digit; treating those as quotes would hide a ';'.
		if s[i] == '$' && (i == 0 || !isSQLIdentByte(s[i-1])) && !(i+1 < n && s[i+1] >= '0' && s[i+1] <= '9') {
			endTag := i + 1
			// Tag bytes as in the PostgreSQL lexer ([A-Za-z0-9_\200-\377]), so a UTF-8 tag like $é$ is a quote too.
			for endTag < n && s[endTag] != '$' && isSQLIdentByte(s[endTag]) {
				endTag++
			}
			if endTag < n && s[endTag] == '$' {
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
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isSQLIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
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

	// Remote modes send the password as the first stdin line; a newline would leak the rest into psql as SQL.
	if strings.ContainsAny(env.Database.Password, "\r\n") {
		return DBQueryResult{OK: false, DurationMs: time.Since(start).Milliseconds(), Error: "database password must not contain line breaks"}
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
		accessPath string
		stdout     string
		stderr     string
		runErr     error
	)

	switch mode {
	case DBAccessDirect:
		accessPath = fmt.Sprintf("direct (%s:%d/%s)", host, port, db.Database)
		stdout, stderr, runErr = runLocalPsql(ctx, host, port, db.Database, db.Username, db.Password, sslMode, query, effectiveReadOnly)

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
			stdout, stderr, runErr = runLocalPsql(ctx, localHost, localPort, db.Database, db.Username, db.Password, sslMode, query, effectiveReadOnly)
		} else {
			accessPath = fmt.Sprintf("ssh_remote_psql (%s -> %s)", db.SSHHostID, remoteAddr)
			remoteCmd := buildRemotePsqlCommand(host, port, db.Database, db.Username, sslMode, effectiveReadOnly)
			stdout, stderr, runErr = sshStore.RunRemoteCommandWithStdin(ctx, db.SSHHostID, remoteCmd, strings.NewReader(psqlStdin(db.Password, query)))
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
		remoteCmd := buildK8sExecPsqlCommand(env, effectiveReadOnly)
		stdout, stderr, runErr = sshStore.RunRemoteCommandWithStdin(ctx, db.SSHHostID, remoteCmd, strings.NewReader(psqlStdin(db.Password, query)))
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
			RawOutput:  truncateRawOutput(stdout),
			Error:      errMsg,
		}
	}

	cols, rows, truncated := ParseTSVResult(stdout, maxRows)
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
	rows = make([][]string, 0, min(len(dataLines), maxRows))
	for _, line := range dataLines {
		if len(rows) >= maxRows {
			truncated = true
			break
		}
		rows = append(rows, strings.Split(line, "\t"))
	}
	return columns, rows, truncated
}

func runLocalPsql(ctx context.Context, host string, port int, database, username, password, sslMode, query string, readOnly bool) (string, string, error) {
	psqlPath, err := exec.LookPath("psql")
	if err != nil {
		return "", "", errors.New("psql binary not found in PATH")
	}

	args := []string{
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

	cmd := exec.CommandContext(ctx, psqlPath, args...)
	cmd.Stdin = strings.NewReader(query + "\n")
	envVars := append([]string(nil), os.Environ()...)
	if password != "" {
		envVars = append(envVars, "PGPASSWORD="+password)
	}
	if sslMode != "" {
		envVars = append(envVars, "PGSSLMODE="+sslMode)
	}
	if readOnly {
		envVars = append(envVars, "PGOPTIONS="+readOnlyPGOptions)
	}
	cmd.Env = envVars

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	runErr := cmd.Run()
	return stdoutBuf.String(), stderrBuf.String(), runErr
}

func buildRemotePsqlCommand(host string, port int, database, username, sslMode string, readOnly bool) string {
	var envParts []string
	if sslMode != "" {
		envParts = append(envParts, "PGSSLMODE="+shellQuote(sslMode))
	}
	if readOnly {
		envParts = append(envParts, "PGOPTIONS="+shellQuote(readOnlyPGOptions))
	}
	var psqlArgs []string
	psqlArgs = append(psqlArgs,
		"psql", "--no-psqlrc",
		"-v", "ON_ERROR_STOP=1",
		"-A", "-F", `"$(printf '\t')"`,
		"-P", "footer=off",
		"-h", shellQuote(host),
		"-p", shellQuote(strconv.Itoa(port)),
	)
	if username != "" {
		psqlArgs = append(psqlArgs, "-U", shellQuote(username))
	}
	if database != "" {
		psqlArgs = append(psqlArgs, "-d", shellQuote(database))
	}
	return "exec sh -c " + shellQuote(psqlFromStdinScript(envParts, psqlArgs))
}

func buildK8sExecPsqlCommand(env Environment, readOnly bool) string {
	db := env.Database
	ns := strings.TrimSpace(env.KubeNamespace)
	if ns == "" {
		ns = "default"
	}

	kubectlBase := "kubectl"
	if ctxName := strings.TrimSpace(env.KubeContext); ctxName != "" {
		kubectlBase += " --context " + shellQuote(ctxName)
	}
	kubectlBase += " -n " + shellQuote(ns)

	// Resolve target pod safely on the jump host.
	var resolvePod string
	switch {
	case strings.TrimSpace(db.K8sPodSelector) != "":
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l %s --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}')`,
			kubectlBase, shellQuote(db.K8sPodSelector))
	case strings.TrimSpace(db.K8sService) != "":
		svc := strings.TrimSpace(db.K8sService)
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l %s --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}'); if [ -z "$POD" ]; then POD=%s; fi`,
			kubectlBase, shellQuote("app="+svc), shellQuote("svc/"+svc))
	default:
		resolvePod = fmt.Sprintf(`POD=$(%s get pods -l app=postgres --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}')`,
			kubectlBase)
	}

	containerFlag := ""
	if c := strings.TrimSpace(db.K8sContainer); c != "" {
		containerFlag = " -c " + shellQuote(c)
	}

	var envArgs []string
	if db.SSLMode != "" {
		envArgs = append(envArgs, "PGSSLMODE="+shellQuote(db.SSLMode))
	}
	if readOnly {
		envArgs = append(envArgs, "PGOPTIONS="+shellQuote(readOnlyPGOptions))
	}

	var psqlArgs []string
	psqlArgs = append(psqlArgs,
		"psql", "--no-psqlrc",
		"-v", "ON_ERROR_STOP=1",
		"-A", "-F", `"$(printf '\t')"`,
		"-P", "footer=off",
	)
	if db.Username != "" {
		psqlArgs = append(psqlArgs, "-U", shellQuote(db.Username))
	}
	if db.Database != "" {
		psqlArgs = append(psqlArgs, "-d", shellQuote(db.Database))
	}

	script := fmt.Sprintf(`%s; if [ -z "$POD" ]; then echo %s >&2; exit 1; fi; %s exec -i "$POD"%s -- sh -c %s`,
		resolvePod,
		shellQuote("no running postgres pod found in namespace "+ns),
		kubectlBase,
		containerFlag,
		shellQuote(psqlFromStdinScript(envArgs, psqlArgs)),
	)
	return "exec sh -c " + shellQuote(script)
}

const readOnlyPGOptions = "-c default_transaction_read_only=on"

// psqlFromStdinScript returns a POSIX sh script that reads the password from the first stdin line
// and execs psql on the remaining stdin, so the password never appears in any argv.
func psqlFromStdinScript(envParts, psqlArgs []string) string {
	envPrefix := ""
	if len(envParts) > 0 {
		envPrefix = "env " + strings.Join(envParts, " ") + " "
	}
	return `IFS= read -r p; if [ -n "$p" ]; then PGPASSWORD=$p; export PGPASSWORD; fi; exec ` + envPrefix + strings.Join(psqlArgs, " ")
}

// psqlStdin is the SSH session stdin consumed by psqlFromStdinScript: password line, then SQL.
func psqlStdin(password, query string) string {
	return password + "\n" + query + "\n"
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func truncateRawOutput(s string) string {
	const maxRaw = 32 * 1024
	if len(s) <= maxRaw {
		return s
	}
	return s[:maxRaw] + "\n... (truncated)"
}
