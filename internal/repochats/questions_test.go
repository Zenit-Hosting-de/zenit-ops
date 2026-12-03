package repochats

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestExtractQuestionsFromMarkdown_GermanNumberedAndBulletedOptions(t *testing.T) {
	t.Run("numbered options with Empfohlen and em-dash/colon descriptions", func(t *testing.T) {
		md := `Ich habe das Backend geprüft. Bevor ich weitermache, eine Rückfrage:

Welche Datenbank soll für die Session-Speicherung verwendet werden?
1. **PostgreSQL** (Empfohlen) — Volle ACID-Konsistenz und bereits im Stack vorhanden
2. **Redis** – Sehr schnell für kurzlebige Sessions
3. **SQLite**: Leichtgewichtig ohne separaten Dienst
`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		q := qs[0]
		if q.ID != "q-md-1" || q.Source != "markdown" {
			t.Fatalf("unexpected id/source: %+v", q)
		}
		if q.Question != "Welche Datenbank soll für die Session-Speicherung verwendet werden?" {
			t.Fatalf("unexpected question text: %q", q.Question)
		}
		if len(q.Options) != 3 {
			t.Fatalf("expected 3 options, got %d: %+v", len(q.Options), q.Options)
		}
		if q.Options[0].ID != "opt-1" || q.Options[0].Label != "PostgreSQL" || !q.Options[0].Recommended ||
			q.Options[0].Description != "Volle ACID-Konsistenz und bereits im Stack vorhanden" {
			t.Fatalf("unexpected option[0]: %+v", q.Options[0])
		}
		if q.Options[1].ID != "opt-2" || q.Options[1].Label != "Redis" || q.Options[1].Recommended ||
			q.Options[1].Description != "Sehr schnell für kurzlebige Sessions" {
			t.Fatalf("unexpected option[1]: %+v", q.Options[1])
		}
		if q.Options[2].ID != "opt-3" || q.Options[2].Label != "SQLite" || q.Options[2].Recommended ||
			q.Options[2].Description != "Leichtgewichtig ohne separaten Dienst" {
			t.Fatalf("unexpected option[2]: %+v", q.Options[2])
		}
	})

	t.Run("heading question with blank line and bulleted options plus MultiSelect", func(t *testing.T) {
		md := `### Welche Komponenten sollen im Release enthalten sein? (Mehrfachauswahl)

- **Backend API** [Empfohlen] — Neue Endpunkte unter /api/v2
- **Frontend UI** - Interaktive Fragekarten im Repo-Chat
- **CLI Runner**: Verbesserte Stream-JSON-Auswertung
`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		q := qs[0]
		if !q.MultiSelect {
			t.Fatalf("expected MultiSelect=true for Mehrfachauswahl cue")
		}
		if q.Question != "Welche Komponenten sollen im Release enthalten sein?" {
			t.Fatalf("unexpected cleaned question: %q", q.Question)
		}
		if len(q.Options) != 3 {
			t.Fatalf("expected 3 options, got %d: %+v", len(q.Options), q.Options)
		}
		if q.Options[0].Label != "Backend API" || !q.Options[0].Recommended {
			t.Fatalf("unexpected option[0]: %+v", q.Options[0])
		}
		if q.Options[1].Label != "Frontend UI" || q.Options[1].Description != "Interaktive Fragekarten im Repo-Chat" {
			t.Fatalf("unexpected option[1]: %+v", q.Options[1])
		}
		if q.Options[2].Label != "CLI Runner" || q.Options[2].Description != "Verbesserte Stream-JSON-Auswertung" {
			t.Fatalf("unexpected option[2]: %+v", q.Options[2])
		}
	})

	t.Run("Option A prefix and bold single-option bullet", func(t *testing.T) {
		md := `Wie soll die Fehlerbehandlung erfolgen?
Option A (Empfohlen): Fail-Fast — Sofort abbrechen beim ersten Fehler
Option B: Best-Effort — Alle Fehler sammeln und am Ende melden
`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 || len(qs[0].Options) != 2 {
			t.Fatalf("expected 1 question with 2 options, got %+v", qs)
		}
		if qs[0].Options[0].Label != "Fail-Fast" || !qs[0].Options[0].Recommended ||
			qs[0].Options[0].Description != "Sofort abbrechen beim ersten Fehler" {
			t.Fatalf("unexpected option[0]: %+v", qs[0].Options[0])
		}
		if qs[0].Options[1].Label != "Best-Effort" || qs[0].Options[1].Description != "Alle Fehler sammeln und am Ende melden" {
			t.Fatalf("unexpected option[1]: %+v", qs[0].Options[1])
		}
	})
}

