package pipeline

import (
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestResolvePRReviewPolicy_GlobalAndProjectOverride(t *testing.T) {
	// Default resolves strong model for workspace provider
	eff := config.ResolvePRReviewPolicy(nil, nil, "antigravity")
	if !eff.AutoReviewPipelinePRs || !eff.PostComment {
		t.Fatalf("expected default AutoReviewPipelinePRs=true and PostComment=true, got %+v", eff)
	}
	if eff.Model != "gemini-4-neon-xhigh" {
		t.Fatalf("expected strong default model gemini-4-neon-xhigh for antigravity, got %q", eff.Model)
	}

	// Global policy sets claude-code + claude-opus-4-6
	global := config.PRReviewPolicy{
		AutoReviewPipelinePRs: true,
		Provider:              "claude-code",
		Model:                 "claude-opus-4-6",
		Effort:                "high",
		PostComment:           true,
		ExtraInstructions:     "Global checklist",
	}
	effGlobal := config.ResolvePRReviewPolicy(&global, nil, "antigravity")
	if effGlobal.Provider != "claude-code" || effGlobal.Model != "claude-opus-4-6" {
		t.Fatalf("expected global provider/model, got %+v", effGlobal)
	}

	// Project override switches to codex (empty model -> auto strong model o3) and inherits global instructions
	wsOverride := config.PRReviewPolicy{
		AutoReviewPipelinePRs: true,
		Provider:              "codex",
		PostComment:           false,
	}
	effWS := config.ResolvePRReviewPolicy(&global, &wsOverride, "antigravity")
	if effWS.Provider != "codex" || effWS.Model != "o3" {
		t.Fatalf("expected workspace override codex/o3, got %+v", effWS)
	}
	if effWS.PostComment {
		t.Fatalf("expected workspace override PostComment=false")
	}
	if effWS.ExtraInstructions != "Global checklist" {
		t.Fatalf("expected inherited ExtraInstructions, got %q", effWS.ExtraInstructions)
	}
}

func TestParseForgePRReviewOutput(t *testing.T) {
	raw := "Hier ist meine Analyse:\n```json\n" +
		`{"verdict":"CHANGES_REQUESTED","summary":"Fehlender Auth-Check im Endpoint.","findings":[{"severity":"CRITICAL","file":"internal/server/api.go","line":42,"title":"Auth fehlt","message":"Route ist ungeschützt","suggestion":"Middleware prüfen"}]}` +
		"\n```"
	verdict, summary, findings := parseForgePRReviewOutput(raw)
	if verdict != "CHANGES_REQUESTED" {
		t.Fatalf("expected CHANGES_REQUESTED, got %q", verdict)
	}
	if summary != "Fehlender Auth-Check im Endpoint." {
		t.Fatalf("unexpected summary: %q", summary)
	}
	if len(findings) != 1 || findings[0].Severity != "critical" || findings[0].Line != 42 {
		t.Fatalf("unexpected findings: %+v", findings)
	}

	// Prose fallback
	v2, s2, _ := parseForgePRReviewOutput("VERDICT: PASS\nNo CHANGES_REQUESTED.")
	if v2 != "PASS" || s2 == "" {
		t.Fatalf("expected prose fallback PASS, got (%q, %q)", v2, s2)
	}
}

func TestExtractPRNumberFromURL(t *testing.T) {
	cases := map[string]int{
		"https://gitlab.example.com/group/sub/repo/-/merge_requests/128": 128,
		"https://github.com/org/repo/pull/42":                            42,
		"https://github.com/org/repo/issues/9":                           0,
		"":                                                               0,
	}
	for u, want := range cases {
		if got := extractPRNumberFromURL(u); got != want {
			t.Errorf("extractPRNumberFromURL(%q) = %d, want %d", u, got, want)
		}
	}
}
