package environments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

func TestValidateSQLSafetyLexerBypasses(t *testing.T) {
	allowedReadOnly := []string{
		// Comments (including nested block comments) and trailing semicolons
		"SELECT /* outer /* inner */ DELETE FROM users */ 1",
		"SELECT /* /* unclosed block comment",
		"SELECT 1; -- trailing comment",
		"SELECT 1; /* trailing comment */",
		"SELECT 1; /* outer /* inner */ */",
		"SELECT 1; -- trailing comment\n/* c2 */",
		"SELECT $a$foo$a$;",
		"SELECT $a$foo$a$; /* trailing comment */",
		"\\d users\n",
		// Dollar quoting edge cases
		"SELECT $$DROP TABLE users$$",
		"SELECT $tag$ok$inner$DROP TABLE users$inner$ok$tag$",
		"SELECT $tag$foo$tag$ || $$bar$$",
		"SELECT $$unterminated",
		"SELECT $tag + 1",
		"SELECT $1 + $2",
		// Escape / Unicode string literals & identifier prefixes
		`SELECT U&'a''b' AS x`,
		`SELECT E'abc\`,
		`SELECT fooU&"bar"`,
		`SELECT fooE'bar'`,
		`SELECT fooU&'bar'`,
		// Escaped double-quotes and empty double-quoted identifier
		`SELECT "col""name", "", "pg""_read_file" FROM t`,
	}
	for _, q := range allowedReadOnly {
		if err := ValidateSQLSafety(q, true); err != nil {
			t.Errorf("expected read-only query allowed, got error for %q: %v", q, err)
		}
	}

	// U&"..." is allowed only when readOnly=false (with no chaining or backslashes).
	if err := ValidateSQLSafety(`SELECT U&"a""b" FROM t`, false); err != nil {
		t.Errorf("expected U& identifier allowed when readOnly=false, got: %v", err)
	}

	blockedReadOnly := []string{
		// Empty / comment-only / literal-only / punctuation-only
		"/* only block comment */",
		"/* outer /* inner */ still comment */",
		"$$only dollar literal$$",
		";",
		"/* comment */ ; /* comment */",
		"/* c */ + /* c */",
		// Unicode escape bypass attempts
		`SELECT U&"\0064elete"`,
		`SELECT u&"\0073et_config"('search_path', 'evil', false)`,
		`SELECT U&"a""b"`,
		`SELECT U&'foo\' ; DROP TABLE users --'`,
		// Dollar-quoting bypass attempts
		"SELECT $$safe$$; DROP TABLE users",
		"SELECT $tag$/*$tag$ DELETE FROM users /*",
		"SELECT $a$foo$a$; SELECT $a$bar$a$",
		"$a$foo$a$; $a$bar$a$",
		"SELECT $a$foo$a$; $a$bar$a$",
		// Trailing semicolon before literals, identifiers, or malformed fragments
		"SELECT 1; $$bar$$",
		"SELECT 1; 'bar'",
		`SELECT 1; "bar"`,
		"SELECT 1; E'bar'",
		"SELECT 1; U&'bar'",
		`SELECT 1; U&"bar"`,
		"SELECT 1; /* comment */ $a$bar$a$",
		"SELECT 1; -- comment\n'bar'",
		"SELECT 1; /* unclosed",
		"SELECT 1; /*/",
		"SELECT 1; /* outer /* inner */",
		"SELECT 1; -- comment\n/* unclosed",
		"SELECT 1; $a$unterminated",
		"SELECT 1; 'unterminated",
		`SELECT 1; E'unterminated\`,
		"SELECT 1; U&'unterminated",
		`SELECT 1; U&"unterminated`,
		`SELECT 1; "unterminated`,
		"SELECT 1; $2",
		"SELECT 1; $a",
		"SELECT 1; ;",
		// Comment bypass attempts
		"SELECT /* outer /* inner */ */ DELETE FROM users",
		"WITH/**/d/**/AS/**/(DELETE/**/FROM/**/users/**/RETURNING/**/*)SELECT/**/*/**/FROM/**/d",
		"SELECT/*c*/pg_read_file('/etc/passwd')",
		"SELECT 1 -- comment\n; SELECT 2",
		"-- $a$\nDELETE FROM users",
		"/* $a$ */ DELETE FROM users /* $a$ */",
		"SELECT 'a' ; /* comment */ SELECT 'b'",
		// Nested CTEs & subqueries
		"WITH a AS (SELECT 1), b AS (WITH c AS (DELETE FROM x RETURNING *) SELECT * FROM c) SELECT * FROM b",
		"WITH a AS (SELECT 1) SELECT * FROM a WHERE EXISTS (SELECT setval('s', 1))",
		"WITH a AS (SELECT 1) SELECT * FROM a WHERE id IN (SELECT 1 FROM (WITH d AS (INSERT INTO x VALUES (1) RETURNING *) SELECT * FROM d) sub)",
		"EXPLAIN (ANALYZE) DELETE FROM users",
		"EXPLAIN WITH d AS (UPDATE users SET a=1 RETURNING *) SELECT * FROM d",
		// Blocked start keywords & DML/utility keywords & quoted uppercase functions
		"VALUES (1)",
		"SET search_path = public",
		"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN DELETE",
		"VACUUM users",
		"REINDEX TABLE users",
		"CLUSTER users",
		"CALL my_proc()",
		"DO $$ BEGIN END $$",
		`SELECT "PG_READ_FILE"('/etc/passwd')`,
		// Meta-command control char & chaining edge cases
		"\\d\rusers",
		"\\d\vusers",
		"\\d\fusers",
		"\\d users\r",
		"\\d users\v",
		"\\d users\f",
		"\\d\r",
		"\r\\d users",
		`\d users; DROP TABLE x`,
	}
	for _, q := range blockedReadOnly {
		if err := ValidateSQLSafety(q, true); err == nil {
			t.Errorf("expected read-only query BLOCKED, but succeeded: %q", q)
		}
	}

	// Trailing semicolon before a literal or malformed fragment must also be rejected when readOnly=false,
	// specifically as semicolon chaining rather than silently stripping the semicolon.
	for _, q := range []string{
		"$a$foo$a$; $a$bar$a$",
		"SELECT $a$foo$a$; $a$bar$a$",
		"SELECT 1; 'bar'",
		"SELECT 1; /* unclosed",
		"SELECT 1; $a$unterminated",
	} {
		for _, ro := range []bool{true, false} {
			err := ValidateSQLSafety(q, ro)
			if err == nil {
				t.Errorf("expected %q (readOnly=%v) blocked, but succeeded", q, ro)
			} else if !strings.Contains(err.Error(), "semicolon") {
				t.Errorf("expected semicolon chaining error for %q (readOnly=%v), got: %v", q, ro, err)
			}
		}
	}
	for _, q := range []string{"\\d users\r", "\\d users\v", "\\d users\f"} {
		if err := ValidateSQLSafety(q, false); err == nil {
			t.Errorf("expected meta-command %q blocked when readOnly=false", q)
		}
	}
}