func TestExtractQuestionsFromMarkdown_MultipleNumberedQuestionsWithSubOptions(t *testing.T) {
	md := `Bevor ich mit der Umsetzung starte, kläre bitte diese drei Punkte:

1. **Datenbank**: Welche Datenbank soll eingesetzt werden?
   - **PostgreSQL** (Empfohlen) — Bereits im Produktiv-Cluster vorhanden
   - **SQLite** — Zero-Config für lokale Entwicklung
2. **Auth**: Welches Auth-Verfahren bevorzugst du?
   a) **JWT** — Stateless Tokens für Microservices
   b) **Session-Cookie** — Serverseitige Sessions mit Revocation
3. **Deployment**: Welche Umgebungen sollen aktualisiert werden? (mehrere möglich)
   1. Staging
   2. Produktion
`
	qs := ExtractQuestionsFromMarkdown(md)
	if len(qs) != 3 {
		t.Fatalf("expected 3 distinct questions (must NOT confuse Q2/Q3 as options of Q1), got %d: %+v", len(qs), qs)
	}

	if qs[0].ID != "q-md-1" || qs[0].Header != "Datenbank" || qs[0].Question != "Welche Datenbank soll eingesetzt werden?" {
		t.Fatalf("unexpected Q1: %+v", qs[0])
	}
	if len(qs[0].Options) != 2 || qs[0].Options[0].Label != "PostgreSQL" || !qs[0].Options[0].Recommended || qs[0].Options[1].Label != "SQLite" {
		t.Fatalf("unexpected Q1 options: %+v", qs[0].Options)
	}

	if qs[1].ID != "q-md-2" || qs[1].Header != "Auth" || qs[1].Question != "Welches Auth-Verfahren bevorzugst du?" {
		t.Fatalf("unexpected Q2: %+v", qs[1])
	}
	if len(qs[1].Options) != 2 || qs[1].Options[0].Label != "JWT" || qs[1].Options[1].Label != "Session-Cookie" {
		t.Fatalf("unexpected Q2 options: %+v", qs[1].Options)
	}

	if qs[2].ID != "q-md-3" || qs[2].Header != "Deployment" || !qs[2].MultiSelect {
		t.Fatalf("unexpected Q3: %+v", qs[2])
	}
	if len(qs[2].Options) != 2 || qs[2].Options[0].Label != "Staging" || qs[2].Options[1].Label != "Produktion" {
		t.Fatalf("unexpected Q3 options: %+v", qs[2].Options)
	}

	// Numbered questions WITHOUT sub-options must also remain separate questions.
	bareMD := `1. Welcher Port soll für den Healthcheck genutzt werden?
2. Soll ich danach direkt die Tests ausführen?`
	bareQs := ExtractQuestionsFromMarkdown(bareMD)
	if len(bareQs) != 2 {
		t.Fatalf("expected 2 separate numbered questions, got %d: %+v", len(bareQs), bareQs)
	}
	if len(bareQs[0].Options) != 0 {
		t.Fatalf("expected open W-question Q1 to have 0 options, got %+v", bareQs[0].Options)
	}
	if len(bareQs[1].Options) != 2 || bareQs[1].Options[0].Label != "Ja, bitte umsetzen" {
		t.Fatalf("expected German binary options on Q2, got %+v", bareQs[1].Options)
	}
}

func TestExtractQuestionsFromMarkdown_InlineParentheticalChoices(t *testing.T) {
	t.Run("trailing slash choices after question mark", func(t *testing.T) {
		md := `Soll der Login per JWT oder Session-Cookie laufen? (JWT / Session-Cookie)`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		if qs[0].Question != "Soll der Login per JWT oder Session-Cookie laufen?" {
			t.Fatalf("unexpected question text: %q", qs[0].Question)
		}
		if len(qs[0].Options) != 2 || qs[0].Options[0].Label != "JWT" || qs[0].Options[1].Label != "Session-Cookie" {
			t.Fatalf("unexpected inline options: %+v", qs[0].Options)
		}
	})

	t.Run("Ja/Nein inline choices", func(t *testing.T) {
		md := `Soll der Cache beim Start automatisch geleert werden? (Ja / Nein)`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 || len(qs[0].Options) != 2 {
			t.Fatalf("expected 1 question with 2 inline options, got %+v", qs)
		}
		if qs[0].Options[0].Label != "Ja" || qs[0].Options[1].Label != "Nein" {
			t.Fatalf("unexpected Ja/Nein options: %+v", qs[0].Options)
		}
	})

	t.Run("pre-question inline choices and path non-choices", func(t *testing.T) {
		md := `Welches Export-Format bevorzugst du (JSON / YAML / TOML)?`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 || len(qs[0].Options) != 3 {
			t.Fatalf("expected 1 question with 3 inline options, got %+v", qs)
		}
		if qs[0].Options[0].Label != "JSON" || qs[0].Options[1].Label != "YAML" || qs[0].Options[2].Label != "TOML" {
			t.Fatalf("unexpected options: %+v", qs[0].Options)
		}

		// File path inside parentheses must NOT be misparsed as slash options.
		pathMD := `Soll ich den Handler in (internal/repochats/manager.go) direkt erweitern?`
		pathQs := ExtractQuestionsFromMarkdown(pathMD)
		if len(pathQs) != 1 {
			t.Fatalf("expected 1 question, got %d", len(pathQs))
		}
		// Should fall back to binary German options, NOT split the file path!
		if len(pathQs[0].Options) != 2 || pathQs[0].Options[0].Label != "Ja, bitte umsetzen" {
			t.Fatalf("expected binary fallback instead of path split, got %+v", pathQs[0].Options)
		}
	})
}

