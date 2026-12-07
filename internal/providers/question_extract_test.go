package providers

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestIsQuestionToolName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"AskUserQuestion", true},
		{"askuserquestion", true},
		{"ASKUSERQUESTION", true},
		{"ask_question", true},
		{"Ask_Question", true},
		{"  ask_question  ", true},
		{"ask_user", true},
		{"ASK_USER", true},
		{"request_user_input", true},
		{"Request_User_Input", true},
		{"default_api:ask_question", true},
		{"functions.request_user_input", true},
		{"tools/ask_user", true},
		{"read_file", false},
		{"run_command", false},
		{"Bash", false},
		{"Edit", false},
		{"ask_permission", false},
		{"", false},
		{"   ", false},
	}
	for _, tc := range cases {
		if got := isQuestionToolName(tc.name); got != tc.want {
			t.Errorf("isQuestionToolName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestClaudeCodeQuestionToolExtraction(t *testing.T) {
	adapter := NewClaudeCodeAdapter()

	t.Run("AskUserQuestion stream-json tool_use with object options, header, and multiSelect", func(t *testing.T) {
		line := `{"type":"assistant","session_id":"sess-qa-1","message":{"id":"msg_q1","model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"toolu_1","name":"AskUserQuestion","input":{"questions":[{"header":"Architecture","question":"Which storage backends should we support?","multiSelect":true,"options":[{"label":"PostgreSQL","description":"Primary relational database"},{"label":"Redis","description":"In-memory cache & pubsub"}]},{"header":"Auth","question":"Enable SSO login?","multiSelect":false,"options":[{"label":"Yes","description":"OIDC + SAML"},{"label":"No","description":"Local accounts only"}]}]}}]}}`
		parsed := adapter.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall {
			t.Fatalf("expected bus.EventToolCall, got %s", parsed.EventType)
		}
		if parsed.ToolName != "AskUserQuestion" {
			t.Fatalf("expected ToolName AskUserQuestion, got %q", parsed.ToolName)
		}
		if ExtractSessionID(parsed) != "sess-qa-1" {
			t.Fatalf("expected sessionId sess-qa-1, got %q", ExtractSessionID(parsed))
		}

		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok {
			t.Fatalf("expected Data[questions] to be []map[string]any, got %T (%#v)", parsed.Data["questions"], parsed.Data["questions"])
		}
		want := []map[string]any{
			{
				"header":      "Architecture",
				"question":    "Which storage backends should we support?",
				"multiSelect": true,
				"options": []map[string]any{
					{"label": "PostgreSQL", "description": "Primary relational database"},
					{"label": "Redis", "description": "In-memory cache & pubsub"},
				},
			},
			{
				"header":      "Auth",
				"question":    "Enable SSO login?",
				"multiSelect": false,
				"options": []map[string]any{
					{"label": "Yes", "description": "OIDC + SAML"},
					{"label": "No", "description": "Local accounts only"},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("questions mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}

		viaHelper := ExtractQuestionsFromParsedLine(parsed)
		if !reflect.DeepEqual(viaHelper, want) {
			t.Fatalf("ExtractQuestionsFromParsedLine mismatch:\ngot:  %#v\nwant: %#v", viaHelper, want)
		}
	})

	t.Run("AskUserQuestion single question + options input without questions array wrapper", func(t *testing.T) {
		line := `{"type":"assistant","message":{"id":"msg_q2","model":"claude-sonnet-4-6","content":[{"type":"tool_use","name":"AskUserQuestion","input":{"header":"Deploy","question":"Target deployment environment?","isMultiSelect":true,"options":["Staging","Production"]}}]}}`
		parsed := adapter.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall {
			t.Fatalf("expected EventToolCall, got %s", parsed.EventType)
		}
		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok {
			t.Fatalf("expected []map[string]any, got %T", parsed.Data["questions"])
		}
		want := []map[string]any{
			{
				"header":      "Deploy",
				"question":    "Target deployment environment?",
				"multiSelect": true,
				"options": []map[string]any{
					{"label": "Staging", "description": ""},
					{"label": "Production", "description": ""},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("single question mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}
	})

	t.Run("assistant message combining text block and AskUserQuestion preserves chat text and attaches questions", func(t *testing.T) {
		line := `{"type":"assistant","message":{"id":"msg_q3","model":"claude-sonnet-4-6","content":[{"type":"text","text":"Before proceeding, please clarify:"},{"type":"tool_use","name":"AskUserQuestion","input":{"questions":[{"question":"Proceed with migration?","options":["Yes","No"]}]}}]}}`
		parsed := adapter.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventChat {
			t.Fatalf("expected EventChat when text is present, got %s", parsed.EventType)
		}
		if parsed.Message != "Before proceeding, please clarify:" {
			t.Fatalf("unexpected chat message: %q", parsed.Message)
		}
		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok || len(qs) != 1 || qs[0]["question"] != "Proceed with migration?" {
			t.Fatalf("expected structured questions alongside chat text, got %#v", parsed.Data["questions"])
		}
	})

	t.Run("non-question tool_use does NOT populate Data[questions]", func(t *testing.T) {
		for _, line := range []string{
			`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"main.go"}}]}}`,
			`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		} {
			parsed := adapter.ParseStreamLine(line, false)
			if parsed.EventType != bus.EventToolCall {
				t.Fatalf("expected EventToolCall, got %s", parsed.EventType)
			}
			if _, exists := parsed.Data["questions"]; exists {
				t.Fatalf("non-question tool %q must not populate Data[questions]: %#v", parsed.ToolName, parsed.Data["questions"])
			}
			if qs := ExtractQuestionsFromParsedLine(parsed); len(qs) != 0 {
				t.Fatalf("ExtractQuestionsFromParsedLine should be empty for %q, got %#v", parsed.ToolName, qs)
			}
		}
	})
}

func TestAntigravityQuestionToolExtraction(t *testing.T) {
	adapter := NewAntigravityAdapter()

	t.Run("ask_question step_update with string options and is_multi_select", func(t *testing.T) {
		line := `{"event":"step_update","step_update":{"conversation_id":"conv-qa-42","step_index":3,"state":"ACTIVE","step_type":"tool","tool_name":"ask_question","tool_info":{"name":"ask_question","parameters":{"questions":[{"question":"Which target platforms should be built?","is_multi_select":true,"options":["Linux amd64","macOS arm64","Windows amd64"]},{"header":"Release","question":"Publish draft release notes?","is_multi_select":false,"options":["Yes","No"]}]}}}}`
		parsed := adapter.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall {
			t.Fatalf("expected EventToolCall, got %s", parsed.EventType)
		}
		if parsed.ToolName != "ask_question" {
			t.Fatalf("expected ToolName ask_question, got %q", parsed.ToolName)
		}
		if ExtractSessionID(parsed) != "conv-qa-42" {
			t.Fatalf("expected sessionId conv-qa-42, got %q", ExtractSessionID(parsed))
		}

		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok {
			t.Fatalf("expected Data[questions] to be []map[string]any, got %T (%#v)", parsed.Data["questions"], parsed.Data["questions"])
		}
		want := []map[string]any{
			{
				"header":      "",
				"question":    "Which target platforms should be built?",
				"multiSelect": true,
				"options": []map[string]any{
					{"label": "Linux amd64", "description": ""},
					{"label": "macOS arm64", "description": ""},
					{"label": "Windows amd64", "description": ""},
				},
			},
			{
				"header":      "Release",
				"question":    "Publish draft release notes?",
				"multiSelect": false,
				"options": []map[string]any{
					{"label": "Yes", "description": ""},
					{"label": "No", "description": ""},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("antigravity questions mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}
	})

	t.Run("namespaced default_api:ask_question resolved from tool_info.name", func(t *testing.T) {
		line := `{"event":"step_update","step_update":{"conversation_id":"conv-qa-43","step_index":1,"state":"ACTIVE","step_type":"tool","tool_info":{"name":"default_api:ask_question","parameters":{"questions":[{"question":"Run full test suite?","options":[{"label":"Yes (Recommended)","description":"Runs go test -race"},{"label":"Skip","description":"Build check only"}]}]}}}}`
		parsed := adapter.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "default_api:ask_question" {
			t.Fatalf("unexpected parsed line: %+v", parsed)
		}
		qs := ExtractQuestionsFromParsedLine(parsed)
		if len(qs) != 1 || qs[0]["question"] != "Run full test suite?" {
			t.Fatalf("unexpected extracted questions: %#v", qs)
		}
		opts, _ := qs[0]["options"].([]map[string]any)
		if len(opts) != 2 || opts[0]["label"] != "Yes (Recommended)" || opts[0]["description"] != "Runs go test -race" {
			t.Fatalf("unexpected normalized options: %#v", opts)
		}
	})

	t.Run("non-question antigravity tools do NOT populate Data[questions]", func(t *testing.T) {
		lines := []string{
			`{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":3,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"path":"go.mod"}}}}`,
			`{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":4,"state":"ACTIVE","step_type":"tool","tool_name":"ask_permission","tool_info":{"name":"ask_permission","parameters":{"question":"Allow command?"}}}}`,
		}
		for _, line := range lines {
			parsed := adapter.ParseStreamLine(line, false)
			if parsed.EventType != bus.EventToolCall {
				t.Fatalf("expected EventToolCall, got %s", parsed.EventType)
			}
			if _, exists := parsed.Data["questions"]; exists {
				t.Fatalf("non-question tool %q must not populate Data[questions]: %#v", parsed.ToolName, parsed.Data["questions"])
			}
		}
	})
}

func TestGeminiAndCodexQuestionToolExtraction(t *testing.T) {
	gemini := NewGeminiCLIAdapter()
	codex := NewCodexAdapter()
	custom := NewCustomAdapter(config.CustomProviderConfig{Label: "Custom", Command: "echo"})

	t.Run("Gemini CLI tool_use with ask_user and parameters.questions", func(t *testing.T) {
		line := `{"type":"tool_use","tool_name":"ask_user","tool_id":"call_g1","parameters":{"questions":[{"header":"UI Theme","question":"Which theme preset should be default?","multiSelect":false,"options":[{"label":"Dark","description":"High-contrast dark mode"},{"label":"System","description":"Follow OS preference"}]}]}}`
		parsed := gemini.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "ask_user" {
			t.Fatalf("expected EventToolCall ask_user, got %+v", parsed)
		}
		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok {
			t.Fatalf("expected []map[string]any Data[questions], got %T (%#v)", parsed.Data["questions"], parsed.Data["questions"])
		}
		want := []map[string]any{
			{
				"header":      "UI Theme",
				"question":    "Which theme preset should be default?",
				"multiSelect": false,
				"options": []map[string]any{
					{"label": "Dark", "description": "High-contrast dark mode"},
					{"label": "System", "description": "Follow OS preference"},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("gemini ask_user mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}
	})

	t.Run("Gemini raw functionCall with ask_user and args", func(t *testing.T) {
		line := `{"functionCall":{"name":"ask_user","args":{"question":"Select branch","options":["main","develop"]}}}`
		parsed := gemini.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "ask_user" {
			t.Fatalf("expected EventToolCall ask_user, got %+v", parsed)
		}
		qs := ExtractQuestionsFromParsedLine(parsed)
		if len(qs) != 1 || qs[0]["question"] != "Select branch" {
			t.Fatalf("unexpected questions from functionCall: %#v", qs)
		}
		opts := qs[0]["options"].([]map[string]any)
		if len(opts) != 2 || opts[0]["label"] != "main" || opts[1]["label"] != "develop" {
			t.Fatalf("unexpected options: %#v", opts)
		}
	})

	t.Run("Codex tool_use with request_user_input and input object", func(t *testing.T) {
		line := `{"type":"tool_use","name":"request_user_input","input":{"questions":[{"header":"Auth","question":"Which authentication strategy?","multiSelect":false,"options":[{"label":"JWT","description":"Stateless tokens"},{"label":"Cookies","description":"HTTP-only session cookies"}]}]}}`
		parsed := codex.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "request_user_input" {
			t.Fatalf("expected EventToolCall request_user_input, got %+v", parsed)
		}
		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok || len(qs) != 1 {
			t.Fatalf("expected 1 structured question, got %T %#v", parsed.Data["questions"], parsed.Data["questions"])
		}
		if qs[0]["header"] != "Auth" || qs[0]["question"] != "Which authentication strategy?" || qs[0]["multiSelect"] != false {
			t.Fatalf("unexpected question entry: %#v", qs[0])
		}
	})

	t.Run("Codex tool_call with JSON-encoded string arguments", func(t *testing.T) {
		line := `{"type":"tool_call","tool_name":"request_user_input","arguments":"{\"questions\":[{\"header\":\"Cache\",\"question\":\"Select cache layers\",\"is_multi_select\":true,\"options\":[\"Memory\",\"Redis\"]}]}"}`
		parsed := codex.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "request_user_input" {
			t.Fatalf("expected EventToolCall request_user_input, got %+v", parsed)
		}
		qs, ok := parsed.Data["questions"].([]map[string]any)
		if !ok {
			t.Fatalf("expected []map[string]any, got %T", parsed.Data["questions"])
		}
		want := []map[string]any{
			{
				"header":      "Cache",
				"question":    "Select cache layers",
				"multiSelect": true,
				"options": []map[string]any{
					{"label": "Memory", "description": ""},
					{"label": "Redis", "description": ""},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("codex string arguments mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}
	})

	t.Run("Codex item.completed function_call with request_user_input", func(t *testing.T) {
		line := `{"type":"item.completed","item":{"id":"item_9","type":"function_call","name":"request_user_input","arguments":"{\"questions\":[{\"header\":\"API\",\"question\":\"Keep v1 endpoints?\",\"options\":[{\"label\":\"Yes\",\"description\":\"Maintain backwards compatibility\"},{\"label\":\"No\",\"description\":\"Remove deprecated v1\"}]}]}"}}`
		parsed := codex.ParseStreamLine(line, false)

		if parsed.EventType != bus.EventToolCall || parsed.ToolName != "request_user_input" {
			t.Fatalf("expected EventToolCall request_user_input, got %+v", parsed)
		}
		qs := ExtractQuestionsFromParsedLine(parsed)
		if len(qs) != 1 || qs[0]["header"] != "API" || qs[0]["question"] != "Keep v1 endpoints?" {
			t.Fatalf("unexpected codex item.completed questions: %#v", qs)
		}
	})

	t.Run("tool_result for ask_user does NOT populate Data[questions]", func(t *testing.T) {
		line := `{"type":"tool_result","tool_name":"ask_user","parameters":{"question":"Old question","options":["A","B"]},"output":"User picked A"}`
		parsed := gemini.ParseStreamLine(line, false)
		if _, exists := parsed.Data["questions"]; exists {
			t.Fatalf("tool_result must not populate Data[questions]: %#v", parsed.Data["questions"])
		}
	})

	t.Run("non-question tools across Gemini, Codex, and Custom adapters do NOT populate Data[questions]", func(t *testing.T) {
		pGemini := gemini.ParseStreamLine(`{"type":"tool_use","tool_name":"read_file","tool_id":"t1","parameters":{"path":"internal/providers/adapters.go"}}`, false)
		if pGemini.EventType != bus.EventToolCall || pGemini.ToolName != "read_file" {
			t.Fatalf("unexpected gemini read_file parse: %+v", pGemini)
		}
		if _, exists := pGemini.Data["questions"]; exists {
			t.Fatalf("read_file must not populate Data[questions]")
		}

		pCodex := codex.ParseStreamLine(`{"type":"item.completed","item":{"id":"item_2","type":"command_execution","command":"go test ./..."}}`, false)
		if pCodex.EventType != bus.EventToolCall || pCodex.ToolName != "command_execution" {
			t.Fatalf("unexpected codex command_execution parse: %+v", pCodex)
		}
		if _, exists := pCodex.Data["questions"]; exists {
			t.Fatalf("command_execution must not populate Data[questions]")
		}

		pCustom := custom.ParseStreamLine(`{"type":"tool_call","tool_name":"run_command","parameters":{"command":"ls -la"}}`, false)
		if pCustom.EventType != bus.EventToolCall || pCustom.ToolName != "run_command" {
			t.Fatalf("unexpected custom run_command parse: %+v", pCustom)
		}
		if _, exists := pCustom.Data["questions"]; exists {
			t.Fatalf("run_command must not populate Data[questions]")
		}
	})
}

func TestExtractStructuredQuestionsEdgeCasesAndHelper(t *testing.T) {
	t.Run("skips blank questions, handles open-ended questions without options, and normalizes mixed options", func(t *testing.T) {
		input := map[string]any{
			"questions": []any{
				map[string]any{"header": "Ignored", "question": "   "},
				map[string]any{"question": "What should the service name be?"},
				map[string]any{
					"header":        "Features",
					"question":      "Pick features",
					"isMultiSelect": true,
					"options": []any{
						"Metrics",
						"   ",
						map[string]any{"label": "Tracing", "description": "OpenTelemetry spans"},
						map[string]any{"label": "   ", "description": "skipped empty label"},
					},
				},
			},
		}
		qs := extractStructuredQuestionsFromInput(input)
		want := []map[string]any{
			{
				"header":      "",
				"question":    "What should the service name be?",
				"multiSelect": false,
				"options":     []map[string]any{},
			},
			{
				"header":      "Features",
				"question":    "Pick features",
				"multiSelect": true,
				"options": []map[string]any{
					{"label": "Metrics", "description": ""},
					{"label": "Tracing", "description": "OpenTelemetry spans"},
				},
			},
		}
		if !reflect.DeepEqual(qs, want) {
			t.Fatalf("edge-case normalization mismatch:\ngot:  %#v\nwant: %#v", qs, want)
		}
	})

	t.Run("returns nil on nil, malformed JSON string, or empty inputs", func(t *testing.T) {
		for _, bad := range []any{
			nil,
			"",
			"{not json",
			"plain text",
			map[string]any{},
			map[string]any{"questions": []any{}},
			map[string]any{"questions": []any{map[string]any{"question": ""}}},
		} {
			if got := extractStructuredQuestionsFromInput(bad); got != nil {
				t.Errorf("extractStructuredQuestionsFromInput(%#v) = %#v, want nil", bad, got)
			}
		}
	})

	t.Run("ExtractQuestionsFromParsedLine works after JSON round-trip of ParsedLine.Data", func(t *testing.T) {
		adapter := NewClaudeCodeAdapter()
		raw := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"AskUserQuestion","input":{"questions":[{"header":"Scope","question":"Include docs?","multiSelect":false,"options":[{"label":"Yes","description":"Update README"}]}]}}]}}`
		parsed := adapter.ParseStreamLine(raw, false)

		encoded, err := json.Marshal(parsed.Data)
		if err != nil {
			t.Fatalf("json.Marshal(parsed.Data): %v", err)
		}
		var roundTripped map[string]any
		if err := json.Unmarshal(encoded, &roundTripped); err != nil {
			t.Fatalf("json.Unmarshal: %v", err)
		}

		// After JSON unmarshal, roundTripped["questions"] is []any; helper still returns []map[string]any.
		qs := ExtractQuestionsFromParsedLine(ParsedLine{Data: roundTripped})
		if len(qs) != 1 || qs[0]["header"] != "Scope" || qs[0]["question"] != "Include docs?" {
			t.Fatalf("unexpected round-tripped questions: %#v", qs)
		}
		opts, ok := qs[0]["options"].([]map[string]any)
		if !ok || len(opts) != 1 || opts[0]["label"] != "Yes" || opts[0]["description"] != "Update README" {
			t.Fatalf("unexpected round-tripped options: %#v", qs[0]["options"])
		}

		// Nil/empty ParsedLine returns nil.
		if got := ExtractQuestionsFromParsedLine(ParsedLine{}); got != nil {
			t.Fatalf("expected nil for empty ParsedLine, got %#v", got)
		}
	})
}

func TestClaudeCodeToolResultUserLineIsSummarized(t *testing.T) {
	content := strings.Repeat("x", 20*1024)
	line := `{"type":"user","session_id":"sess-1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"` + content + `"}]}}`
	parsed := (&ClaudeCodeAdapter{}).ParseStreamLine(line, false)
	if parsed.EventType != bus.EventStdout || len(parsed.Message) >= 64 || strings.Contains(parsed.Message, "xxx") {
		t.Fatalf("expected short stdout summary, got type=%s message=%q", parsed.EventType, parsed.Message)
	}
	if parsed.Raw != line || parsed.Usage != nil {
		t.Fatalf("expected Raw kept and no usage, got usage=%+v", parsed.Usage)
	}
	if qs := ExtractQuestionsFromParsedLine(parsed); len(qs) != 0 {
		t.Fatalf("tool_result must not yield questions, got %#v", qs)
	}
}