func TestSnippetStoreCRUDErrorsAndEdgeCases(t *testing.T) {
	// Invalid dataDir cases.
	if _, err := NewSnippetStore("   "); err == nil {
		t.Fatal("expected error for blank dataDir")
	}
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}
	if _, err := NewSnippetStore(blockerFile); err == nil {
		t.Fatal("expected error when dataDir is a regular file")
	}

	dataDir := t.TempDir()
	store, err := NewSnippetStore(dataDir)
	if err != nil {
		t.Fatalf("NewSnippetStore: %v", err)
	}

	// List fallbacks for invalid workspace or empty env.
	if got := store.List("../escape", "env-1"); len(got) != 5 {
		t.Fatalf("expected built-ins for invalid wsID, got %d", len(got))
	}
	if got := store.List("ws-ok", "   "); len(got) != 5 {
		t.Fatalf("expected built-ins for empty envID, got %d", len(got))
	}

	// Create validation errors.
	if _, err := store.Create("ws-ok", "   ", SQLSnippet{Name: "A", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected error for empty envID on Create")
	}
	if _, err := store.Create("", "env-1", SQLSnippet{Name: "A", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected error for empty wsID on Create")
	}

	// Delete validation errors.
	if err := store.Delete("../bad", "env-1", "snip-1"); err == nil {
		t.Fatal("expected error for invalid wsID on Delete")
	}
	if err := store.Delete("ws-ok", "", "snip-1"); err == nil {
		t.Fatal("expected error for empty envID on Delete")
	}
	if err := store.Delete("ws-ok", "env-1", "  "); err == nil {
		t.Fatal("expected error for empty snippetID on Delete")
	}
	if err := store.Delete("ws-ok", "env-1", "builtin-custom"); !errors.Is(err, ErrBuiltInSnippet) {
		t.Fatalf("expected ErrBuiltInSnippet for builtin- prefix, got %v", err)
	}

	// Explicit custom ID and mixed-case valid category are preserved/normalized.
	s1, err := store.Create("ws-multi", "env-1", SQLSnippet{
		ID:       "custom-id-1",
		Name:     "First",
		Query:    "SELECT 1",
		Category: " Schema ",
	})
	if err != nil {
		t.Fatalf("Create s1: %v", err)
	}
	if s1.ID != "custom-id-1" || s1.Category != "schema" {
		t.Fatalf("unexpected s1: %+v", s1)
	}
	s2, err := store.Create("ws-multi", "env-1", SQLSnippet{
		Name:     "Second",
		Query:    "SELECT 2",
		Category: "migrations",
	})
	if err != nil {
		t.Fatalf("Create s2: %v", err)
	}
	// Delete one of two snippets (keeps env key), then delete last snippet (removes env key).
	if err := store.Delete("ws-multi", "env-1", s1.ID); err != nil {
		t.Fatalf("Delete s1: %v", err)
	}
	if got := store.List("ws-multi", "env-1"); len(got) != 6 || got[5].ID != s2.ID {
		t.Fatalf("expected s2 remaining, got %+v", got)
	}
	if err := store.Delete("ws-multi", "env-1", s2.ID); err != nil {
		t.Fatalf("Delete s2: %v", err)
	}
	if got := store.List("ws-multi", "env-1"); len(got) != 5 {
		t.Fatalf("expected only built-ins remaining, got %d", len(got))
	}

	// Corrupt JSON file triggers decode error on Create/Delete and falls back to built-ins on List.
	corruptPath := store.filePath("ws-corrupt")
	if err := os.WriteFile(corruptPath, []byte("{invalid json"), 0o600); err != nil {
		t.Fatalf("write corrupt snippets file: %v", err)
	}
	if got := store.List("ws-corrupt", "env-1"); len(got) != 5 {
		t.Fatalf("expected built-ins on corrupt file List, got %d", len(got))
	}
	if _, err := store.Create("ws-corrupt", "env-1", SQLSnippet{Name: "X", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected Create error on corrupt snippets file")
	}
	if err := store.Delete("ws-corrupt", "env-1", "snip-x"); err == nil {
		t.Fatal("expected Delete error on corrupt snippets file")
	}

	// Directory at snippets path triggers non-NotExist read error.
	dirPath := store.filePath("ws-dir")
	if err := os.MkdirAll(dirPath, 0o700); err != nil {
		t.Fatalf("mkdir snippets dir path: %v", err)
	}
	if _, err := store.Create("ws-dir", "env-1", SQLSnippet{Name: "X", Query: "SELECT 1"}); err == nil {
		t.Fatal("expected Create error when snippets file path is a directory")
	}

	// Null JSON file initializes empty map cleanly; loaded builtIn=true is forced to false.
	if err := os.WriteFile(store.filePath("ws-null"), []byte("null"), 0o600); err != nil {
		t.Fatalf("write null snippets file: %v", err)
	}
	if got := store.List("ws-null", "env-1"); len(got) != 5 {
		t.Fatalf("expected built-ins on null snippets file, got %d", len(got))
	}
	diskData := map[string][]SQLSnippet{
		"env-1": {{ID: "saved-1", Name: "Saved", Query: "SELECT 1", BuiltIn: true, Category: "INVALID"}},
	}
	raw, _ := json.Marshal(diskData)
	if err := os.WriteFile(store.filePath("ws-norm"), raw, 0o600); err != nil {
		t.Fatalf("write ws-norm: %v", err)
	}
	normList := store.List("ws-norm", "env-1")
	if len(normList) != 6 || normList[5].BuiltIn || normList[5].Category != "custom" {
		t.Fatalf("expected normalized snippet on load, got %+v", normList)
	}
}

func TestProbeHealthSSRFAndEdgeCases(t *testing.T) {
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	netguard.ClearSelfListenAddrs()
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())
	t.Cleanup(netguard.ClearSelfListenAddrs)

	ssrfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir-self":
			http.Redirect(w, r, selfSrv.URL+"/secret", http.StatusFound)
		case "/redir-meta-hex":
			http.Redirect(w, r, "http://0xA9FEA9FE/latest/meta-data/", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/custom-status":
			w.WriteHeader(299)
		case "/ok":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ssrfSrv.Close()

	// Additional SSRF rejections (direct, BaseURL fallback, invalid schemes, obfuscated/IPv6 IMDS).
	for _, env := range []Environment{
		{BaseURL: "http://169.254.170.2/v2/credentials"},
		{BaseURL: "http://[::ffff:169.254.169.254]/latest/meta-data/"},
		{HealthURL: "http://0251.0376.0251.0376/latest/meta-data/"},
		{HealthURL: "http://user:pass@169.254.169.254/latest/meta-data/"},
		{HealthURL: "javascript:alert(1)"},
		{HealthURL: "data:text/html,hi"},
		{HealthURL: "/relative/health"},
		{HealthURL: ssrfSrv.URL + "/redir-self"},
		{HealthURL: ssrfSrv.URL + "/redir-meta-hex"},
		{HealthURL: ssrfSrv.URL + "/loop"},
	} {
		res := ProbeHealth(context.Background(), env)
		if res.OK || strings.TrimSpace(res.Error) == "" {
			t.Errorf("expected ProbeHealth(%+v) rejected, got %+v", env, res)
		}
	}

	// nil context + whitespace HealthURL falling back to BaseURL.
	var nilCtx context.Context
	resNilCtx := ProbeHealth(nilCtx, Environment{HealthURL: "   ", BaseURL: ssrfSrv.URL + "/ok"})
	if !resNilCtx.OK || resNilCtx.StatusCode != http.StatusOK {
		t.Fatalf("expected healthy response with nil context and BaseURL fallback, got %+v", resNilCtx)
	}

	// Custom status code without standard StatusText falls back to resp.Status.
	resCustom := ProbeHealth(context.Background(), Environment{HealthURL: ssrfSrv.URL + "/custom-status"})
	if !resCustom.OK || resCustom.StatusCode != 299 || !strings.Contains(resCustom.StatusText, "299") {
		t.Fatalf("expected custom 299 status text fallback, got %+v", resCustom)
	}

	// Already canceled context fails fast.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	resCanceled := ProbeHealth(canceledCtx, Environment{HealthURL: ssrfSrv.URL + "/ok"})
	if resCanceled.OK || strings.TrimSpace(resCanceled.Error) == "" {
		t.Fatalf("expected canceled context failure, got %+v", resCanceled)
	}

	// Unreachable closed listener yields connection error.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()
	resClosed := ProbeHealth(context.Background(), Environment{HealthURL: closedURL})
	if resClosed.OK || strings.TrimSpace(resClosed.Error) == "" {
		t.Fatalf("expected unreachable server failure, got %+v", resClosed)
	}
}

func TestStoreEncryptedReloadAndErrors(t *testing.T) {
	// Invalid dataDir cases.
	if _, err := NewStore("   "); err == nil {
		t.Fatal("expected error for blank dataDir")
	}
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker file: %v", err)
	}
	if _, err := NewStore(blockerFile); err == nil {
		t.Fatal("expected error when dataDir is a regular file")
	}

	// 1. Encrypted store reload with key rotation/wrong key and tampered ciphertexts.
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	const wsID = "ws-enc-reload"
	created, err := store.Create(wsID, Environment{
		Name: "Vault Env",
		Kind: KindStaging,
		Database: DatabaseConfig{
			Enabled:  true,
			Password: "db-secret-value",
		},
		Credentials: []Credential{
			{Label: "Admin", Username: "admin@example.com", Password: "cred-secret-value"},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Updating DB password while masking credential password persists both encrypted and reloads accurately.
	upd := created.Redacted()
	upd.Database.Password = "db-secret-rotated"
	if _, err := store.Update(wsID, created.ID, upd); err != nil {
		t.Fatalf("Update rotated db password: %v", err)
	}
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	got, ok := reloaded.Get(wsID, created.ID)
	if !ok || got.Database.Password != "db-secret-rotated" || got.Credentials[0].Password != "cred-secret-value" {
		t.Fatalf("unexpected reloaded secrets: ok=%v db=%q cred=%q", ok, got.Database.Password, got.Credentials[0].Password)
	}

	// Replacing .vault.key causes reload decryption failure instead of returning raw ciphertext.
	wrongKeyDir := t.TempDir()
	wrongVault := secretvault.New(wrongKeyDir)
	otherCipher, err := wrongVault.Encrypt("other")
	if err != nil {
		t.Fatalf("wrongVault.Encrypt: %v", err)
	}
	envFile := store.filePath(wsID)
	raw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	var onDisk []Environment
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal on-disk env: %v", err)
	}

	// Tampered DB password ciphertext fails reload cleanly.
	tamperedDB := append([]Environment(nil), onDisk...)
	tamperedDB[0].Database.Password = otherCipher
	rawDB, _ := json.Marshal(tamperedDB)
	tamperedDBDir := t.TempDir()
	tStoreDB, err := NewStore(tamperedDBDir)
	if err != nil {
		t.Fatalf("NewStore tamperedDB: %v", err)
	}
	if err := os.WriteFile(tStoreDB.filePath(wsID), rawDB, 0o600); err != nil {
		t.Fatalf("write tampered DB env: %v", err)
	}
	if got := tStoreDB.List(wsID); len(got) != 0 {
		t.Fatalf("expected empty List on tampered DB ciphertext, got %+v", got)
	}
	if _, ok := tStoreDB.Get(wsID, created.ID); ok {
		t.Fatal("expected Get false on tampered DB ciphertext")
	}
	if _, err := tStoreDB.Create(wsID, Environment{Name: "Fail"}); err == nil {
		t.Fatal("expected Create error on tampered DB ciphertext")
	}
	if _, err := tStoreDB.Update(wsID, created.ID, Environment{Name: "Fail"}); err == nil {
		t.Fatal("expected Update error on tampered DB ciphertext")
	}
	if err := tStoreDB.Delete(wsID, created.ID); err == nil {
		t.Fatal("expected Delete error on tampered DB ciphertext")
	}
	if _, err := tStoreDB.AddKnowledge(wsID, created.ID, KnowledgeEntry{Title: "t", Content: "c"}); err == nil {
		t.Fatal("expected AddKnowledge error on tampered DB ciphertext")
	}
	if err := tStoreDB.DeleteKnowledge(wsID, created.ID, "k1"); err == nil {
		t.Fatal("expected DeleteKnowledge error on tampered DB ciphertext")
	}

	// Tampered credential password ciphertext (with valid/empty DB password) fails reload cleanly.
	tamperedCred := append([]Environment(nil), onDisk...)
	tamperedCred[0].Database.Password = ""
	tamperedCred[0].Credentials = []Credential{{ID: "c1", Label: "Admin", Password: "enc:v1:corrupted!!!"}}
	rawCred, _ := json.Marshal(tamperedCred)
	tamperedCredDir := t.TempDir()
	tStoreCred, err := NewStore(tamperedCredDir)
	if err != nil {
		t.Fatalf("NewStore tamperedCred: %v", err)
	}
	if err := os.WriteFile(tStoreCred.filePath(wsID), rawCred, 0o600); err != nil {
		t.Fatalf("write tampered cred env: %v", err)
	}
	if _, err := tStoreCred.Create(wsID, Environment{Name: "Fail"}); err == nil {
		t.Fatal("expected Create error on tampered credential ciphertext")
	}

	// Wrong vault key on existing encrypted file fails decryption on reload.
	otherStore, err := NewStore(wrongKeyDir)
	if err != nil {
		t.Fatalf("NewStore wrongKeyDir: %v", err)
	}
	if err := os.WriteFile(otherStore.filePath(wsID), raw, 0o600); err != nil {
		t.Fatalf("copy encrypted env to wrongKeyDir: %v", err)
	}
	if _, ok := otherStore.Get(wsID, created.ID); ok {
		t.Fatal("expected reload with wrong vault key to fail decryption")
	}

	// Corrupt JSON, null JSON, and directory path handling.
	if err := os.WriteFile(store.filePath("ws-corrupt"), []byte("{bad"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if len(store.List("ws-corrupt")) != 0 {
		t.Fatal("expected empty list for corrupt JSON")
	}
	if err := os.WriteFile(store.filePath("ws-null"), []byte("null"), 0o600); err != nil {
		t.Fatalf("write null file: %v", err)
	}
	if len(store.List("ws-null")) != 0 {
		t.Fatal("expected empty list for null JSON")
	}
	if err := os.MkdirAll(store.filePath("ws-dir"), 0o700); err != nil {
		t.Fatalf("mkdir dir path: %v", err)
	}
	if len(store.List("ws-dir")) != 0 {
		t.Fatal("expected empty list when file path is a directory")
	}

	// Normalize defaults when loading a minimal stored JSON env (stale HasPassword=true cleared).
	minimal := []Environment{{
		ID:       "env-min",
		Slug:     "min",
		Name:     "Min",
		Database: DatabaseConfig{HasPassword: true, ClearPassword: true},
		Credentials: []Credential{
			{ID: "c-min", Label: "Empty", HasPassword: true, ClearPassword: true},
		},
	}}
	minRaw, _ := json.Marshal(minimal)
	if err := os.WriteFile(store.filePath("ws-min"), minRaw, 0o600); err != nil {
		t.Fatalf("write min file: %v", err)
	}
	minEnv, ok := store.Get("ws-min", "env-min")
	if !ok || minEnv.Database.Engine != "postgres" || minEnv.Database.Port != 5432 ||
		minEnv.Database.SSLMode != "prefer" || minEnv.Database.AccessMode != DBAccessDirect ||
		minEnv.Database.HasPassword || minEnv.Credentials[0].HasPassword {
		t.Fatalf("unexpected normalized minimal env: ok=%v env=%+v", ok, minEnv)
	}
}

func TestStoreValidationSlugNormalizersAndContext(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Invalid workspace & empty ID guards.
	if len(store.List("../bad")) != 0 {
		t.Fatal("expected empty List for invalid wsID")
	}
	if _, ok := store.Get("ws\\bad", "e1"); ok {
		t.Fatal("expected Get false for invalid wsID")
	}
	if _, ok := store.Get("ws-1", "   "); ok {
		t.Fatal("expected Get false for empty envID")
	}
	if _, err := store.Create("ws/bad", Environment{Name: "X"}); err == nil {
		t.Fatal("expected Create error for invalid wsID")
	}
	if _, err := store.Create("ws-1", Environment{Name: "   "}); err == nil {
		t.Fatal("expected Create error for empty Name")
	}
	if _, err := store.Update("ws-1", "  ", Environment{Name: "X"}); err == nil {
		t.Fatal("expected Update error for empty envID")
	}
	if _, err := store.Update("..", "e1", Environment{Name: "X"}); err == nil {
		t.Fatal("expected Update error for invalid wsID")
	}
	if _, err := store.Update("ws-1", "missing", Environment{Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on Update, got %v", err)
	}
	if err := store.Delete("ws-1", "  "); err == nil {
		t.Fatal("expected Delete error for empty envID")
	}
	if err := store.Delete("..", "e1"); err == nil {
		t.Fatal("expected Delete error for invalid wsID")
	}
	if err := store.Delete("ws-1", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on Delete, got %v", err)
	}
	if _, err := store.AddKnowledge("..", "e1", KnowledgeEntry{Title: "t", Content: "c"}); err == nil {
		t.Fatal("expected AddKnowledge error for invalid wsID")
	}
	if _, err := store.AddKnowledge("ws-1", "e1", KnowledgeEntry{Title: "", Content: "c"}); err == nil {
		t.Fatal("expected AddKnowledge error for empty title")
	}
	if _, err := store.AddKnowledge("ws-1", "missing", KnowledgeEntry{Title: "t", Content: "c"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on AddKnowledge, got %v", err)
	}
	if err := store.DeleteKnowledge("..", "e1", "k1"); err == nil {
		t.Fatal("expected DeleteKnowledge error for invalid wsID")
	}
	if err := store.DeleteKnowledge("ws-1", "e1", " "); err == nil {
		t.Fatal("expected DeleteKnowledge error for empty entryID")
	}
	if err := store.DeleteKnowledge("ws-1", "missing", "k1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on DeleteKnowledge, got %v", err)
	}

	// Normalization, empty entries filtering, PasswordMask on new env, and slug deduplication.
	e1, err := store.Create("ws-norm", Environment{
		Name: "!!!",
		Slug: "   ",
		Kind: "unknown-kind",
		Database: DatabaseConfig{
			Enabled:    true,
			Port:       70000,
			AccessMode: "invalid-mode",
			Password:   PasswordMask,
		},
		Credentials: []Credential{
			{Label: "", Username: ""},
			{Label: "Masked", Username: "u1", Password: PasswordMask, LoginURL: "https://example.com/login"},
		},
		Links: []ResourceLink{
			{Label: "", Target: ""},
			{Kind: "bogus", Label: "Docs", Target: "https://docs.example.com", Description: "API docs"},
		},
		Knowledge: []KnowledgeEntry{
			{Title: "", Content: ""},
			{Category: "bogus", Source: "bogus", Title: "Note", Content: "Body", Tags: []string{" ", "tag1", "tag1"}},
		},
	})
	if err != nil {
		t.Fatalf("Create e1: %v", err)
	}
	if e1.Slug != "env" || e1.Kind != KindCustom || e1.Database.Port != 5432 ||
		e1.Database.AccessMode != DBAccessDirect || e1.Database.Password != "" || e1.Database.HasPassword {
		t.Fatalf("unexpected normalized e1: %+v", e1)
	}
	if len(e1.Credentials) != 1 || e1.Credentials[0].Password != "" || e1.Credentials[0].HasPassword {
		t.Fatalf("unexpected normalized credentials: %+v", e1.Credentials)
	}
	if len(e1.Links) != 1 || e1.Links[0].Kind != "url" {
		t.Fatalf("unexpected normalized links: %+v", e1.Links)
	}
	if len(e1.Knowledge) != 1 || e1.Knowledge[0].Category != "general" || e1.Knowledge[0].Source != "user" {
		t.Fatalf("unexpected normalized knowledge: %+v", e1.Knowledge)
	}

	e2, err := store.Create("ws-norm", Environment{Name: "!!!", Kind: KindQA})
	if err != nil {
		t.Fatalf("Create e2: %v", err)
	}
	if e2.Slug != "env-2" || e2.Kind != KindQA {
		t.Fatalf("expected deduplicated slug env-2 and kind qa, got %+v", e2)
	}

	// Update preserving name, kind, and slug; then deleting missing knowledge via slug lookup.
	upd, err := store.Update("ws-norm", e2.ID, Environment{
		Name: "",
		Kind: "",
		Slug: "",
	})
	if err != nil {
		t.Fatalf("Update e2 preserve fields: %v", err)
	}
	if upd.Name != "!!!" || upd.Kind != KindQA || upd.Slug != "env-2" {
		t.Fatalf("expected preserved fields on Update, got %+v", upd)
	}
	// Update with conflicting explicit slug appends -2 / -3.
	updSlug, err := store.Update("ws-norm", e2.ID, Environment{Slug: "env"})
	if err != nil {
		t.Fatalf("Update e2 slug collision: %v", err)
	}
	if updSlug.Slug != "env-2" {
		t.Fatalf("expected env-2 on collision, got %q", updSlug.Slug)
	}
	if err := store.DeleteKnowledge("ws-norm", "env", "no-such-knowledge"); err == nil {
		t.Fatal("expected error deleting missing knowledge entry")
	}

	// Redacted() with HasPassword=true and empty Password still masks.
	cRed := (Credential{Label: "A", HasPassword: true}).Redacted()
	dRed := (DatabaseConfig{HasPassword: true}).Redacted()
	if cRed.Password != PasswordMask || dRed.Password != PasswordMask {
		t.Fatalf("expected PasswordMask when HasPassword=true: cred=%+v db=%+v", cRed, dRed)
	}

	// BuildAgentContextBlock covers default DB values, K8sService/Selector, Notes, HealthURL, stored-locally mask, link description.
	ctxBlock := BuildAgentContextBlock(Environment{
		Name:        "Full",
		Slug:        "full",
		Kind:        KindProd,
		Protected:   true,
		Description: "Full desc",
		HealthURL:   "https://example.com/healthz",
		Database: DatabaseConfig{
			Enabled:        true,
			Host:           "db.local",
			Database:       "app",
			Username:       "u",
			K8sService:     "pg",
			K8sPodSelector: "app=pg",
			Notes:          "check replicas",
		},
		Credentials: []Credential{
			{Label: "Bot", Username: "bot", HasPassword: true, LoginURL: "https://example.com/login"},
		},
		Links: []ResourceLink{
			{Kind: "url", Label: "Runbook", Target: "https://wiki.example.com", Description: "Ops guide"},
		},
		Knowledge: []KnowledgeEntry{
			{Category: "general", Title: "NoTags", Content: "Plain"},
		},
	}, false)
	for _, want := range []string{"[PROTECTED]", "Health URL:", "postgres", "direct", "5432", "K8s Target:", "check replicas", "[stored locally]", "https://example.com/login", "Ops guide", "NoTags"} {
		if !strings.Contains(ctxBlock, want) {
			t.Errorf("context block missing %q:\n%s", want, ctxBlock)
		}
	}

	// BuildProdDevPreset defaults and slug collision handling.
	preset := BuildProdDevPreset("ws-p", "", "App_Prod", "App_Prod", "", "")
	if len(preset) != 2 || preset[0].Name != "App Production" {
		t.Fatalf("unexpected preset name: %+v", preset[0])
	}
	if preset[0].Slug == preset[1].Slug || preset[0].HealthURL != "" || preset[1].HealthURL != "" {
		t.Fatalf("expected deduplicated slugs and empty URLs, got prod=%+v dev=%+v", preset[0], preset[1])
	}
	preset2 := BuildProdDevPreset("ws-p", "Svc", "custom-ns", "", "", "")
	if preset2[1].KubeNamespace != "custom-ns-dev" {
		t.Fatalf("expected derived dev namespace custom-ns-dev, got %q", preset2[1].KubeNamespace)
	}
}

func TestRunPostgresQueryAndHelpers(t *testing.T) {
	// Disabled DB returns immediately.
	if res := RunPostgresQuery(context.Background(), Environment{}, nil, "SELECT 1", 0); res.OK || !strings.Contains(res.Error, "not enabled") {
		t.Fatalf("expected disabled DB error, got %+v", res)
	}

	// SSH modes reject nil store or empty SSHHostID.
	for _, mode := range []DBAccessMode{DBAccessSSHTunnel, DBAccessSSHK8sExec} {
		envNoHost := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: mode}}
		if res := RunPostgresQuery(context.Background(), envNoHost, nil, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "ssh store is required") {
			t.Fatalf("expected nil sshStore error for %s, got %+v", mode, res)
		}
		sshStore, err := sshclient.NewStore(t.TempDir())
		if err != nil {
			t.Fatalf("sshclient.NewStore: %v", err)
		}
		if res := RunPostgresQuery(context.Background(), envNoHost, sshStore, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "sshHostId is required") {
			t.Fatalf("expected missing sshHostId error for %s, got %+v", mode, res)
		}
		envBadPW := Environment{
			Database: DatabaseConfig{Enabled: true, AccessMode: mode, SSHHostID: "missing", Password: "bad\npw"},
		}
		if mode == DBAccessSSHK8sExec {
			if res := RunPostgresQuery(context.Background(), envBadPW, sshStore, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "pgpass") {
				t.Fatalf("expected k8s pgpass error, got %+v", res)
			}
			envMissing := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: mode, SSHHostID: "missing"}}
			if res := RunPostgresQuery(context.Background(), envMissing, sshStore, "SELECT 1", 10); res.OK || res.Error == "" {
				t.Fatalf("expected k8s exec error for missing SSH host, got %+v", res)
			}
		}
	}

	// Build helpers cover wildcard pgpass fields, K8sService, and default selector/namespace.
	remoteWild, err := buildRemotePsqlCommand("", 0, "", "", "pw", "", "SELECT 1", true)
	if err != nil || !strings.Contains(remoteWild, "*:*:*:*:pw") {
		t.Fatalf("expected wildcard pgpass entry, err=%v cmd=%s", err, remoteWild)
	}
	k8sSvc, err := buildK8sExecPsqlCommand(Environment{Database: DatabaseConfig{K8sService: "db", Password: "pw"}}, "SELECT 1", false)
	if err != nil || !strings.Contains(k8sSvc, "-n 'default'") || !strings.Contains(k8sSvc, "svc/db") || !strings.Contains(k8sSvc, "*:*:*:*:pw") {
		t.Fatalf("unexpected k8sSvc command, err=%v cmd=%s", err, k8sSvc)
	}
	k8sDefault, err := buildK8sExecPsqlCommand(Environment{}, "SELECT 1", true)
	if err != nil || !strings.Contains(k8sDefault, "app=postgres") {
		t.Fatalf("unexpected k8sDefault command, err=%v cmd=%s", err, k8sDefault)
	}

	// ParseTSVResult edge cases.
	if cols, rows, trunc := ParseTSVResult("  \r\n\t\r\n", 0); cols != nil || rows != nil || trunc {
		t.Fatalf("expected empty result for whitespace input, got cols=%v rows=%v trunc=%v", cols, rows, trunc)
	}
	if cols, rows, trunc := ParseTSVResult("\n\nid\tname\r\n1\tAlice\r\n(1 row)\n", 0); len(cols) != 2 || len(rows) != 1 || trunc {
		t.Fatalf("expected 1 row with CRLF and singular footer, got cols=%v rows=%v trunc=%v", cols, rows, trunc)
	}
	if cols, rows, trunc := ParseTSVResult("only_header\n", 10); len(cols) != 1 || len(rows) != 0 || trunc {
		t.Fatalf("expected header-only result, got cols=%v rows=%v trunc=%v", cols, rows, trunc)
	}

	// Fake psql for direct execution, ListPostgresTables, TestPostgresConnection, truncation, and errors.
	t.Run("DirectWithFakePsql", func(t *testing.T) {
		binDir := t.TempDir()
		script := `#!/bin/sh
case "$TEST_MODE" in
  tables)
    printf 'table_schema\ttable_name\ttable_type\trow_estimate\npublic\tusers\tBASE TABLE\t42\npublic\t\tVIEW\t0\n'
    ;;
  large)
    printf 'col\n%s\n' "$(printf '%033000d' 0)"
    ;;
  fail_stderr)
    echo "boom stderr" >&2
    exit 2
    ;;
  fail_silent)
    exit 3
    ;;
  *)
    printf 'current_database\tcurrent_user\tversion\nappdb\tappuser\tPG 16\n'
    ;;
esac
`
		if err := os.WriteFile(filepath.Join(binDir, "psql"), []byte(script), 0o700); err != nil {
			t.Fatalf("write fake psql: %v", err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
		env := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessDirect, Database: "appdb", Username: "appuser"}}

		var nilCtx context.Context
		t.Setenv("TEST_MODE", "conn")
		connRes := TestPostgresConnection(nilCtx, env, nil)
		if !connRes.OK || connRes.RowCount != 1 {
			t.Fatalf("expected TestPostgresConnection OK, got %+v", connRes)
		}

		t.Setenv("TEST_MODE", "tables")
		tables, tblRes := ListPostgresTables(context.Background(), env, nil)
		if !tblRes.OK || len(tables) != 1 || tables[0].Name != "users" || tables[0].RowEstimate != "42" {
			t.Fatalf("unexpected tables result: res=%+v tables=%+v", tblRes, tables)
		}
		if tbls, failRes := ListPostgresTables(context.Background(), Environment{}, nil); failRes.OK || len(tbls) != 0 {
			t.Fatalf("expected disabled ListPostgresTables failure, got %+v %+v", tbls, failRes)
		}

		t.Setenv("TEST_MODE", "large")
		largeRes := RunPostgresQuery(context.Background(), env, nil, "SELECT 1", 99999)
		if !largeRes.OK || !strings.Contains(largeRes.RawOutput, "... (truncated)") {
			t.Fatalf("expected truncated RawOutput for >32KiB output, got ok=%v len=%d", largeRes.OK, len(largeRes.RawOutput))
		}

		t.Setenv("TEST_MODE", "fail_stderr")
		errStderr := RunPostgresQuery(context.Background(), env, nil, "SELECT 1", 10)
		if errStderr.OK || !strings.Contains(errStderr.Error, "boom stderr") {
			t.Fatalf("expected stderr error message, got %+v", errStderr)
		}

		t.Setenv("TEST_MODE", "fail_silent")
		errSilent := RunPostgresQuery(context.Background(), env, nil, "SELECT 1", 10)
		if errSilent.OK || errSilent.Error == "" {
			t.Fatalf("expected exit error message without stderr, got %+v", errSilent)
		}

		// SSH tunnel with psql in PATH fails cleanly when SSH host does not exist.
		sshStore, err := sshclient.NewStore(t.TempDir())
		if err != nil {
			t.Fatalf("sshclient.NewStore: %v", err)
		}
		tunEnv := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessSSHTunnel, SSHHostID: "missing"}}
		if res := RunPostgresQuery(context.Background(), tunEnv, sshStore, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "open ssh tunnel") {
			t.Fatalf("expected open ssh tunnel error, got %+v", res)
		}
	})

	t.Run("WithoutPsqlInPath", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		env := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessDirect}}
		if res := RunPostgresQuery(context.Background(), env, nil, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "psql binary not found") {
			t.Fatalf("expected missing psql error, got %+v", res)
		}
		sshStore, err := sshclient.NewStore(t.TempDir())
		if err != nil {
			t.Fatalf("sshclient.NewStore: %v", err)
		}
		badPWEnv := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessSSHTunnel, SSHHostID: "missing", Password: "bad\npw"}}
		if res := RunPostgresQuery(context.Background(), badPWEnv, sshStore, "SELECT 1", 10); res.OK || !strings.Contains(res.Error, "pgpass") {
			t.Fatalf("expected remote psql pgpass error, got %+v", res)
		}
		remoteEnv := Environment{Database: DatabaseConfig{Enabled: true, AccessMode: DBAccessSSHTunnel, SSHHostID: "missing"}}
		if res := RunPostgresQuery(context.Background(), remoteEnv, sshStore, "SELECT 1", 10); res.OK || !strings.Contains(res.AccessPath, "ssh_remote_psql") {
			t.Fatalf("expected ssh_remote_psql fallback error, got %+v", res)
		}
	})
}