func TestExtractQuestionsFromMarkdown_BinaryDecisionFallback(t *testing.T) {
	t.Run("German binary decision question", func(t *testing.T) {
		md := `Ich habe alle betroffenen Stellen gefunden. Soll ich das direkt im Backend umsetzen?`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		if qs[0].Question != "Soll ich das direkt im Backend umsetzen?" {
			t.Fatalf("expected extracted final question sentence, got %q", qs[0].Question)
		}
		if len(qs[0].Options) != 2 {
			t.Fatalf("expected 2 German binary options, got %+v", qs[0].Options)
		}
		if qs[0].Options[0].Label != "Ja, bitte umsetzen" || !qs[0].Options[0].Recommended {
			t.Fatalf("unexpected option[0]: %+v", qs[0].Options[0])
		}
		if qs[0].Options[1].Label != "Nein, erst anders planen" || qs[0].Options[1].Recommended {
			t.Fatalf("unexpected option[1]: %+v", qs[0].Options[1])
		}
	})

	t.Run("English binary decision question", func(t *testing.T) {
		md := `The schema diff looks clean. Should I apply this migration now?`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		if qs[0].Question != "Should I apply this migration now?" {
			t.Fatalf("unexpected question text: %q", qs[0].Question)
		}
		if len(qs[0].Options) != 2 {
			t.Fatalf("expected 2 English binary options, got %+v", qs[0].Options)
		}
		if qs[0].Options[0].Label != "Yes, go ahead" || !qs[0].Options[0].Recommended {
			t.Fatalf("unexpected option[0]: %+v", qs[0].Options[0])
		}
		if qs[0].Options[1].Label != "No, let's adjust first" || qs[0].Options[1].Recommended {
			t.Fatalf("unexpected option[1]: %+v", qs[0].Options[1])
		}
	})

	t.Run("open W-questions must NOT receive synthetic binary options", func(t *testing.T) {
		md := `Welche Datenbank soll ich verwenden?
What should I name the new endpoint?`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 2 {
			t.Fatalf("expected 2 open questions, got %d: %+v", len(qs), qs)
		}
		if len(qs[0].Options) != 0 || len(qs[1].Options) != 0 {
			t.Fatalf("open W-questions must have 0 synthetic options, got q0=%+v q1=%+v", qs[0].Options, qs[1].Options)
		}
	})
}

func TestExtractQuestionsFromMarkdown_ZeroFalsePositivesOnCodeURLsAndRhetoric(t *testing.T) {
	md := `Ich habe die Implementierung abgeschlossen. Hier eine Übersicht:

` + "```ts" + `
const x = a ? b : c;
const name = user?.profile?.displayName ?? "Gast";
const url = "https://api.example.com/login?next=/app";
// Soll ich das hier ausführen?
` + "```" + `

` + "~~~sql" + `
SELECT * FROM users WHERE id = ?
AND active = ?;
~~~` + `

Inline nutzen wir ` + "`const x = a ? b : c`" + `, optional chaining ` + "`foo?.bar`" + ` und ` + "`SELECT * FROM users WHERE id = ?`" + `.
Die Callback-URL lautet https://api.example.com/login?next=/app und der Link [Login](https://api.example.com/auth?prompt=consent) funktioniert.
Bare SQL:
SELECT * FROM users WHERE id = ?

| Feld | Status? |
| --- | --- |
| Build | Grün |

## Warum schlägt der alte Test fehl?

Der alte Test schlägt fehl, weil ein Zeitstempel fest kodiert war. Ich habe das bereits korrigiert.

Ok?
`
	qs := ExtractQuestionsFromMarkdown(md)
	if len(qs) != 0 {
		t.Fatalf("expected 0 false-positive questions from code blocks, inline code, URLs, tables, short fragments, and FAQ headings, got %d: %+v", len(qs), qs)
	}
}

