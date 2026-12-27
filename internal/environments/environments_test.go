package environments

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
)

func TestStoreCRUDAndPasswordPreservation(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	wsID := "ws-test-1"
	created, err := store.Create(wsID, Environment{
		Name:          "Production Cluster",
		Kind:          KindProd,
		Protected:     true,
		KubeNamespace: "app",
		BaseURL:       "https://app.example.com",
		LoginURL:      "https://app.example.com/login",
		TestRoutes:    []string{"/", "/health", "/"},
		Credentials: []Credential{
			{
				Label:    "QA Admin",
				Role:     "admin",
				Username: "qa@example.com",
				Password: "super-secret-cred-pass",
				Context:  "Use standard email/password form",
			},
		},
		Database: DatabaseConfig{
			Enabled:        true,
			AccessMode:     DBAccessSSHK8sExec,
			Host:           "postgres.app.svc",
			Database:       "appdb",
			Username:       "appuser",
			Password:       "super-secret-db-pass",
			ReadOnly:       true,
			SSHHostID:      "ssh-1234",
			K8sPodSelector: "app=postgres",
		},
		Links: []ResourceLink{
			{Kind: "ssh_host", Label: "Jump Host", Target: "ssh-1234"},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.Slug != "production-cluster" {
		t.Fatalf("unexpected ID/Slug: id=%q slug=%q", created.ID, created.Slug)
	}
	if created.Database.Port != 5432 || created.Database.Engine != "postgres" || created.Database.SSLMode != "prefer" {
		t.Fatalf("expected default DB settings, got %+v", created.Database)
	}
	if len(created.TestRoutes) != 2 {
		t.Fatalf("expected deduplicated TestRoutes, got %v", created.TestRoutes)
	}
	if !created.Database.HasPassword || !created.Credentials[0].HasPassword {
		t.Fatalf("expected HasPassword=true on created DB and credential")
	}

	// Verify 0600 permissions on persisted file
	envFile := filepath.Join(dataDir, "environments", wsID+".json")
	info, err := os.Stat(envFile)
	if err != nil {
		t.Fatalf("stat persisted file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 file permissions, got %o", perm)
	}

	// Verify Redacted() masks both passwords without mutating original
	redacted := created.Redacted()
	if redacted.Database.Password != PasswordMask || !redacted.Database.HasPassword {
		t.Fatalf("expected redacted DB password, got %+v", redacted.Database)
	}
	if redacted.Credentials[0].Password != PasswordMask || !redacted.Credentials[0].HasPassword {
		t.Fatalf("expected redacted cred password, got %+v", redacted.Credentials[0])
	}
	if created.Database.Password != "super-secret-db-pass" || created.Credentials[0].Password != "super-secret-cred-pass" {
		t.Fatalf("Redacted() mutated original Environment")
	}

	// Get by ID and by Slug
	if got, ok := store.Get(wsID, created.ID); !ok || got.ID != created.ID {
		t.Fatalf("Get by ID failed: ok=%v got=%+v", ok, got)
	}
	if got, ok := store.Get(wsID, created.Slug); !ok || got.ID != created.ID {
		t.Fatalf("Get by Slug failed: ok=%v got=%+v", ok, got)
	}

	// Update with masked/empty passwords -> MUST preserve stored passwords!
	patch := redacted
	patch.Description = "Updated description"
	patch.Database.Password = PasswordMask
	patch.Credentials[0].Password = ""
	updated, err := store.Update(wsID, created.ID, patch)
	if err != nil {
		t.Fatalf("Update (preserve passwords): %v", err)
	}
	if updated.Description != "Updated description" {
		t.Fatalf("expected updated description, got %q", updated.Description)
	}
	if updated.Database.Password != "super-secret-db-pass" {
		t.Fatalf("expected DB password preserved, got %q", updated.Database.Password)
	}
	if updated.Credentials[0].Password != "super-secret-cred-pass" {
		t.Fatalf("expected cred password preserved, got %q", updated.Credentials[0].Password)
	}

	// Update with ClearPassword: true -> clears stored password
	clearPatch := updated.Redacted()
	clearPatch.Database.ClearPassword = true
	clearPatch.Credentials[0].ClearPassword = true
	cleared, err := store.Update(wsID, created.ID, clearPatch)
	if err != nil {
		t.Fatalf("Update (clear passwords): %v", err)
	}
	if cleared.Database.Password != "" || cleared.Database.HasPassword {
		t.Fatalf("expected DB password cleared, got %+v", cleared.Database)
	}
	if cleared.Credentials[0].Password != "" || cleared.Credentials[0].HasPassword {
		t.Fatalf("expected cred password cleared, got %+v", cleared.Credentials[0])
	}

	// Reload from disk in a fresh Store instance
	reloadedStore, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	listed := reloadedStore.List(wsID)
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("unexpected reloaded list: %+v", listed)
	}

	// Delete
	if err := reloadedStore.Delete(wsID, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(reloadedStore.List(wsID)) != 0 {
		t.Fatalf("expected empty list after Delete")
	}
}

func TestKnowledgeCRUDAndAgentContextBlock(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	wsID := "ws-know"
	env, err := store.Create(wsID, Environment{
		Name:          "Dev App",
		Kind:          KindDev,
		KubeContext:   "hetzner-k3s",
		KubeNamespace: "dev",
		BaseURL:       "https://dev.example.com",
		LoginURL:      "https://dev.example.com/login",
		TestRoutes:    []string{"/", "/dashboard"},
		Credentials: []Credential{
			{Label: "Test User", Role: "user", Username: "test@example.com", Password: "secret-user-pw", Context: "Select tenant Acme"},
		},
		Database: DatabaseConfig{
			Enabled:    true,
			AccessMode: DBAccessSSHTunnel,
			Host:       "127.0.0.1",
			Port:       5432,
			Database:   "devdb",
			Username:   "devuser",
			Password:   "secret-db-pw",
			ReadOnly:   true,
			SSHHostID:  "ssh-jump",
		},
		Links: []ResourceLink{
			{Kind: "repo", Label: "Backend", Target: "layer-backend"},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	k1, err := store.AddKnowledge(wsID, env.ID, KnowledgeEntry{
		Category: "auth",
		Title:    "SSO Bypass for QA",
		Content:  "Use /login?local=1 for email/password login in dev.",
		Tags:     []string{"login", "qa"},
		Source:   "agent",
	})
	if err != nil {
		t.Fatalf("AddKnowledge: %v", err)
	}
	if k1.ID == "" || k1.Category != "auth" || k1.Source != "agent" {
		t.Fatalf("unexpected knowledge entry: %+v", k1)
	}

	// Updating environment with Knowledge == nil must preserve existing knowledge entries
	upd := env.Redacted()
	upd.Knowledge = nil
	upd.Description = "Dev updated"
	afterUpd, err := store.Update(wsID, env.ID, upd)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(afterUpd.Knowledge) != 1 || afterUpd.Knowledge[0].ID != k1.ID {
		t.Fatalf("expected knowledge preserved on nil update, got %+v", afterUpd.Knowledge)
	}

	// BuildAgentContextBlock without passwords
	ctxNoPW := BuildAgentContextBlock(afterUpd, false)
	for _, want := range []string{"Dev App", "dev", "https://dev.example.com", "test@example.com", "SSO Bypass for QA", "layer-backend"} {
		if !strings.Contains(ctxNoPW, want) {
			t.Fatalf("context block missing %q:\n%s", want, ctxNoPW)
		}
	}
	if strings.Contains(ctxNoPW, "secret-user-pw") || strings.Contains(ctxNoPW, "secret-db-pw") {
		t.Fatalf("context block leaked password with includePasswords=false:\n%s", ctxNoPW)
	}

	// BuildAgentContextBlock with includePasswords=true includes credential password but NEVER DB password
	ctxWithPW := BuildAgentContextBlock(afterUpd, true)
	if !strings.Contains(ctxWithPW, "secret-user-pw") {
		t.Fatalf("expected credential password when includePasswords=true:\n%s", ctxWithPW)
	}
	if strings.Contains(ctxWithPW, "secret-db-pw") {
		t.Fatalf("DB password must NEVER appear in agent context block:\n%s", ctxWithPW)
	}

	// Protected non-prod environment with Database.ReadOnly=false must be labeled read-only.
	protectedDev := afterUpd
	protectedDev.Kind = KindDev
	protectedDev.Protected = true
	protectedDev.Database.ReadOnly = false
	protectedCtx := BuildAgentContextBlock(protectedDev, false)
	if !strings.Contains(protectedCtx, "**Safety:** `read-only`") {
		t.Fatalf("expected protected non-prod env labeled read-only, got:\n%s", protectedCtx)
	}

	unprotectedDev := protectedDev
	unprotectedDev.Protected = false
	unprotectedCtx := BuildAgentContextBlock(unprotectedDev, false)
	if !strings.Contains(unprotectedCtx, "**Safety:** `read-write`") {
		t.Fatalf("expected unprotected non-prod read-write env labeled read-write, got:\n%s", unprotectedCtx)
	}

	// DeleteKnowledge
	if err := store.DeleteKnowledge(wsID, env.ID, k1.ID); err != nil {
		t.Fatalf("DeleteKnowledge: %v", err)
	}
	got, _ := store.Get(wsID, env.ID)
	if len(got.Knowledge) != 0 {
		t.Fatalf("expected 0 knowledge entries after delete, got %d", len(got.Knowledge))
	}
}

func TestBuildProdDevPreset(t *testing.T) {
	envs := BuildProdDevPreset("ws-1", "Billing", "", "", "https://billing.example.com", "https://dev.billing.example.com")
	if len(envs) != 2 {
		t.Fatalf("expected 2 environments, got %d", len(envs))
	}
	prod, dev := envs[0], envs[1]
	if prod.Kind != KindProd || !prod.Protected || prod.KubeNamespace != "prod" || !prod.Database.ReadOnly {
		t.Fatalf("unexpected prod preset: %+v", prod)
	}
	if dev.Kind != KindDev || dev.Protected || dev.KubeNamespace != "dev" || !dev.Database.Enabled {
		t.Fatalf("unexpected dev preset: %+v", dev)
	}
	if len(prod.Links) == 0 || prod.Links[0].Target != dev.Slug {
		t.Fatalf("expected prod linked to dev, got %+v", prod.Links)
	}
	if len(dev.Links) == 0 || dev.Links[0].Target != prod.Slug {
		t.Fatalf("expected dev linked to prod, got %+v", dev.Links)
	}
}

func TestValidateSQLSafety(t *testing.T) {
	allowedReadOnly := []string{
		"SELECT 1",
		"SELECT id, email FROM users WHERE note = 'DROP TABLE; DELETE' LIMIT 10;",
		`SELECT "id", "order" FROM "users"`,
		`SELECT "id", "email", "do", "table" FROM "users"`,
		`SELECT 'U&"\0070g_read_file"'`,
		`SELECT 'pg_read_file'`,
		`SELECT $ä$; DROP TABLE users$ä$`,
		"  -- leading comment\nSELECT * FROM orders",
		"/* block comment */ WITH active AS (SELECT id FROM users) SELECT * FROM active",
		"EXPLAIN SELECT * FROM users",
		"SHOW server_version;",
		"TABLE users",
		`SELECT E'a\' ; DROP TABLE x --'`,
		`SELECT e'escaped \\'' quote \' still inside'`,
		`SELECT U&'d\0061t\+000061 '' ok'`,
		`SELECT u&'safe '' unicode'`,
		`SELECT 'literal \\ backslash'`,
		`\d`,
		`\dt`,
		`\d+`,
		`\dt+`,
		`\d users`,
		`\dt public.*`,
		`\d+ "public"."my-table_1"?`,
	}
	for _, q := range allowedReadOnly {
		if err := ValidateSQLSafety(q, true); err != nil {
			t.Errorf("expected read-only query allowed, got error for %q: %v", q, err)
		}
	}

	blockedReadOnly := []string{
		"",
		"   -- only comment",
		"SELECT 1; SELECT 2",
		"SELECT 1; DROP TABLE users;",
		"INSERT INTO users (name) VALUES ('x')",
		"UPDATE users SET active = false",
		"DELETE FROM users WHERE id = 1",
		"DROP TABLE users",
		"ALTER TABLE users ADD COLUMN x int",
		"TRUNCATE users",
		"CREATE TABLE evil (id int)",
		"GRANT ALL ON users TO public",
		"REVOKE ALL ON users FROM public",
		"COPY users TO '/tmp/x'",
		"WITH d AS (DELETE FROM users RETURNING *) SELECT * FROM d",
		`\dt; DROP TABLE users`,
		`\dt users extra`,
		`\dt users \! id`,
		`\dt users|id`,
		`\dt $(id)`,
		`\dt ` + "`id`",
		`\d users` + "\n" + `\! id`,
		`\copy users to '/tmp/x'`,
		`\gexec`,
		`\o /tmp/out`,
		`\i /etc/passwd`,
		`\w /tmp/out`,
		`\setenv FOO bar`,
		`SELECT 1 \! id`,
		"SELECT 'SELECT 1' \\gexec",
		"SELECT 1 -- comment\n\\gexec",
		"SELECT 1 \\copy users TO '/tmp/x'",
		`SELECT E'a\'' ; DROP TABLE x -- 'tail'`,
		`SELECT E'a\\'; DROP TABLE x --'`,
		`SELECT e'a\'' \gexec`,
		`SELECT U&'a' ; DROP TABLE x --`,
		`SELECT u&'a' \gexec`,
		`SELECT $1$ ; DROP TABLE users --`,
		`SELECT pg_terminate_backend(123)`,
		`SELECT pg_cancel_backend(123)`,
		`SELECT pg_read_file('/etc/passwd')`,
		`SELECT "pg_read_file"('/etc/passwd')`,
		`SELECT "pg_terminate_backend"(1)`,
		`SELECT "lo_export"(1, '/tmp/x')`,
		`SELECT "public"."pg_read_file"('/etc/passwd')`,
		`SELECT U&"\0070g_read_file"('/etc/passwd')`,
		`SELECT u&"\0070g_read_file"('/etc/passwd')`,
		`SELECT pg_read_binary_file('/etc/passwd')`,
		`SELECT pg_ls_dir('/tmp')`,
		`SELECT pg_stat_file('/etc/passwd')`,
		`SELECT pg_write_file('/tmp/x', 'hi', false)`,
		`SELECT pg_reload_conf()`,
		`SELECT pg_rotate_logfile()`,
		`SELECT pg_logical_emit_message(true, 'prefix', 'payload')`,
		`SELECT "pg_logical_emit_message"(true, 'prefix', 'payload')`,
		`SELECT lo_import('/etc/passwd')`,
		`SELECT lo_export(123, '/tmp/out')`,
		`SELECT lo_unlink(123)`,
		`SELECT dblink('dbname=other', 'SELECT 1')`,
		`SELECT dblink_exec('dbname=other', 'DROP TABLE x')`,
		`SELECT dblink_connect('dbname=other')`,
		`SELECT "dblink_connect"('dbname=other')`,
		`SELECT dblink_connect_u('dbname=other')`,
		`SELECT dblink_send_query('conn', 'DROP TABLE x')`,
		`SELECT dblink_get_result('conn')`,
		`SELECT dblink_is_busy('conn')`,
		`SELECT dblink_disconnect('conn')`,
		`SELECT dblink_open('conn', 'c', 'SELECT 1')`,
		`SELECT dblink_fetch('conn', 'c', 10)`,
		`SELECT query_to_xml('SELECT 1', true, false, '')`,
		`SELECT "query_to_xml"('SELECT 1', true, false, '')`,
		`SELECT query_to_xml_and_xmlschema('SELECT 1', true, false, '')`,
		`SELECT query_to_xmlschema('SELECT 1', true, false, '')`,
		`SELECT table_to_xml('users', true, false, '')`,
		`SELECT table_to_xml_and_xmlschema('users', true, false, '')`,
		`SELECT schema_to_xml('public', true, false, '')`,
		`SELECT database_to_xml(true, false, '')`,
		`SELECT cursor_to_xml('c'::refcursor, 10, true, false, '')`,
		`SELECT setval('users_id_seq', 1)`,
		`SELECT nextval('users_id_seq')`,
		`SELECT set_config('search_path', 'evil', false)`,
		`SELECT pg_catalog.set_config('default_transaction_read_only', 'off', false)`,
	}
	for _, q := range blockedReadOnly {
		if err := ValidateSQLSafety(q, true); err == nil {
			t.Errorf("expected read-only query BLOCKED, but succeeded: %q", q)
		}
	}

	// Non-readOnly allows single INSERT, still blocks semicolon chaining and backslash meta-commands.
	if err := ValidateSQLSafety("INSERT INTO logs (msg) VALUES ('ok')", false); err != nil {
		t.Errorf("expected single INSERT allowed when readOnly=false, got: %v", err)
	}
	if err := ValidateSQLSafety("INSERT INTO logs VALUES (1); DROP TABLE logs", false); err == nil {
		t.Errorf("expected semicolon chaining blocked even when readOnly=false")
	}
	for _, q := range []string{
		`\copy users to '/tmp/x'`,
		`\gexec`,
		`\o /tmp/out`,
		`SELECT 'SELECT 1' \gexec`,
		`SELECT 1 \! id`,
	} {
		if err := ValidateSQLSafety(q, false); err == nil {
			t.Errorf("expected query %q BLOCKED even when readOnly=false", q)
		}
	}
}

func TestPsqlCommandHardening(t *testing.T) {
	pw := `pa:ss\word'100%`
	query := "SELECT id FROM users WHERE name = 'alice'"

	remoteRO, err := buildRemotePsqlCommand("db.internal", 5432, "app:db", `app\user`, pw, "require", query, true)
	if err != nil {
		t.Fatalf("buildRemotePsqlCommand (RO) unexpected error: %v", err)
	}
	if strings.Contains(remoteRO, "PGPASSWORD") {
		t.Fatalf("remote command must not expose PGPASSWORD: %s", remoteRO)
	}
	for _, want := range []string{
		"umask 077",
		"PGPASSFILE=",
		`trap 'rm -f "$PGPASS"' EXIT INT TERM HUP`,
		"PGOPTIONS=",
		"default_transaction_read_only=on",
		"-X --no-psqlrc",
		`-c "$SQL"`,
		"base64 -d",
		`pa\:ss\\word`,
		`app\:db`,
		`app\\user`,
	} {
		if !strings.Contains(remoteRO, want) {
			t.Errorf("remote read-only command missing %q:\n%s", want, remoteRO)
		}
	}

	remoteRW, err := buildRemotePsqlCommand("db.internal", 5432, "appdb", "appuser", "", "prefer", query, false)
	if err != nil {
		t.Fatalf("buildRemotePsqlCommand (RW) unexpected error: %v", err)
	}
	if strings.Contains(remoteRW, "PGOPTIONS") || strings.Contains(remoteRW, "PGPASSFILE") {
		t.Fatalf("remote read-write command without password should omit PGOPTIONS/PGPASSFILE: %s", remoteRW)
	}
	if !strings.Contains(remoteRW, `-c "$SQL"`) || !strings.Contains(remoteRW, "-X --no-psqlrc") {
		t.Fatalf("remote read-write command missing -X or -c: %s", remoteRW)
	}

	env := Environment{
		KubeContext:   "prod-ctx",
		KubeNamespace: "app-ns",
		Database: DatabaseConfig{
			Database:       "app:db",
			Username:       `app\user`,
			Password:       pw,
			SSLMode:        "require",
			K8sPodSelector: "app=postgres",
			K8sContainer:   "postgres",
		},
	}
	k8sRO, err := buildK8sExecPsqlCommand(env, query, true)
	if err != nil {
		t.Fatalf("buildK8sExecPsqlCommand (RO) unexpected error: %v", err)
	}
	if strings.Contains(k8sRO, "PGPASSWORD") {
		t.Fatalf("k8s command must not expose PGPASSWORD: %s", k8sRO)
	}
	for _, want := range []string{
		"umask 077",
		"PGPASSFILE=",
		`trap '\''rm -f "$PGPASS"'\'' EXIT INT TERM HUP`,
		"PGOPTIONS=",
		"default_transaction_read_only=on",
		"-X --no-psqlrc",
		`-c "$SQL"`,
		"base64 -d",
		"exec -i \"$POD\"",
		`pa\:ss\\word`,
	} {
		if !strings.Contains(k8sRO, want) {
			t.Errorf("k8s read-only command missing %q:\n%s", want, k8sRO)
		}
	}

	envNoPW := env
	envNoPW.Database.Password = ""
	k8sRW, err := buildK8sExecPsqlCommand(envNoPW, query, false)
	if err != nil {
		t.Fatalf("buildK8sExecPsqlCommand (RW) unexpected error: %v", err)
	}
	if strings.Contains(k8sRW, "PGOPTIONS") || strings.Contains(k8sRW, "PGPASSFILE") {
		t.Fatalf("k8s read-write command without password should omit PGOPTIONS/PGPASSFILE: %s", k8sRW)
	}

	// Reject embedded CR/LF in PGPASSFILE fields without leaking field contents.
	for _, bad := range []string{"secret\n*:*:*:*:evil", "secret\r*:*:*:*:evil", "a\r\nb"} {
		if _, err := escapePgpassField(bad); err == nil {
			t.Errorf("expected escapePgpassField to reject %q", bad)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("escapePgpassField error leaked secret value: %v", err)
		}
	}
	if _, err := buildRemotePsqlCommand("db\n.internal", 5432, "appdb", "appuser", "pw", "require", query, true); err == nil {
		t.Errorf("expected buildRemotePsqlCommand to reject newline in host")
	}
	if _, err := buildRemotePsqlCommand("db.internal", 5432, "appdb", "appuser", "pw\n*:*:*:*:evil", "require", query, true); err == nil {
		t.Errorf("expected buildRemotePsqlCommand to reject newline in password")
	}
	if _, err := buildRemotePsqlCommand("db.internal", 5432, "app\rdb", "appuser", "pw", "require", query, true); err == nil {
		t.Errorf("expected buildRemotePsqlCommand to reject CR in database")
	}
	if _, err := buildRemotePsqlCommand("db.internal", 5432, "appdb", "app\nuser", "pw", "require", query, true); err == nil {
		t.Errorf("expected buildRemotePsqlCommand to reject newline in username")
	}
	envBadPW := env
	envBadPW.Database.Password = "pw\n*:*:*:*:evil"
	if _, err := buildK8sExecPsqlCommand(envBadPW, query, true); err == nil {
		t.Errorf("expected buildK8sExecPsqlCommand to reject newline in password")
	}
	envBadDB := env
	envBadDB.Database.Database = "app\rdb"
	if _, err := buildK8sExecPsqlCommand(envBadDB, query, true); err == nil {
		t.Errorf("expected buildK8sExecPsqlCommand to reject CR in database")
	}
	envBadUser := env
	envBadUser.Database.Username = "app\nuser"
	if _, err := buildK8sExecPsqlCommand(envBadUser, query, true); err == nil {
		t.Errorf("expected buildK8sExecPsqlCommand to reject newline in username")
	}

	// Validate POSIX sh syntax when sh is available.
	if shPath, err := exec.LookPath("sh"); err == nil {
		for name, script := range map[string]string{
			"remoteRO": remoteRO,
			"remoteRW": remoteRW,
			"k8sRO":    k8sRO,
			"k8sRW":    k8sRW,
		} {
			cmd := exec.Command(shPath, "-n", "-c", script)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s failed sh -n syntax check: %v\noutput: %s\nscript: %s", name, err, string(out), script)
			}
		}
	}

	// Verify local psql invocation uses -X, -c, and PGOPTIONS=-c default_transaction_read_only=on.
	fakeBinDir := t.TempDir()
	fakePsql := filepath.Join(fakeBinDir, "psql")
	fakeScript := "#!/bin/sh\nprintf 'PGOPTIONS=%s\\nARGS=%s\\n' \"$PGOPTIONS\" \"$*\"\n"
	if err := os.WriteFile(fakePsql, []byte(fakeScript), 0o700); err != nil {
		t.Fatalf("write fake psql: %v", err)
	}
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PGOPTIONS", "-c default_transaction_read_only=off")

	stdout, stderr, stdoutTruncated, err := runLocalPsql(context.Background(), "127.0.0.1", 5432, "appdb", "appuser", "secret", "prefer", "SELECT 1", true)
	if err != nil {
		t.Fatalf("runLocalPsql failed: %v (stderr=%q)", err, stderr)
	}
	if stdoutTruncated {
		t.Fatalf("expected stdoutTruncated=false for small output")
	}
	if !strings.Contains(stdout, "PGOPTIONS=-c default_transaction_read_only=on") {
		t.Fatalf("expected PGOPTIONS read-only override in local psql env, got:\n%s", stdout)
	}
	if !strings.Contains(stdout, "-X --no-psqlrc") || !strings.Contains(stdout, "-c SELECT 1") {
		t.Fatalf("expected -X and -c SELECT 1 in local psql args, got:\n%s", stdout)
	}
}

func TestRunLocalPsqlBoundedBuffers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake psql requires unix shell")
	}
	origOut, origErr := maxLocalPsqlStdoutBytes, maxLocalPsqlStderrBytes
	maxLocalPsqlStdoutBytes = 32
	maxLocalPsqlStderrBytes = 24
	t.Cleanup(func() {
		maxLocalPsqlStdoutBytes = origOut
		maxLocalPsqlStderrBytes = origErr
	})

	fakeBinDir := t.TempDir()
	fakePsql := filepath.Join(fakeBinDir, "psql")
	script := `#!/bin/sh
if [ "$TEST_MODE" = "stderr" ]; then
  printf '0123456789abcdefghijklmnopqrstuvwxyz' >&2
  exit 2
fi
printf 'col\n0123456789abcdefghijklmnopqrstuvwxyz0123456789\n'
`
	if err := os.WriteFile(fakePsql, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake psql: %v", err)
	}
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	env := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessDirect, Database: "appdb", Username: "appuser"}}

	t.Setenv("TEST_MODE", "stdout")
	stdout, stderr, outTrunc, err := runLocalPsql(context.Background(), "127.0.0.1", 5432, "appdb", "appuser", "", "prefer", "SELECT 1", true)
	if err != nil {
		t.Fatalf("runLocalPsql stdout overflow failed: %v (stderr=%q)", err, stderr)
	}
	if !outTrunc || len(stdout) != 32 {
		t.Fatalf("expected stdout truncated at 32 bytes, got trunc=%v len=%d", outTrunc, len(stdout))
	}
	res := RunPostgresQuery(context.Background(), env, nil, "SELECT 1", 10)
	if !res.OK || !res.Truncated {
		t.Fatalf("expected RunPostgresQuery OK with Truncated=true, got %+v", res)
	}

	t.Setenv("TEST_MODE", "stderr")
	_, stderr, outTrunc, err = runLocalPsql(context.Background(), "127.0.0.1", 5432, "appdb", "appuser", "", "prefer", "SELECT 1", true)
	if err == nil {
		t.Fatal("expected error from failing fake psql")
	}
	if outTrunc {
		t.Fatal("expected stdoutTruncated=false on stderr-only overflow")
	}
	if !strings.Contains(stderr, "... (stderr truncated)") || !strings.HasPrefix(stderr, "0123456789abcdefghijklmn\n") {
		t.Fatalf("expected capped stderr with truncation marker, got %q", stderr)
	}
}

func TestStoreEncryptsPasswordsAtRest(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	const (
		wsID   = "ws-enc"
		dbPW   = "plain-db-secret-42"
		credPW = "plain-cred-secret-99"
	)
	created, err := store.Create(wsID, Environment{
		Name: "Encrypted Env",
		Kind: KindStaging,
		Database: DatabaseConfig{
			Enabled:  true,
			Password: dbPW,
		},
		Credentials: []Credential{
			{Label: "Admin", Username: "admin@example.com", Password: credPW},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Database.Password != dbPW || created.Credentials[0].Password != credPW {
		t.Fatalf("expected returned/cached passwords to remain plaintext, got db=%q cred=%q", created.Database.Password, created.Credentials[0].Password)
	}

	// Verify disk file stores enc:v1: ciphertext and never plaintext.
	envFile := filepath.Join(dataDir, "environments", wsID+".json")
	raw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	if strings.Contains(string(raw), dbPW) || strings.Contains(string(raw), credPW) {
		t.Fatalf("plaintext password leaked to disk:\n%s", string(raw))
	}
	var onDisk []Environment
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal on-disk json: %v", err)
	}
	if len(onDisk) != 1 {
		t.Fatalf("expected 1 env on disk, got %d", len(onDisk))
	}
	if !secretvault.IsEncrypted(onDisk[0].Database.Password) {
		t.Fatalf("expected enc:v1: DB password on disk, got %q", onDisk[0].Database.Password)
	}
	if !secretvault.IsEncrypted(onDisk[0].Credentials[0].Password) {
		t.Fatalf("expected enc:v1: credential password on disk, got %q", onDisk[0].Credentials[0].Password)
	}

	// Reload in a fresh store and confirm decryption back to plaintext.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	got, ok := reloaded.Get(wsID, created.ID)
	if !ok {
		t.Fatalf("expected reloaded env to exist")
	}
	if got.Database.Password != dbPW || !got.Database.HasPassword {
		t.Fatalf("unexpected reloaded DB password: %+v", got.Database)
	}
	if got.Credentials[0].Password != credPW || !got.Credentials[0].HasPassword {
		t.Fatalf("unexpected reloaded credential password: %+v", got.Credentials[0])
	}
}

func TestStoreLegacyPlaintextReloadWithoutVaultKey(t *testing.T) {
	dataDir := t.TempDir()
	envDir := filepath.Join(dataDir, "environments")
	if err := os.MkdirAll(envDir, 0o700); err != nil {
		t.Fatalf("mkdir environments: %v", err)
	}

	const (
		wsID   = "ws-legacy"
		dbPW   = "legacy-db-pw"
		credPW = "legacy-cred-pw"
	)
	legacy := []Environment{
		{
			ID:          "env-legacy",
			WorkspaceID: wsID,
			Name:        "Legacy Env",
			Slug:        "legacy-env",
			Kind:        KindDev,
			Database: DatabaseConfig{
				Enabled:  true,
				Password: dbPW,
			},
			Credentials: []Credential{
				{ID: "cred-1", Label: "Legacy User", Username: "u@example.com", Password: credPW},
			},
		},
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	envFile := filepath.Join(envDir, wsID+".json")
	if err := os.WriteFile(envFile, raw, 0o600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	got, ok := store.Get(wsID, "env-legacy")
	if !ok {
		t.Fatalf("expected legacy env loaded")
	}
	if got.Database.Password != dbPW || !got.Database.HasPassword {
		t.Fatalf("expected legacy DB plaintext with HasPassword=true, got %+v", got.Database)
	}
	if got.Credentials[0].Password != credPW || !got.Credentials[0].HasPassword {
		t.Fatalf("expected legacy cred plaintext with HasPassword=true, got %+v", got.Credentials[0])
	}

	// Reloading legacy plaintext must NOT create .vault.key.
	keyFile := filepath.Join(dataDir, "keys", secretvault.KeyFileName)
	if _, err := os.Stat(keyFile); !os.IsNotExist(err) {
		t.Fatalf("expected .vault.key NOT to exist after legacy plaintext load, stat err=%v", err)
	}

	// Saving an update migrates passwords on disk to enc:v1:.
	upd := got.Redacted()
	upd.Description = "migrated"
	if _, err := store.Update(wsID, got.ID, upd); err != nil {
		t.Fatalf("Update legacy env: %v", err)
	}
	migratedRaw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read migrated file: %v", err)
	}
	if strings.Contains(string(migratedRaw), dbPW) || strings.Contains(string(migratedRaw), credPW) {
		t.Fatalf("expected migrated file to encrypt legacy passwords, got:\n%s", string(migratedRaw))
	}
	var onDisk []Environment
	if err := json.Unmarshal(migratedRaw, &onDisk); err != nil {
		t.Fatalf("unmarshal migrated json: %v", err)
	}
	if !secretvault.IsEncrypted(onDisk[0].Database.Password) || !secretvault.IsEncrypted(onDisk[0].Credentials[0].Password) {
		t.Fatalf("expected enc:v1: after migration, got db=%q cred=%q", onDisk[0].Database.Password, onDisk[0].Credentials[0].Password)
	}
}

func TestParseTSVResult(t *testing.T) {
	raw := "id\tname\temail\n1\tAlice\talice@example.com\n2\tBob\tbob@example.com\n3\tCarol\tcarol@example.com\n(3 rows)\n"
	cols, rows, trunc := ParseTSVResult(raw, 2)
	if len(cols) != 3 || cols[0] != "id" || cols[2] != "email" {
		t.Fatalf("unexpected columns: %v", cols)
	}
	if len(rows) != 2 || !trunc {
		t.Fatalf("expected 2 rows with truncated=true, got len=%d trunc=%v", len(rows), trunc)
	}
	if rows[1][1] != "Bob" {
		t.Fatalf("unexpected row[1]: %v", rows[1])
	}

	// Prod environment always enforces read-only even if Database.ReadOnly is false
	prodEnv := Environment{
		Kind: KindProd,
		Database: DatabaseConfig{
			Enabled:  true,
			ReadOnly: false,
		},
	}
	res := RunPostgresQuery(context.Background(), prodEnv, nil, "DELETE FROM users", 10)
	if res.OK || !strings.Contains(res.Error, "read-only") {
		t.Fatalf("expected prod DELETE blocked by read-only safety, got %+v", res)
	}
}

func TestStoreConcurrentAccess(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsID = "ws-race"
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			e, err := store.Create(wsID, Environment{
				Name: "Env",
				Kind: KindDev,
			})
			if err != nil {
				t.Errorf("Create[%d]: %v", idx, err)
				return
			}
			_, _ = store.AddKnowledge(wsID, e.ID, KnowledgeEntry{
				Category: "general",
				Title:    "Note",
				Content:  "Concurrent test",
			})
			_ = store.List(wsID)
		}(i)
	}
	wg.Wait()
	if got := len(store.List(wsID)); got != 8 {
		t.Fatalf("expected 8 environments, got %d", got)
	}
}

func TestParseTSVResultExtremeMaxRows(t *testing.T) {
	raw := "id\tname\n1\tAlice\n2\tBob\n(2 rows)\n"
	cols, rows, trunc := ParseTSVResult(raw, math.MaxInt)
	if len(cols) != 2 || len(rows) != 2 || trunc {
		t.Fatalf("unexpected result for MaxInt maxRows: cols=%v rows=%v trunc=%v", cols, rows, trunc)
	}
}

func TestStoreAndSnippetFilePathSanitizesTraversal(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if p := store.filePath("../../escape"); filepath.Dir(p) != filepath.Clean(store.baseDir) {
		t.Fatalf("Store.filePath escaped %q: %q", store.baseDir, p)
	}
	snips, err := NewSnippetStore(dir)
	if err != nil {
		t.Fatalf("NewSnippetStore: %v", err)
	}
	if p := snips.filePath("../../escape"); filepath.Dir(p) != filepath.Clean(snips.baseDir) {
		t.Fatalf("SnippetStore.filePath escaped %q: %q", snips.baseDir, p)
	}
}