func TestExtractQuestionsFromToolData(t *testing.T) {
	t.Run("Claude AskUserQuestion style with []map[string]any and nested input", func(t *testing.T) {
		data := map[string]any{
			"toolName": "AskUserQuestion",
			"questions": []map[string]any{
				{
					"header":      "Auth",
					"question":    "Which authentication flow should we use?",
					"multiSelect": false,
					"options": []map[string]any{
						{"label": "(Recommended) OAuth2 PKCE", "description": "Best security for SPA clients"},
						{"label": "Session Cookie (Empfohlen)", "description": "Server-side revocation"},
						{"label": "API Key", "description": "Simple machine-to-machine auth"},
					},
				},
			},
		}

		qs := ExtractQuestionsFromToolData(data)
		if len(qs) != 1 {
			t.Fatalf("expected 1 tool question, got %d: %+v", len(qs), qs)
		}
		q := qs[0]
		if q.ID != "q-tool-1" || q.Source != "tool" || q.Header != "Auth" || q.MultiSelect {
			t.Fatalf("unexpected question metadata: %+v", q)
		}
		if len(q.Options) != 3 {
			t.Fatalf("expected 3 options, got %+v", q.Options)
		}
		if q.Options[0].ID != "opt-1" || q.Options[0].Label != "OAuth2 PKCE" || !q.Options[0].Recommended ||
			q.Options[0].Description != "Best security for SPA clients" {
			t.Fatalf("unexpected option[0]: %+v", q.Options[0])
		}
		if q.Options[1].ID != "opt-2" || q.Options[1].Label != "Session Cookie" || !q.Options[1].Recommended {
			t.Fatalf("unexpected option[1]: %+v", q.Options[1])
		}
		if q.Options[2].ID != "opt-3" || q.Options[2].Label != "API Key" || q.Options[2].Recommended {
			t.Fatalf("unexpected option[2]: %+v", q.Options[2])
		}
	})

	t.Run("Antigravity ask_question style with []any, is_multi_select, and string options", func(t *testing.T) {
		data := map[string]any{
			"toolName": "ask_question",
			"input": map[string]any{
				"questions": []any{
					map[string]any{
						"question":        "Welche Layer sollen angepasst werden?",
						"is_multi_select": true,
						"options": []any{
							"(Empfohlen) Backend",
							"Frontend",
							"Daemon",
						},
					},
				},
			},
		}

		qs := ExtractQuestionsFromToolData(data)
		if len(qs) != 1 {
			t.Fatalf("expected 1 tool question, got %d", len(qs))
		}
		q := qs[0]
		if !q.MultiSelect || q.Source != "tool" || q.ID != "q-tool-1" {
			t.Fatalf("unexpected question: %+v", q)
		}
		if len(q.Options) != 3 || q.Options[0].Label != "Backend" || !q.Options[0].Recommended || q.Options[1].Label != "Frontend" {
			t.Fatalf("unexpected string options: %+v", q.Options)
		}
	})

	t.Run("nil or unrelated tool data returns nil", func(t *testing.T) {
		if qs := ExtractQuestionsFromToolData(nil); qs != nil {
			t.Fatalf("expected nil for nil data, got %+v", qs)
		}
		if qs := ExtractQuestionsFromToolData(map[string]any{"toolName": "Read", "path": "go.mod"}); qs != nil {
			t.Fatalf("expected nil for non-question tool data, got %+v", qs)
		}
	})
}

func TestFormatAnswersMessage(t *testing.T) {
	pending := []ChatQuestion{
		{ID: "q-md-1", Question: "Welche Datenbank soll verwendet werden?"},
		{ID: "q-md-2", Question: "Welches Auth-Verfahren bevorzugst du?"},
	}

	t.Run("RawMessage override wins", func(t *testing.T) {
		got := FormatAnswersMessage(pending, AnswerRequest{
			RawMessage: "  Bitte einfach PostgreSQL und JWT nutzen.  ",
			Answers:    []QuestionAnswerInput{{QuestionID: "q-md-1", SelectedLabels: []string{"SQLite"}}},
		})
		if got != "Bitte einfach PostgreSQL und JWT nutzen." {
			t.Fatalf("unexpected RawMessage output: %q", got)
		}
	})

	t.Run("single question answer with selected label and custom text", func(t *testing.T) {
		got := FormatAnswersMessage(pending, AnswerRequest{
			Answers: []QuestionAnswerInput{
				{
					QuestionID:     "q-md-1",
					SelectedLabels: []string{"PostgreSQL"},
					CustomText:     "mit pgxpool",
				},
			},
		})
		want := "Zu „Welche Datenbank soll verwendet werden?“: PostgreSQL — mit pgxpool"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("multiple questions answer formatted as clean numbered list", func(t *testing.T) {
		got := FormatAnswersMessage(pending, AnswerRequest{
			Answers: []QuestionAnswerInput{
				{QuestionID: "q-md-1", SelectedLabels: []string{"PostgreSQL", "Redis"}},
				{Question: "Welches Auth-Verfahren bevorzugst du?", CustomText: "JWT mit Refresh-Cookie"},
			},
		})
		want := "1. Welche Datenbank soll verwendet werden? → PostgreSQL, Redis\n2. Welches Auth-Verfahren bevorzugst du? → JWT mit Refresh-Cookie"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("empty answers return empty string", func(t *testing.T) {
		if got := FormatAnswersMessage(pending, AnswerRequest{}); got != "" {
			t.Fatalf("expected empty string, got %q", got)
		}
	})
}

func TestManager_EndToEnd_ToolPriority_Persistence_AnswerQuestions_And_AnswerBatch(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)
	evBus := bus.New(filepath.Join(dataDir, "logs"))
	subCh, unsub := evBus.Subscribe(ws.ID)
	defer unsub()

	var (
		mu          sync.Mutex
		turnByLayer = make(map[string]int)
		reqsByLayer = make(map[string][]providers.RunRequest)

		batchInFlight atomic.Int32
		batchBarrier  = make(chan struct{})
		barrierOnce   sync.Once
	)

	fakeClaude := &fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			layerID := strings.TrimPrefix(req.AgentName, "chat:")
			mu.Lock()
			turnByLayer[layerID]++
			turn := turnByLayer[layerID]
			reqsByLayer[layerID] = append(reqsByLayer[layerID], req)
			mu.Unlock()

			sessID := "claude-sess-" + layerID
			onLine(providers.ParsedLine{
				EventType: bus.EventTask,
				Message:   "init",
				Data:      map[string]any{"sessionId": sessID, "model": "claude-sonnet-4-6"},
			})

			switch {
			case layerID == "backend" && turn == 1:
				// Structured tool question MUST take priority over any Markdown question in content.
				onLine(providers.ParsedLine{
					EventType: bus.EventToolCall,
					ToolName:  "AskUserQuestion",
					Message:   "Tool call: AskUserQuestion",
					Data: map[string]any{
						"sessionId": sessID,
						"toolName":  "AskUserQuestion",
						"questions": []map[string]any{
							{
								"header":   "DB",
								"question": "Welche Datenbank soll das Backend nutzen?",
								"options": []map[string]any{
									{"label": "(Empfohlen) PostgreSQL", "description": "ACID & JSONB"},
									{"label": "SQLite", "description": "Embedded"},
								},
							},
						},
					},
				})
				// Emit duplicate tool frame (like ACTIVE -> DONE) to verify deduplication.
				onLine(providers.ParsedLine{
					EventType: bus.EventToolCall,
					ToolName:  "AskUserQuestion",
					Message:   "Tool call: AskUserQuestion",
					Data: map[string]any{
						"sessionId": sessID,
						"toolName":  "AskUserQuestion",
						"status":    "completed",
						"questions": []map[string]any{
							{
								"header":   "DB",
								"question": "Welche Datenbank soll das Backend nutzen?",
								"options": []map[string]any{
									{"label": "(Empfohlen) PostgreSQL", "description": "ACID & JSONB"},
									{"label": "SQLite", "description": "Embedded"},
								},
							},
						},
					},
				})
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "Soll ich außerdem noch eine Markdown-Rückfrage ignorieren?",
					Data:      map[string]any{"delta": true, "sessionId": sessID},
				})

			case layerID == "backend" && turn == 2:
				// Follow-up after AnswerQuestions -> ask another Markdown question for batch test!
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "PostgreSQL ist eingerichtet. Soll ich die Migration jetzt direkt ausführen?",
					Data:      map[string]any{"delta": true, "sessionId": sessID},
				})

			case layerID == "frontend" && turn == 1:
				// Pure Markdown question with inline choices for batch test!
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "Soll der Login per JWT oder Session-Cookie laufen? (JWT / Session-Cookie)",
					Data:      map[string]any{"delta": true, "sessionId": sessID},
				})

			case (layerID == "backend" && turn == 3) || (layerID == "frontend" && turn == 2):
				// Parallel barrier proves AnswerBatch executes backend + frontend concurrently!
				if batchInFlight.Add(1) == 2 {
					barrierOnce.Do(func() { close(batchBarrier) })
				}
				select {
				case <-batchBarrier:
				case <-time.After(3 * time.Second):
					return errors.New("AnswerBatch barrier timed out: layers did not run in parallel")
				case <-ctx.Done():
					return ctx.Err()
				}
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "Alles umgesetzt für " + layerID + ".",
					Data:      map[string]any{"delta": true, "sessionId": sessID},
				})
			}

			return nil
		},
	}

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(fakeClaude)
	mgr := NewManager(dataDir, reg, evBus, nil, nil)

	// Step 1: Send initial message to backend & frontend.
	_, started, err := mgr.SendMessage(ws, SendRequest{
		LayerIDs: []string{"backend", "frontend"},
		Message:  "Plane bitte die Implementierung.",
	})
	if err != nil {
		t.Fatalf("SendMessage turn 1: %v", err)
	}
	if len(started) != 2 {
		t.Fatalf("expected 2 started layers, got %v", started)
	}
	waitForAllIdle(t, mgr, ws, 5*time.Second)

	// Verify backend received structured tool question (and did NOT get overwritten by Markdown).
	backendSess, ok := mgr.GetSession(ws, "backend")
	if !ok {
		t.Fatalf("expected backend session")
	}
	if len(backendSess.PendingQuestions) != 1 {
		t.Fatalf("expected 1 pending tool question on backend, got %+v", backendSess.PendingQuestions)
	}
	bq := backendSess.PendingQuestions[0]
	if bq.ID != "q-tool-1" || bq.Source != "tool" || bq.Question != "Welche Datenbank soll das Backend nutzen?" {
		t.Fatalf("unexpected backend tool question: %+v", bq)
	}
	if len(bq.Options) != 2 || bq.Options[0].Label != "PostgreSQL" || !bq.Options[0].Recommended {
		t.Fatalf("unexpected backend tool options: %+v", bq.Options)
	}

	// Verify EventBus published exactly one `kind: "questions"` event for backend (deduplicated!).
	drainEvents := func() []bus.Event {
		var out []bus.Event
		for {
			select {
			case ev := <-subCh:
				out = append(out, ev)
			default:
				return out
			}
		}
	}
	events := drainEvents()
	questionEventCount := 0
	for _, ev := range events {
		if ev.Data != nil && ev.Data["kind"] == "questions" && ev.Data["layerId"] == "backend" {
			questionEventCount++
			if _, hasSess := ev.Data["session"].(Session); !hasSess {
				t.Fatalf("expected full Session snapshot on kind:questions event")
			}
		}
	}
	if questionEventCount != 1 {
		t.Fatalf("expected exactly 1 deduplicated kind:questions event for backend, got %d", questionEventCount)
	}

	// Verify frontend extracted Markdown inline choices.
	frontendSess, ok := mgr.GetSession(ws, "frontend")
	if !ok {
		t.Fatalf("expected frontend session")
	}
	if len(frontendSess.PendingQuestions) != 1 || frontendSess.PendingQuestions[0].Source != "markdown" {
		t.Fatalf("expected 1 pending markdown question on frontend, got %+v", frontendSess.PendingQuestions)
	}
	if len(frontendSess.PendingQuestions[0].Options) != 2 || frontendSess.PendingQuestions[0].Options[0].Label != "JWT" {
		t.Fatalf("unexpected frontend options: %+v", frontendSess.PendingQuestions[0].Options)
	}

	// Verify deep-clone protection on PendingQuestions & Message.Questions.
	backendSess.PendingQuestions[0].Question = "MUTATED"
	backendSess.PendingQuestions[0].Options[0].Label = "MUTATED_OPT"
	freshBackend, _ := mgr.GetSession(ws, "backend")
	if freshBackend.PendingQuestions[0].Question != "Welche Datenbank soll das Backend nutzen?" ||
		freshBackend.PendingQuestions[0].Options[0].Label != "PostgreSQL" {
		t.Fatalf("deep-clone protection failed on PendingQuestions: %+v", freshBackend.PendingQuestions[0])
	}

	// Verify disk persistence & reload in a brand-new Manager instance.
	reloadedMgr := NewManager(dataDir, reg, nil, nil, nil)
	reloadedBackend, ok := reloadedMgr.GetSession(ws, "backend")
	if !ok || len(reloadedBackend.PendingQuestions) != 1 || reloadedBackend.PendingQuestions[0].ID != "q-tool-1" {
		t.Fatalf("expected persisted PendingQuestions after reload from disk, got %+v", reloadedBackend.PendingQuestions)
	}

	// Verify JSON contract serialization (exact field names, non-null options slice).
	rawJSON, err := json.Marshal(reloadedBackend)
	if err != nil {
		t.Fatalf("json.Marshal reloadedBackend: %v", err)
	}
	var jsonMap map[string]any
	if err := json.Unmarshal(rawJSON, &jsonMap); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if _, hasPQ := jsonMap["pendingQuestions"]; !hasPQ {
		t.Fatalf("expected pendingQuestions in Session JSON: %s", string(rawJSON))
	}

	// Step 2: AnswerQuestions on backend -> clears PendingQuestions, marks historical Q Answered: true,
	// and resumes native CLI session ("claude-sess-backend") with formatted answer!
	ansSess, err := mgr.AnswerQuestions(ws, "backend", AnswerRequest{
		Answers: []QuestionAnswerInput{
			{QuestionID: "q-tool-1", SelectedLabels: []string{"PostgreSQL"}},
		},
	})
	if err != nil {
		t.Fatalf("AnswerQuestions: %v", err)
	}
	if len(ansSess.PendingQuestions) != 0 {
		t.Fatalf("expected PendingQuestions cleared immediately after AnswerQuestions, got %+v", ansSess.PendingQuestions)
	}
	// Historical assistant message (index 1) must have Answered=true and AnswerText="PostgreSQL".
	if len(ansSess.Messages) < 2 || len(ansSess.Messages[1].Questions) != 1 {
		t.Fatalf("unexpected backend messages after AnswerQuestions: %+v", ansSess.Messages)
	}
	histQ := ansSess.Messages[1].Questions[0]
	if !histQ.Answered || histQ.AnswerText != "PostgreSQL" {
		t.Fatalf("expected historical question marked Answered=true AnswerText=PostgreSQL, got %+v", histQ)
	}

	waitForAllIdle(t, mgr, ws, 5*time.Second)

	// Verify backend turn 2 resumed native session ID and received clean formatted answer!
	mu.Lock()
	bTurn2Req := reqsByLayer["backend"][1]
	mu.Unlock()
	if bTurn2Req.SessionID != "claude-sess-backend" {
		t.Fatalf("expected resumed native SessionID 'claude-sess-backend', got %q", bTurn2Req.SessionID)
	}
	wantPrompt := "Zu „Welche Datenbank soll das Backend nutzen?“: PostgreSQL"
	if bTurn2Req.Prompt != wantPrompt {
		t.Fatalf("expected clean formatted answer prompt %q, got %q", wantPrompt, bTurn2Req.Prompt)
	}

	// Backend turn 2 asked a German binary decision question -> verify PendingQuestions populated!
	backendAfterT2, _ := mgr.GetSession(ws, "backend")
	if len(backendAfterT2.PendingQuestions) != 1 || len(backendAfterT2.PendingQuestions[0].Options) != 2 ||
		backendAfterT2.PendingQuestions[0].Options[0].Label != "Ja, bitte umsetzen" {
		t.Fatalf("expected German binary PendingQuestion on backend after turn 2, got %+v", backendAfterT2.PendingQuestions)
	}

	// Step 3: AnswerBatch across backend AND frontend in parallel!
	_, batchStarted, err := mgr.AnswerBatch(ws, BatchAnswerRequest{
		Items: []BatchAnswerItem{
			{
				LayerID: "backend",
				Answers: []QuestionAnswerInput{
					{QuestionID: backendAfterT2.PendingQuestions[0].ID, SelectedLabels: []string{"Ja, bitte umsetzen"}},
				},
			},
			{
				LayerID: "frontend",
				Answers: []QuestionAnswerInput{
					{QuestionID: frontendSess.PendingQuestions[0].ID, SelectedLabels: []string{"JWT"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("AnswerBatch: %v", err)
	}
	if len(batchStarted) != 2 {
		t.Fatalf("expected 2 layers started in AnswerBatch, got %v", batchStarted)
	}
	waitForAllIdle(t, mgr, ws, 5*time.Second)

	// Verify each layer received its OWN formatted answer and resumed its OWN native CLI session!
	mu.Lock()
	bTurn3Req := reqsByLayer["backend"][2]
	fTurn2Req := reqsByLayer["frontend"][1]
	mu.Unlock()

	if bTurn3Req.SessionID != "claude-sess-backend" || !strings.Contains(bTurn3Req.Prompt, "Ja, bitte umsetzen") {
		t.Fatalf("unexpected backend batch request: SessionID=%q Prompt=%q", bTurn3Req.SessionID, bTurn3Req.Prompt)
	}
	if fTurn2Req.SessionID != "claude-sess-frontend" || !strings.Contains(fTurn2Req.Prompt, "JWT") {
		t.Fatalf("unexpected frontend batch request: SessionID=%q Prompt=%q", fTurn2Req.SessionID, fTurn2Req.Prompt)
	}

	// Both sessions finished with plain non-question replies -> PendingQuestions must be empty!
	finalBackend, _ := mgr.GetSession(ws, "backend")
	finalFrontend, _ := mgr.GetSession(ws, "frontend")
	if len(finalBackend.PendingQuestions) != 0 || len(finalFrontend.PendingQuestions) != 0 {
		t.Fatalf("expected 0 pending questions after final completion, got backend=%+v frontend=%+v",
			finalBackend.PendingQuestions, finalFrontend.PendingQuestions)
	}
	if !finalFrontend.Messages[1].Questions[0].Answered || finalFrontend.Messages[1].Questions[0].AnswerText != "JWT" {
		t.Fatalf("expected frontend historical question marked Answered=true AnswerText=JWT, got %+v", finalFrontend.Messages[1].Questions[0])
	}
}

func TestManager_SendMessageMarksPendingQuestionsAnsweredAndResetClearsPending(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)

	var turn atomic.Int32
	fakeClaude := &fakeProvider{
		id:     "claude-code",
		name:   "Claude Code",
		binary: "claude",
		runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
			n := turn.Add(1)
			if n == 1 {
				onLine(providers.ParsedLine{
					EventType: bus.EventStdout,
					Message:   "Soll ich die Tests direkt ausführen?",
					Data:      map[string]any{"delta": true},
				})
				return nil
			}
			onLine(providers.ParsedLine{
				EventType: bus.EventStdout,
				Message:   "Erledigt. Soll ich auch pushen?",
				Data:      map[string]any{"delta": true},
			})
			return nil
		},
	}

	reg := providers.NewRegistry(config.CustomProviderConfig{})
	reg.Register(fakeClaude)
	mgr := NewManager(dataDir, reg, nil, nil, nil)

	if _, _, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"backend"}, Message: "Starte Analyse"}); err != nil {
		t.Fatalf("SendMessage 1: %v", err)
	}
	waitForAllIdle(t, mgr, ws, 5*time.Second)

	s1, _ := mgr.GetSession(ws, "backend")
	if len(s1.PendingQuestions) != 1 {
		t.Fatalf("expected 1 pending question after turn 1, got %+v", s1.PendingQuestions)
	}

	// Send a normal free-text SendMessage instead of AnswerQuestions -> must mark pending answered and clear!
	if _, _, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"backend"}, Message: "Ja, mach bitte direkt weiter."}); err != nil {
		t.Fatalf("SendMessage 2: %v", err)
	}
	waitForAllIdle(t, mgr, ws, 5*time.Second)

	s2, _ := mgr.GetSession(ws, "backend")
	if !s2.Messages[1].Questions[0].Answered || s2.Messages[1].Questions[0].AnswerText != "Ja, mach bitte direkt weiter." {
		t.Fatalf("expected plain SendMessage to mark prior PendingQuestion answered with message text, got %+v", s2.Messages[1].Questions[0])
	}
	if len(s2.PendingQuestions) != 1 {
		t.Fatalf("expected new pending question from turn 2, got %+v", s2.PendingQuestions)
	}

	// ResetChat must clear PendingQuestions too.
	resetSnap, err := mgr.ResetChat(ws, "backend")
	if err != nil {
		t.Fatalf("ResetChat: %v", err)
	}
	if len(resetSnap.PendingQuestions) != 0 {
		t.Fatalf("expected ResetChat to clear PendingQuestions, got %+v", resetSnap.PendingQuestions)
	}
}

func TestManager_AnswerQuestionsAndBatchValidationErrors(t *testing.T) {
	dataDir := t.TempDir()
	_, ws := makeMultiRepoWorkspace(t)
	reg := providers.NewRegistry(config.CustomProviderConfig{})
	mgr := NewManager(dataDir, reg, nil, nil, nil)

	if _, err := mgr.AnswerQuestions(ws, "does-not-exist", AnswerRequest{RawMessage: "Ja"}); err == nil {
		t.Fatalf("expected error for unknown layerId")
	}
	if _, err := mgr.AnswerQuestions(ws, "backend", AnswerRequest{}); err == nil {
		t.Fatalf("expected error for empty AnswerRequest")
	}
	if _, _, err := mgr.AnswerBatch(ws, BatchAnswerRequest{}); err == nil {
		t.Fatalf("expected error for empty BatchAnswerRequest")
	}
	if _, _, err := mgr.AnswerBatch(ws, BatchAnswerRequest{
		Items: []BatchAnswerItem{{LayerID: "unknown", RawMessage: "Ja"}},
	}); err == nil {
		t.Fatalf("expected error for unknown layer in AnswerBatch")
	}
	if _, _, err := mgr.AnswerBatch(ws, BatchAnswerRequest{
		Items: []BatchAnswerItem{{LayerID: "backend"}},
	}); err == nil {
		t.Fatalf("expected error when all batch items have empty answers")
	}
}

func TestExtractQuestions_EdgeCasesCapsDedupAndJSONContract(t *testing.T) {
	t.Run("bold header with pre-question inline choices", func(t *testing.T) {
		md := `**Auth:** Welches Verfahren bevorzugst du (JWT / Session-Cookie)?`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %+v", qs)
		}
		if qs[0].Header != "Auth" || qs[0].Question != "Welches Verfahren bevorzugst du?" {
			t.Fatalf("unexpected header/question: %+v", qs[0])
		}
		if len(qs[0].Options) != 2 || qs[0].Options[0].Label != "JWT" || qs[0].Options[1].Label != "Session-Cookie" {
			t.Fatalf("unexpected inline options: %+v", qs[0].Options)
		}
	})

	t.Run("blockquote question and loose markdown list", func(t *testing.T) {
		md := `> Welche Strategie soll ich anwenden?
>
> - **Blue/Green** (Empfohlen) — Zero Downtime
>
> - **Rolling** — Geringerer RAM-Bedarf`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 || len(qs[0].Options) != 2 {
			t.Fatalf("expected 1 blockquoted question with 2 options, got %+v", qs)
		}
		if qs[0].Options[0].Label != "Blue/Green" || !qs[0].Options[0].Recommended {
			t.Fatalf("unexpected option[0]: %+v", qs[0].Options[0])
		}
	})

	t.Run("sibling numbered non-question statement is not swallowed as option", func(t *testing.T) {
		md := `1. Welcher Port soll für das Monitoring genutzt werden?
2. Hinweis: Der aktuelle Healthcheck läuft bereits auf Port 8080.`
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %d: %+v", len(qs), qs)
		}
		if len(qs[0].Options) != 0 {
			t.Fatalf("sibling numbered statement must NOT be treated as an option, got %+v", qs[0].Options)
		}
		// Verify empty Options serializes as `[]`, never `null`.
		raw, err := json.Marshal(qs[0])
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		if !strings.Contains(string(raw), `"options":[]`) {
			t.Fatalf("expected non-null empty options array in JSON, got %s", string(raw))
		}
	})

	t.Run("deduplication and max 8 questions / 8 options caps", func(t *testing.T) {
		var sb strings.Builder
		for i := 1; i <= 11; i++ {
			sb.WriteString("Welche Konfiguration möchtest du für Modul Nummer ")
			sb.WriteString(strings.Repeat("X", i))
			sb.WriteString("?\n")
			for o := 1; o <= 10; o++ {
				sb.WriteString("- Option ")
				sb.WriteString(strings.Repeat("A", o))
				sb.WriteString("\n")
			}
			sb.WriteString("\n")
		}
		// Duplicate first question — must be deduplicated.
		sb.WriteString("Welche Konfiguration möchtest du für Modul Nummer X?\n")

		qs := ExtractQuestionsFromMarkdown(sb.String())
		if len(qs) != 8 {
			t.Fatalf("expected max 8 questions, got %d", len(qs))
		}
		for i, q := range qs {
			if len(q.Options) != 8 {
				t.Fatalf("q[%d]: expected max 8 options, got %d", i, len(q.Options))
			}
		}

		// Tool data cap at 8 questions and 8 options.
		toolItems := make([]map[string]any, 0, 10)
		for i := 1; i <= 10; i++ {
			opts := make([]string, 0, 10)
			for o := 1; o <= 10; o++ {
				opts = append(opts, "Choice "+strings.Repeat("Z", o))
			}
			toolItems = append(toolItems, map[string]any{
				"question": "Tool question " + strings.Repeat("Q", i) + "?",
				"options":  opts,
			})
		}
		tqs := ExtractQuestionsFromToolData(map[string]any{"questions": toolItems})
		if len(tqs) != 8 {
			t.Fatalf("expected max 8 tool questions, got %d", len(tqs))
		}
		if len(tqs[0].Options) != 8 {
			t.Fatalf("expected max 8 tool options, got %d", len(tqs[0].Options))
		}
	})
}
