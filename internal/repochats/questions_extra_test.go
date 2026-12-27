package repochats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func TestExtractQuestionsFromToolData_ExtraPaths(t *testing.T) {
	t.Run("nested JSON string arguments and fallback keys", func(t *testing.T) {
		payload := map[string]any{
			"arguments": `{"questions":[{"title":"Storage","prompt":"Which engine?","isMultiSelect":true,"choices":[{"name":"Postgres","desc":"ACID (Empfohlen)","is_recommended":true},{"value":"SQLite","detail":"Local"},{"text":"MySQL"},{"title":"DuckDB"},123,{"label":""},{"label":"postgres"}]}]}`,
		}
		qs := ExtractQuestionsFromToolData(payload)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %+v", qs)
		}
		q := qs[0]
		if q.Header != "Storage" || q.Question != "Which engine?" || !q.MultiSelect {
			t.Fatalf("unexpected question metadata: %+v", q)
		}
		if len(q.Options) != 4 {
			t.Fatalf("expected 4 deduped valid options, got %+v", q.Options)
		}
		if q.Options[0].Label != "Postgres" || q.Options[0].Description != "ACID" || !q.Options[0].Recommended {
			t.Fatalf("unexpected option[0]: %+v", q.Options[0])
		}
	})

	t.Run("nested keys and depth limit", func(t *testing.T) {
		for _, key := range []string{"args", "toolInput", "tool_input", "params", "payload", "data"} {
			data := map[string]any{
				key: map[string]any{
					"questions": []map[string]any{
						{"text": "Question via " + key + "?", "topic": "T", "multi_select": true},
					},
				},
			}
			qs := ExtractQuestionsFromToolData(data)
			if len(qs) != 1 || qs[0].Header != "T" || !qs[0].MultiSelect {
				t.Fatalf("key %s: unexpected result %+v", key, qs)
			}
			if qs[0].Options == nil || len(qs[0].Options) != 0 {
				t.Fatalf("key %s: expected non-nil empty options, got %+v", key, qs[0].Options)
			}
		}

		// Exceeds depth > 2 -> returns nil.
		deep := map[string]any{
			"input": map[string]any{
				"payload": map[string]any{
					"data": map[string]any{
						"questions": []string{"Too deep?"},
					},
				},
			},
		}
		if qs := ExtractQuestionsFromToolData(deep); qs != nil {
			t.Fatalf("expected nil for depth > 2, got %+v", qs)
		}

		// Invalid JSON string or JSON without questions.
		if qs := ExtractQuestionsFromToolData(map[string]any{"arguments": "{broken"}); qs != nil {
			t.Fatalf("expected nil for broken JSON string, got %+v", qs)
		}
		if qs := ExtractQuestionsFromToolData(map[string]any{"arguments": `{"other":1}`, "questions": []any{}}); qs != nil {
			t.Fatalf("expected nil for empty/missing questions, got %+v", qs)
		}
	})

	t.Run("ChatQuestion slice and QuestionOption slice normalization", func(t *testing.T) {
		manyOpts := make([]QuestionOption, 0, 10)
		manyOpts = append(manyOpts,
			QuestionOption{Label: "", Description: "skip empty"},
			QuestionOption{Label: "(Recommended) Alpha", Description: "first"},
			QuestionOption{Label: "alpha", Description: "duplicate"},
			QuestionOption{Label: "Beta", Description: "second (Empfohlen)"},
		)
		for i := 0; i < 8; i++ {
			manyOpts = append(manyOpts, QuestionOption{Label: fmt.Sprintf("Extra %d", i)})
		}

		qs := ExtractQuestionsFromToolData(map[string]any{
			"questions": []ChatQuestion{
				{Question: "   "},
				{Header: " H ", Question: "  Valid Q?  ", Options: manyOpts},
				{Question: "valid q"}, // duplicate normalized key
				{Question: "???"},     // empty normalized key
			},
		})
		if len(qs) != 1 {
			t.Fatalf("expected 1 normalized ChatQuestion, got %+v", qs)
		}
		if qs[0].Header != "H" || qs[0].Question != "Valid Q?" || len(qs[0].Options) != maxOptionsPerQuestion {
			t.Fatalf("unexpected ChatQuestion normalization: %+v", qs[0])
		}
		if !qs[0].Options[0].Recommended || qs[0].Options[0].Label != "Alpha" || !qs[0].Options[1].Recommended || qs[0].Options[1].Description != "second" {
			t.Fatalf("unexpected option recommendation normalization: %+v", qs[0].Options[:2])
		}

		// []QuestionOption passed inside a map[string]any item, plus []string and invalid types.
		qs2 := ExtractQuestionsFromToolData(map[string]any{
			"questions": []any{
				"not-a-map",
				map[string]any{},
				map[string]any{"question": ""},
				map[string]any{
					"question": "Pick option?",
					"category": "Cat",
					"options": []QuestionOption{
						{Label: ""},
						{Label: "One", Recommended: true},
						{Label: "one"},
						{Label: "Two", Description: "desc (recommended)"},
					},
				},
			},
		})
		if len(qs2) != 1 || qs2[0].Header != "Cat" || len(qs2[0].Options) != 2 || !qs2[0].Options[1].Recommended {
			t.Fatalf("unexpected map with []QuestionOption result: %+v", qs2)
		}

		// All invalid items return nil.
		if got := ExtractQuestionsFromToolData(map[string]any{"questions": []string{"raw string"}}); got != nil {
			t.Fatalf("expected nil when all raw items are strings, got %+v", got)
		}
		if got := ExtractQuestionsFromToolData(map[string]any{"questions": 12345}); got != nil {
			t.Fatalf("expected nil for non-slice questions, got %+v", got)
		}
		if opts := parseToolOptions(nil); len(opts) != 0 {
			t.Fatalf("expected empty options for nil, got %+v", opts)
		}
		if opts := parseToolOptions(12345); len(opts) != 0 {
			t.Fatalf("expected empty options for int, got %+v", opts)
		}
		if opts := parseToolOptions([]QuestionOption{{Label: "1"}, {Label: "2"}, {Label: "3"}, {Label: "4"}, {Label: "5"}, {Label: "6"}, {Label: "7"}, {Label: "8"}, {Label: "9"}}); len(opts) != maxOptionsPerQuestion {
			t.Fatalf("expected cap at %d for []QuestionOption, got %d", maxOptionsPerQuestion, len(opts))
		}
		if opts := parseToolOptions([]map[string]any{{"label": "A", "isRecommended": true}, {"label": "B", "recommended": true}}); len(opts) != 2 || !opts[0].Recommended || !opts[1].Recommended {
			t.Fatalf("unexpected map recommended flags: %+v", opts)
		}
	})
}

func TestExtractQuestionsFromMarkdown_ExtraPaths(t *testing.T) {
	t.Run("empty input and fenced block edge cases", func(t *testing.T) {
		if qs := ExtractQuestionsFromMarkdown("   \n\t  "); qs != nil {
			t.Fatalf("expected nil for blank markdown, got %+v", qs)
		}
		// CRLF, CR, 4-backtick outer fence containing triple backticks, invalid backtick info string,
		// shorter closing fence and closing fence with trailing text, unclosed fence at EOF.
		md := "````md\r\n```js\r\n// Soll ich das fragen?\r\n```\r\n```\r\n````extra\r\n````\r" +
			"```inline`not-a-fence\n" +
			"Soll ich diesen Punkt trotzdem erkennen?\n" +
			"~~~\n" +
			"Soll ich das ungeschlossene Fence ignorieren?\n"
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 || qs[0].Question != "Soll ich diesen Punkt trotzdem erkennen?" {
			t.Fatalf("expected exactly 1 question outside fences, got %+v", qs)
		}
		if ch, n := detectFenceMarker("``"); n != 0 || ch != 0 {
			t.Fatalf("expected short marker rejected, got %q %d", ch, n)
		}
		if ch, n := detectFenceMarker("abc"); n != 0 || ch != 0 {
			t.Fatalf("expected non-fence marker rejected, got %q %d", ch, n)
		}
		if isClosingFence("``", '`', 3) || isClosingFence("```foo", '`', 3) {
			t.Fatalf("expected invalid closing fences rejected")
		}
	})

	t.Run("rules tables indented code tabs empty blockquote and headings", func(t *testing.T) {
		md := "### Kurze Überschrift\n" +
			"---\n" +
			"> \n" +
			"    const x = sollIchDasFragen ? 1 : 2;\n" +
			"### Detaillierte Überschrift für diese Frage\n" +
			"Welche Farbe soll der Button bekommen?\n" +
			"\n" +
			"### Dies ist eine extrem lange Überschrift die weit über achtundvierzig Zeichen hinausgeht\n" +
			"Welche Schriftart soll verwendet werden?\n" +
			"\n" +
			"### H\n" +
			"Welche Größe soll das Modal haben?\n" +
			"\n" +
			"Mehrere Optionen sind möglich:\n" +
			"Welche Module sollen aktiviert werden?\n" +
			"\t- Auth\n" +
			"\t- Billing\n" +
			"\n" +
			"## How does caching work?\n" +
			"It stores values in memory.\n" +
			"\n" +
			"Soll ich den Cache sofort leeren?\n" +
			"Ja, das habe ich bereits erledigt.\n" +
			"\n" +
			"Should I skip this step?\n" +
			"No, we should keep it.\n" +
			"\n" +
			"### Normaler Hinweis\n" +
			"Das ist nur Text.\n"
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 4 {
			t.Fatalf("expected 4 extracted questions (skipping rhetorical & self-answered), got %d: %+v", len(qs), qs)
		}
		if qs[0].Header != "Detaillierte Überschrift für diese Frage" {
			t.Fatalf("expected heading propagated as header, got %q", qs[0].Header)
		}
		if qs[1].Header != "" || qs[2].Header != "" {
			t.Fatalf("expected too-long and too-short headings ignored, got %q / %q", qs[1].Header, qs[2].Header)
		}
		if !qs[3].MultiSelect || len(qs[3].Options) != 2 {
			t.Fatalf("expected MultiSelect from prevNonBlankRaw and 2 tabbed options, got %+v", qs[3])
		}
	})

	t.Run("multi-question line duplicate upgrade and cap inside line", func(t *testing.T) {
		md := "Welche Datenbank sollen wir nutzen? Welche Queue passt besser?\n" +
			"- Redis\n" +
			"- RabbitMQ\n\n" +
			"Welche Datenbank sollen wir nutzen?\n" +
			"- PostgreSQL\n" +
			"- SQLite\n"
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 2 {
			t.Fatalf("expected 2 unique questions, got %+v", qs)
		}
		if len(qs[0].Options) != 2 || qs[0].Options[0].Label != "PostgreSQL" {
			t.Fatalf("expected duplicate with richer options to upgrade earlier entry, got %+v", qs[0])
		}
		if len(qs[1].Options) != 2 || qs[1].Options[0].Label != "Redis" {
			t.Fatalf("expected list options attached to last question on multi-question line, got %+v", qs[1])
		}

		// Multi-question single line hitting maxExtractedQuestions inside inner loop.
		var sb strings.Builder
		for i := 1; i <= 10; i++ {
			if i > 1 {
				sb.WriteByte(' ')
			}
			fmt.Fprintf(&sb, "Welche Einstellung passt für Punkt %s?", strings.Repeat("A", i))
		}
		capped := ExtractQuestionsFromMarkdown(sb.String())
		if len(capped) != maxExtractedQuestions {
			t.Fatalf("expected cap at %d, got %d", maxExtractedQuestions, len(capped))
		}
	})

	t.Run("bold header with more than 4 words and code line rejection", func(t *testing.T) {
		md := "**Dies ist ein zu langer Header Prefix**: Welche Option passt hier?\n" +
			"const x = user ? a : b\n" +
			"SELECT * FROM users WHERE name?\n" +
			"WHERE id = ?\n" +
			"https://example.com/test?foo=bar\n" +
			"Erster Satz. **Auth:** Welche Strategie bevorzugst du?\n" +
			"Soll ich weitermachen? (Hinweis zur Ausführung)\n" +
			"Soll ich weitermachen mit (A / B)?\n" +
			"Wahl (A / B)?\n"
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) < 3 {
			t.Fatalf("expected >=3 valid questions, got %+v", qs)
		}
		if qs[0].Header != "" {
			t.Fatalf("expected >4-word bold prefix not treated as header, got %q", qs[0].Header)
		}
		foundAuth := false
		for _, q := range qs {
			if q.Header == "Auth" {
				foundAuth = true
			}
		}
		if !foundAuth {
			t.Fatalf("expected sentence-level bold header 'Auth', got %+v", qs)
		}
	})
}

func TestExtractQuestionsFromMarkdown_OptionsAndInlineChoicesExtra(t *testing.T) {
	t.Run("option continuation lines blank boundaries single-option rules and bold formats", func(t *testing.T) {
		md := "Wie soll gebaut werden?\n" +
			"- **Option A** (Beta) — Erste Zeile\n" +
			"  zweite Zeile Beschreibung\n" +
			"  dritte Zeile Beschreibung\n" +
			"- **Variante B:** Mit Doppelpunkt im Fetttext\n" +
			"- (Empfohlen) **Variante C** — Mit Empfehlung vorne\n" +
			"\n" +
			"-Plain D – En-Dash ohne Leerzeichen\n" +
			"\n" +
			"\n" +
			"- Ignoriert nach zwei Leerzeilen\n"
		qs := ExtractQuestionsFromMarkdown(md)
		if len(qs) != 1 {
			t.Fatalf("expected 1 question, got %+v", qs)
		}
		if len(qs[0].Options) != 3 {
			t.Fatalf("expected 3 options stopping before unspaced dash/double blank, got %+v", qs[0].Options)
		}
		if qs[0].Options[0].Label != "Option A (Beta)" || !strings.Contains(qs[0].Options[0].Description, "dritte Zeile") {
			t.Fatalf("unexpected continuation/tag option[0]: %+v", qs[0].Options[0])
		}
		if qs[0].Options[1].Label != "Variante B" || qs[0].Options[1].Description != "Mit Doppelpunkt im Fetttext" {
			t.Fatalf("unexpected bold-colon-inside option[1]: %+v", qs[0].Options[1])
		}
		if qs[0].Options[2].Label != "Variante C" || !qs[0].Options[2].Recommended {
			t.Fatalf("unexpected leading recommended option[2]: %+v", qs[0].Options[2])
		}

		// Two blank lines before first option -> no options collected.
		twoBlank := "Welche Option willst du?\n\n\n- Alpha\n- Beta\n"
		tbQs := ExtractQuestionsFromMarkdown(twoBlank)
		if len(tbQs) != 1 || len(tbQs[0].Options) != 0 {
			t.Fatalf("expected 0 options after 2 blank lines, got %+v", tbQs)
		}

		// Single bullet without bold cue rejected; single bullet with bold cue accepted; single numbered rejected; single Option A accepted.
		singleCases := []struct {
			name string
			md   string
			want int
		}{
			{"single plain bullet", "Welche Richtung passt?\n- Nur ein Punkt\n", 0},
			{"single bold bullet", "Welche Richtung passt?\n- **Option A**: Nur eine explizite Wahl\n", 1},
			{"single numbered", "Welche Richtung passt?\n1. Nur eine Nummer\n", 0},
			{"single explicit option", "Welche Richtung passt?\nOption 1: Nur ein explizites Label\n", 1},
			{"bold option item", "Welche Richtung passt?\n**Option 1** (Empfohlen): Direkt ausführen\n", 1},
			{"stopped by prose line", "Welche Richtung passt?\n- **Option A**: Eins\nNormale Zeile beendet Liste.\n", 1},
			{"stopped by question with trailing paren", "Welche Richtung passt?\n- **Option A**: Eins\n- Soll ich noch etwas prüfen? (Info)\n", 1},
			{"stopped by shallow sibling", "1. Welche Richtung passt?\n   - **Option A**: Eins\n2. Zweiter Punkt ohne Frage\n", 1},
		}
		for _, tc := range singleCases {
			t.Run(tc.name, func(t *testing.T) {
				got := ExtractQuestionsFromMarkdown(tc.md)
				if len(got) == 0 {
					t.Fatalf("expected at least 1 question for %q", tc.md)
				}
				if len(got[0].Options) != tc.want {
					t.Fatalf("got %d options (%+v), want %d", len(got[0].Options), got[0].Options, tc.want)
				}
			})
		}
	})

	t.Run("option parsing separators edge cases", func(t *testing.T) {
		if opt, cue := parseMarkdownOption("   "); opt.Label != "" || cue {
			t.Fatalf("expected empty option for blank input, got %+v %v", opt, cue)
		}
		// Empty label after stripping marker falls back to raw text.
		opt, _ := parseMarkdownOption("(Empfohlen)")
		if !opt.Recommended {
			t.Fatalf("expected Recommended=true on marker-only option, got %+v", opt)
		}
		// Unspaced em-dash and colon URL skip and >64 rune colon skip.
		l, d := splitOptionLabelAndDescription("Fast—Low latency")
		if l != "Fast" || d != "Low latency" {
			t.Fatalf("unexpected unspaced em-dash split: %q / %q", l, d)
		}
		l, d = splitOptionLabelAndDescription("https: //example.com")
		if d != "" || l != "https: //example.com" {
			t.Fatalf("expected URL scheme colon skipped, got %q / %q", l, d)
		}
		longPrefix := strings.Repeat("a", 65) + ": tail"
		if _, d := splitOptionLabelAndDescription(longPrefix); d != "" {
			t.Fatalf("expected >64 rune colon prefix skipped, got desc %q", d)
		}
		if l, d := splitOptionLabelAndDescription("PlainLabel"); l != "PlainLabel" || d != "" {
			t.Fatalf("unexpected plain label split: %q / %q", l, d)
		}
		if s, found := stripRecommendedMarker("   "); s != "" || found {
			t.Fatalf("expected empty stripRecommendedMarker, got %q %v", s, found)
		}
		if s, found := stripRecommendedMarker("[Empfohlen] PostgreSQL — recommended"); !found || s != "PostgreSQL" {
			t.Fatalf("expected both prefix & suffix markers stripped, got %q %v", s, found)
		}
	})

	t.Run("inline choices pipes slashes prefixes and path guards", func(t *testing.T) {
		cases := []struct {
			raw  string
			want int
		}{
			{"", 0},
			{"z.B.", 0},
			{"z.B. JSON | YAML | TOML", 3},
			{"e.g. One|Two", 2},
			{"options: Ja/Nein", 2},
			{"choices: A | B | A", 2},
			{"Optionen: A | A", 0}, // <2 unique
			{"A", 0},               // no delimiter
			{"A |  | B", 0},        // empty part
			{"A | " + strings.Repeat("x", 65), 0},
			{"A|B|C|D|E|F|G|H|I", 0}, // >8 parts
			{"/api/v1/users", 0},     // leading slash
			{"./foo/bar", 0},         // relative path
			{"../foo/bar", 0},        // parent path
			{"https://a/b", 0},       // url
			{`a\b/c`, 0},             // backslash
			{"a/b/c/d/e/f", 0},       // >5 segments
			{"internal/pkg/file", 0}, // 3+ all-lower path
			{"foo/bar.go", 0},        // file extension
		}
		for _, tc := range cases {
			opts := parseInlineChoiceList(tc.raw)
			if len(opts) != tc.want {
				t.Fatalf("parseInlineChoiceList(%q): got %d (%+v), want %d", tc.raw, len(opts), opts, tc.want)
			}
		}

		// Balanced nested parens & unbalanced paren.
		if _, _, ok := splitTrailingBalancedParen("no paren"); ok {
			t.Fatalf("expected false when no closing paren")
		}
		if _, _, ok := splitTrailingBalancedParen("unbalanced b)"); ok {
			t.Fatalf("expected false when parens unbalanced")
		}
		base, inner, ok := splitTrailingBalancedParen("Soll ich (A (v1) / B)?")
		if ok || base != "" || inner != "" {
			t.Fatalf("expected false when string ends with '?', got %q %q %v", base, inner, ok)
		}
		base, inner, ok = splitTrailingBalancedParen("Soll ich (A (v1) / B)")
		if !ok || base != "Soll ich" || inner != "A (v1) / B" {
			t.Fatalf("unexpected nested paren split: base=%q inner=%q ok=%v", base, inner, ok)
		}

		if q, opts := extractPreQuestionInlineChoices("not a question"); q != "not a question" || opts != nil {
			t.Fatalf("expected unchanged non-question")
		}
		if q, opts := extractPreQuestionInlineChoices("Frage?"); q != "Frage?" || opts != nil {
			t.Fatalf("expected unchanged question without paren")
		}
		if q, opts := extractPreQuestionInlineChoices("(A / B)?"); q != "(A / B)?" || opts != nil {
			t.Fatalf("expected unchanged when base empty")
		}
		if q, opts := extractPreQuestionInlineChoices("Frage (nur info)?"); q != "Frage (nur info)?" || opts != nil {
			t.Fatalf("expected unchanged when paren has no choices")
		}
	})
}

func TestQuestionHelpers_SentenceSplittingCleaningAndBinary(t *testing.T) {
	t.Run("line question endings and markdown cleaning", func(t *testing.T) {
		if isLineAQuestion("") || isLineAQuestion("Kein Fragezeichen") || isLineAQuestion("WHERE id = ?") {
			t.Fatalf("expected false for empty/non-question/sql")
		}
		if !isLineAQuestion("Soll ich weitermachen? (Hinweis)") {
			t.Fatalf("expected true for question with trailing paren")
		}
		if !endsWithQuestionMark(`"Soll ich weitermachen?“`) || !isNaturalQuestionEnding(`«Soll ich weitermachen?»`) {
			t.Fatalf("expected curly/guillemet quoted questions accepted")
		}
		if isNaturalQuestionEnding("?") || isNaturalQuestionEnding("foo: ?") || isNaturalQuestionEnding("no-q") {
			t.Fatalf("expected bare/operator/non-question endings rejected")
		}
		if cleaned := cleanInlineMarkdown("``foo bar``"); cleaned != "foo bar" {
			t.Fatalf("unexpected double-backtick unwrap: %q", cleaned)
		}
		if cleaned := cleanInlineMarkdown("*kursiv*"); cleaned != "kursiv" {
			t.Fatalf("unexpected outer italic strip: %q", cleaned)
		}
		if cleaned := cleanInlineMarkdown(""); cleaned != "" {
			t.Fatalf("expected empty cleanInlineMarkdown")
		}
	})

	t.Run("sentence splitting abbreviations and code spans", func(t *testing.T) {
		if got := splitProseSentences("   "); got != nil {
			t.Fatalf("expected nil for blank sentences, got %+v", got)
		}
		got := splitProseSentences("Nutze `a. B` z.B. Redis. lowercase folgt. Zweiter Satz! ")
		if len(got) != 2 {
			t.Fatalf("expected 2 split sentences, got %d: %+v", len(got), got)
		}
		if isTrailingAbbreviation("") || isTrailingAbbreviation("normal.") || !isTrailingAbbreviation("(dr.") {
			t.Fatalf("unexpected isTrailingAbbreviation results")
		}
		if firstRune("") != 0 {
			t.Fatalf("expected 0 rune for empty string")
		}
	})

	t.Run("multi-select cues and binary language detection", func(t *testing.T) {
		if hasMultiSelectCue("  ") || hasMultiSelectCue("single choice only") {
			t.Fatalf("expected false for empty/single cues")
		}
		if !hasMultiSelectCue("Please select all that apply") {
			t.Fatalf("expected true for select all cue")
		}
		if detectBinaryDecisionLanguage("") != "" || detectBinaryDecisionLanguage("Bitte prüfen?") != "" {
			t.Fatalf("expected empty binary lang for blank/non-binary question")
		}
		if got := detectBinaryDecisionLanguage("Also: und soll ich starten?"); got != "de" {
			t.Fatalf("expected 'de' for conjunction clause, got %q", got)
		}
		if got := detectBinaryDecisionLanguage("Vielleicht soll ich warten?"); got != "de" {
			t.Fatalf("expected 'de' fallback substring match, got %q", got)
		}
		if got := detectBinaryDecisionLanguage("Maybe should we wait?"); got != "en" {
			t.Fatalf("expected 'en' fallback substring match, got %q", got)
		}
	})

	t.Run("FormatAnswersMessage mergeQuestions and collectUnansweredQuestions", func(t *testing.T) {
		pending := []ChatQuestion{
			{ID: "q-1", Question: "Welche DB?"},
		}
		// Duplicate selected labels deduped & empty labels skipped.
		got := FormatAnswersMessage(pending, AnswerRequest{
			Answers: []QuestionAnswerInput{
				{QuestionID: "q-1", SelectedLabels: []string{"  ", "Postgres", "postgres"}},
			},
		})
		if got != "Zu „Welche DB?“: Postgres" {
			t.Fatalf("unexpected deduped answer: %q", got)
		}
		// Single answer without question text.
		if single := FormatAnswersMessage(nil, AnswerRequest{Answers: []QuestionAnswerInput{{CustomText: "Nur Text"}}}); single != "Nur Text" {
			t.Fatalf("unexpected single questionless answer: %q", single)
		}
		// Multiple answers where one has no question text & one empty answer skipped.
		multi := FormatAnswersMessage(pending, AnswerRequest{
			Answers: []QuestionAnswerInput{
				{QuestionID: "q-1", CustomText: "   "},
				{CustomText: "Ohne Frage"},
				{Question: "Unbekannte Frage?", SelectedLabels: []string{"Ja"}},
			},
		})
		wantMulti := "1. Ohne Frage\n2. Unbekannte Frage? → Ja"
		if multi != wantMulti {
			t.Fatalf("got %q, want %q", multi, wantMulti)
		}
		if empty := FormatAnswersMessage(pending, AnswerRequest{Answers: []QuestionAnswerInput{{QuestionID: "q-1"}}}); empty != "" {
			t.Fatalf("expected empty string when all answers blank, got %q", empty)
		}

		// mergeQuestions edge cases.
		existing := []ChatQuestion{
			{ID: "q-md-1", Source: questionSourceMarkdown, Question: "Welche DB?", Options: []QuestionOption{{ID: "opt-1", Label: "A"}}, Answered: true, AnswerText: "A"},
		}
		if same, changed := mergeQuestions(existing, nil); changed || len(same) != 1 {
			t.Fatalf("expected unchanged for empty incoming")
		}
		merged, changed := mergeQuestions(existing, []ChatQuestion{
			{Question: "???"},
			{ID: "q-md-2", Source: questionSourceMarkdown, Question: "Welche DB?", Options: []QuestionOption{{ID: "opt-1", Label: "A"}, {ID: "opt-2", Label: "B"}}},
			{ID: "q-md-1", Source: questionSourceMarkdown, Question: "Zweite Frage?"},
			{ID: "", Source: questionSourceTool, Question: "Dritte Frage?"},
		})
		if !changed || len(merged) != 3 {
			t.Fatalf("expected 3 merged questions with changed=true, got %+v %v", merged, changed)
		}
		if merged[0].ID != "q-md-1" || !merged[0].Answered || merged[0].AnswerText != "A" || len(merged[0].Options) != 2 {
			t.Fatalf("expected upgraded duplicate to preserve ID/Answered/AnswerText, got %+v", merged[0])
		}
		if merged[1].ID == "q-md-1" || !strings.HasPrefix(merged[1].ID, "q-md-") {
			t.Fatalf("expected collision-free q-md ID, got %q", merged[1].ID)
		}
		if !strings.HasPrefix(merged[2].ID, "q-tool-") {
			t.Fatalf("expected generated q-tool ID, got %q", merged[2].ID)
		}

		// Nil existing and cap at maxExtractedQuestions.
		var many []ChatQuestion
		for i := 0; i < 10; i++ {
			many = append(many, ChatQuestion{Question: fmt.Sprintf("Q %d?", i)})
		}
		capped, changed := mergeQuestions(nil, many)
		if !changed || len(capped) != maxExtractedQuestions {
			t.Fatalf("expected capped %d merged questions, got %d %v", maxExtractedQuestions, len(capped), changed)
		}

		if collectUnansweredQuestions(nil) != nil {
			t.Fatalf("expected nil for empty collectUnansweredQuestions")
		}
		unanswered := collectUnansweredQuestions(merged)
		if len(unanswered) != 2 {
			t.Fatalf("expected 2 unanswered questions, got %+v", unanswered)
		}
	})
}

func TestManager_AnswerRoutingBroadcastFilterAndValidationExtra(t *testing.T) {
	t.Run("nil registry and empty message validation", func(t *testing.T) {
		mgr := NewManager(t.TempDir(), nil, nil, nil, nil)
		ws := config.Workspace{ID: "ws-val", Path: t.TempDir()}
		if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "   "}); err == nil {
			t.Fatalf("expected error for empty message")
		}
		if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "Hi"}); err == nil {
			t.Fatalf("expected error for nil registry")
		}
		if _, err := mgr.AnswerQuestions(ws, "", AnswerRequest{RawMessage: "Ja"}); err == nil {
			t.Fatalf("expected error for nil registry in AnswerQuestions")
		}
		if _, _, err := mgr.AnswerBatch(ws, BatchAnswerRequest{Items: []BatchAnswerItem{{LayerID: "main", RawMessage: "Ja"}}}); err == nil {
			t.Fatalf("expected error for nil registry in AnswerBatch")
		}
	})

	t.Run("broadcast filtering unknown layer duplicates all-readonly and partial running", func(t *testing.T) {
		dataDir := t.TempDir()
		_, ws := makeMultiRepoWorkspace(t)
		started := make(chan string, 4)
		release := make(chan struct{})

		reg := providers.NewRegistry(config.CustomProviderConfig{})
		reg.Register(&fakeProvider{
			id:     "claude-code",
			name:   "Claude Code",
			binary: "claude",
			runFn: func(ctx context.Context, req providers.RunRequest, onLine func(providers.ParsedLine)) error {
				lid := strings.TrimPrefix(req.AgentName, "chat:")
				started <- lid
				<-release
				onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: "ok"})
				return nil
			},
		})
		mgr := NewManager(dataDir, reg, nil, nil, nil)

		if _, _, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"ghost"}, Message: "hi"}); err == nil {
			t.Fatalf("expected error for unknown layer")
		}
		if _, _, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"backend"}, Provider: "missing", Message: "hi"}); err == nil {
			t.Fatalf("expected error for unknown provider")
		}

		// Duplicate & blank layerIDs deduped.
		_, list, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"", "backend", "backend"}, Message: "start"})
		if err != nil || len(list) != 1 || list[0] != "backend" {
			t.Fatalf("expected only backend started, got %v err=%v", list, err)
		}
		<-started

		// Partial running: backend skipped, frontend still starts!
		_, list2, err := mgr.SendMessage(ws, SendRequest{LayerIDs: []string{"backend", "frontend"}, Message: "start2"})
		if err != nil || len(list2) != 1 || list2[0] != "frontend" {
			t.Fatalf("expected frontend started while backend running, got %v err=%v", list2, err)
		}
		<-started
		close(release)
		mgr.Wait()

		// All layers read-only -> default broadcast falls back to all layers.
		roWS := config.Workspace{
			ID:              "ws-all-ro",
			Name:            "AllRO",
			Path:            t.TempDir(),
			DefaultProvider: "claude-code",
			Layers: []config.LayerConfig{
				{ID: "hub", Role: "hub", Access: "read-only"},
				{ID: "docs", Role: "docs", Access: "read-only"},
			},
		}
		release = make(chan struct{})
		close(release)
		_, roStarted, err := mgr.SendMessage(roWS, SendRequest{Message: "check"})
		if err != nil || len(roStarted) != 2 {
			t.Fatalf("expected all read-only fallback to target 2 layers, got %v err=%v", roStarted, err)
		}
		mgr.Wait()
	})

	t.Run("AnswerQuestions and AnswerBatch routing edge cases", func(t *testing.T) {
		dataDir := t.TempDir()
		singleWS := config.Workspace{ID: "ws-ans-single", Name: "Single", Path: t.TempDir(), DefaultProvider: "claude-code"}
		_, multiWS := makeMultiRepoWorkspace(t)

		reg := providers.NewRegistry(config.CustomProviderConfig{})
		reg.Register(&fakeProvider{
			id:     "claude-code",
			name:   "Claude Code",
			binary: "claude",
			runFn: func(_ context.Context, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
				onLine(providers.ParsedLine{EventType: bus.EventStdout, Message: "Soll ich fortfahren?"})
				return nil
			},
		})
		mgr := NewManager(dataDir, reg, nil, nil, nil)

		if _, _, err := mgr.SendMessage(singleWS, SendRequest{Message: "start"}); err != nil {
			t.Fatalf("SendMessage single: %v", err)
		}
		mgr.Wait()

		// Empty layerID on single-repo workspace defaults to "main", matching by normalized Question text.
		ansSnap, err := mgr.AnswerQuestions(singleWS, "", AnswerRequest{
			Answers: []QuestionAnswerInput{{Question: "soll ich fortfahren", SelectedLabels: []string{"Ja"}}},
		})
		if err != nil || ansSnap.LayerID != "main" {
			t.Fatalf("expected main answered, got %+v err=%v", ansSnap, err)
		}
		mgr.Wait()

		// RawMessage marks pending questions answered with RawMessage.
		if _, err := mgr.AnswerQuestions(singleWS, "main", AnswerRequest{RawMessage: "Direkt weiter"}); err != nil {
			t.Fatalf("AnswerQuestions RawMessage: %v", err)
		}
		mgr.Wait()
		afterRaw, _ := mgr.GetSession(singleWS, "main")
		if len(afterRaw.Messages) < 4 || !afterRaw.Messages[3].Questions[0].Answered || afterRaw.Messages[3].Questions[0].AnswerText != "Direkt weiter" {
			t.Fatalf("expected RawMessage recorded on historical question, got %+v", afterRaw.Messages)
		}

		// Unknown provider error propagates from AnswerQuestions.
		if _, err := mgr.AnswerQuestions(singleWS, "main", AnswerRequest{RawMessage: "Hi", Provider: "unknown"}); err == nil {
			t.Fatalf("expected unknown provider error")
		}

		// AnswerBatch: empty layerId on multi-repo errors; empty layerId on single-repo defaults to main.
		if _, _, err := mgr.AnswerBatch(multiWS, BatchAnswerRequest{Items: []BatchAnswerItem{{LayerID: "   ", RawMessage: "Ja"}}}); err == nil {
			t.Fatalf("expected error for empty layerId on multi-repo")
		}
		_, singleBatch, err := mgr.AnswerBatch(singleWS, BatchAnswerRequest{
			Items: []BatchAnswerItem{
				{LayerID: "", RawMessage: "Batch Ja"},
				{LayerID: "main", RawMessage: "Duplicate ignored"},
			},
		})
		if err != nil || len(singleBatch) != 1 || singleBatch[0] != "main" {
			t.Fatalf("expected deduped main batch launch, got %v err=%v", singleBatch, err)
		}
		mgr.Wait()

		// AnswerBatch skips empty item when another valid item is present.
		_, multiBatch, err := mgr.AnswerBatch(multiWS, BatchAnswerRequest{
			Items: []BatchAnswerItem{
				{LayerID: "backend"},
				{LayerID: "frontend", RawMessage: "OK"},
			},
		})
		if err != nil || len(multiBatch) != 1 || multiBatch[0] != "frontend" {
			t.Fatalf("expected frontend started while empty backend skipped, got %v err=%v", multiBatch, err)
		}
		mgr.Wait()

		// markQuestionsAnsweredOnSession direct edge cases.
		markQuestionsAnsweredOnSession(nil, layerSendInput{})
		s := &Session{
			Messages: []Message{
				{Role: "assistant", Questions: []ChatQuestion{{ID: "q1", Question: "Alpha?"}, {ID: "q2", Question: "Beta?"}}},
			},
		}
		markQuestionsAnsweredOnSession(s, layerSendInput{
			answeredByID:   map[string]string{"q1": "Ans1"},
			answeredByNorm: map[string]string{"beta": "Ans2"},
		})
		if !s.Messages[0].Questions[0].Answered || s.Messages[0].Questions[0].AnswerText != "Ans1" ||
			!s.Messages[0].Questions[1].Answered || s.Messages[0].Questions[1].AnswerText != "Ans2" {
			t.Fatalf("expected explicit answer mapping even without PendingQuestions, got %+v", s.Messages[0].Questions)
		}
		if in := buildLayerSendInput("main", "raw", AnswerRequest{RawMessage: "raw"}); in.answeredByID != nil {
			t.Fatalf("expected nil answeredByID for RawMessage input")
		}
		if in := buildLayerSendInput("main", "x", AnswerRequest{Answers: []QuestionAnswerInput{{QuestionID: "q1"}}}); in.answeredByID != nil {
			t.Fatalf("expected nil answeredByID when answer text empty")
		}
	})

	t.Run("StopChat StopAll ResetChat edge cases", func(t *testing.T) {
		dataDir := t.TempDir()
		singleWS := config.Workspace{ID: "ws-stop-extra", Name: "Stop", Path: t.TempDir(), DefaultProvider: "claude-code"}
		reg := providers.NewRegistry(config.CustomProviderConfig{})
		mgr := NewManager(dataDir, reg, nil, nil, nil)

		if _, stopped := mgr.StopChat("missing-ws", "main"); stopped {
			t.Fatalf("expected false for StopChat on unknown workspace")
		}
		if count, _ := mgr.StopAll("missing-ws"); count != 0 {
			t.Fatalf("expected 0 for StopAll on unknown workspace, got %d", count)
		}
		if _, err := mgr.ResetChat(singleWS, "missing"); err == nil {
			t.Fatalf("expected error for ResetChat on unknown layer")
		}
		if snap, err := mgr.ResetChat(singleWS, ""); err != nil || snap.LayerID != "main" {
			t.Fatalf("expected ResetChat empty layerId to default to main, got %+v err=%v", snap, err)
		}

		// StopChat & StopAll on running turn with empty content sets "Vom Nutzer gestoppt".
		started := make(chan struct{}, 2)
		reg.Register(&fakeProvider{
			id:     "claude-code",
			name:   "Claude Code",
			binary: "claude",
			runFn: func(ctx context.Context, _ providers.RunRequest, _ func(providers.ParsedLine)) error {
				started <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			},
		})
		if _, _, err := mgr.SendMessage(singleWS, SendRequest{Message: "wait"}); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}
		<-started
		stoppedSnap, ok := mgr.StopChat(singleWS.ID, "main")
		if !ok || stoppedSnap.Messages[1].Error != "Vom Nutzer gestoppt" {
			t.Fatalf("expected stopped error text, got %+v ok=%v", stoppedSnap.Messages, ok)
		}
		mgr.Wait()

		if _, _, err := mgr.SendMessage(singleWS, SendRequest{Message: "wait2"}); err != nil {
			t.Fatalf("SendMessage 2: %v", err)
		}
		<-started
		n, snaps := mgr.StopAll(singleWS.ID)
		if n != 1 || snaps[0].Messages[3].Error != "Vom Nutzer gestoppt" {
			t.Fatalf("expected StopAll stopped error text, got n=%d snaps=%+v", n, snaps)
		}
		mgr.Wait()
	})
}

func TestManager_StreamingUsageErrorAndSessionSyncExtra(t *testing.T) {
	t.Run("streaming events errors throttling and usage reconciliation", func(t *testing.T) {
		dataDir := t.TempDir()
		ws := config.Workspace{ID: "ws-stream-extra", Name: "Stream", Path: t.TempDir(), DefaultProvider: "claude-code"}
		tracker, err := telemetry.NewTracker(dataDir)
		if err != nil {
			t.Fatalf("NewTracker: %v", err)
		}
		evBus := bus.New(filepath.Join(dataDir, "logs"))
		subCh, unsub := evBus.Subscribe(ws.ID)
		defer unsub()

		mode := "normal"
		reg := providers.NewRegistry(config.CustomProviderConfig{})
		reg.Register(&fakeProvider{
			id:     "claude-code",
			name:   "Claude Code",
			binary: "claude",
			runFn: func(_ context.Context, _ providers.RunRequest, onLine func(providers.ParsedLine)) error {
				switch mode {
				case "normal":
					// Status envelope ignored, synthetic summary ignored, non-delta appends, throttling, non-aggregate + aggregate token fallback.
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   `{"type":"init"}`,
						Raw:       `{"type":"init"}`,
						Data:      map[string]any{"type": "init"},
					})
					onLine(providers.ParsedLine{
						EventType: bus.EventHandoff,
						Message:   "Run completed (ok)",
						Data:      map[string]any{"result": ""},
					})
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "First line\n",
					})
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "Second line",
					})
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "Third line",
						Usage:     &providers.UsageHint{InputTokens: 10, OutputTokens: 5, Model: "claude-sonnet-4-6", Source: "step"},
					})
					// Raw usage JSON line via telemetry.ParseUsageLine (codex provider not skipped).
					for i := 0; i < 6; i++ {
						onLine(providers.ParsedLine{
							EventType: bus.EventStdout,
							Message:   ".",
							Data:      map[string]any{"delta": true},
						})
					}
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "",
						Data:      map[string]any{"resultEvent": true},
						Usage:     &providers.UsageHint{IsAggregate: true, CostUSD: 0.01},
					})
					return nil
				case "event_error":
					onLine(providers.ParsedLine{
						EventType: bus.EventStderr,
						Message:   "err fallback",
						Data:      map[string]any{"resultEvent": true, "error": "structured stream error"},
					})
					return nil
				case "ev_err":
					onLine(providers.ParsedLine{
						EventType: bus.EventError,
						Message:   "fatal event error",
					})
					return nil
				case "fallback_usage":
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "Final via result",
						Raw:       `{"type":"result","usage":{"input_tokens":40,"output_tokens":10}}`,
						Data:      map[string]any{"resultEvent": true, "finalResponse": "Final via result"},
					})
					return nil
				case "no_usage_tracker":
					onLine(providers.ParsedLine{
						EventType: bus.EventStdout,
						Message:   "Reply without explicit usage hint for estimation",
					})
					return nil
				}
				return nil
			},
		})

		mgr := NewManager(dataDir, reg, evBus, tracker, nil)
		if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "turn1"}); err != nil {
			t.Fatalf("turn1: %v", err)
		}
		mgr.Wait()
		s1, _ := mgr.GetSession(ws, "main")
		if !strings.Contains(s1.Messages[1].Content, "First line\nSecond line\nThird line") || strings.Contains(s1.Messages[1].Content, `"type":"init"`) {
			t.Fatalf("unexpected normal streaming content: %q", s1.Messages[1].Content)
		}
		if s1.TotalTokens != 15 {
			t.Fatalf("expected aggregate fallback to sumUsage=15, got %d", s1.TotalTokens)
		}

		// Verify delta throttling emitted fewer than 9 delta events (<= 5 initial + maybe 0 within 35ms).
		deltaEvents := 0
		for {
			select {
			case ev := <-subCh:
				if ev.Data["kind"] == "delta" {
					deltaEvents++
				}
			default:
				goto drained
			}
		}
	drained:
		if deltaEvents > 6 {
			t.Fatalf("expected delta throttling to cap bursts, got %d delta events", deltaEvents)
		}

		for _, tc := range []struct {
			m       string
			wantErr string
		}{
			{"event_error", "structured stream error"},
			{"ev_err", "fatal event error"},
		} {
			mode = tc.m
			if _, _, err := mgr.SendMessage(ws, SendRequest{Message: tc.m}); err != nil {
				t.Fatalf("%s: %v", tc.m, err)
			}
			mgr.Wait()
			s, _ := mgr.GetSession(ws, "main")
			if s.Status != StatusError || s.LastError != tc.wantErr {
				t.Fatalf("%s: expected error %q, got status=%q err=%q", tc.m, tc.wantErr, s.Status, s.LastError)
			}
		}

		mode = "fallback_usage"
		if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "fb"}); err != nil {
			t.Fatalf("fallback_usage: %v", err)
		}
		mgr.Wait()
		sFB, _ := mgr.GetSession(ws, "main")
		if sFB.TotalTokens <= 15 {
			t.Fatalf("expected raw ParseUsageLine tokens added, got total=%d", sFB.TotalTokens)
		}

		mode = "no_usage_tracker"
		if _, _, err := mgr.SendMessage(ws, SendRequest{Message: "est"}); err != nil {
			t.Fatalf("no_usage_tracker: %v", err)
		}
		mgr.Wait()
		sEst, _ := mgr.GetSession(ws, "main")
		if sEst.TotalTokens <= sFB.TotalTokens {
			t.Fatalf("expected fallback telemetry estimate to increase tokens, got %d -> %d", sFB.TotalTokens, sEst.TotalTokens)
		}

		// Tracker==nil branch with UsageHint cost estimation.
		mgrNoTracker := NewManager(t.TempDir(), reg, nil, nil, nil)
		mode = "normal"
		if _, _, err := mgrNoTracker.SendMessage(ws, SendRequest{Message: "notracker"}); err != nil {
			t.Fatalf("notracker: %v", err)
		}
		mgrNoTracker.Wait()
		sNT, _ := mgrNoTracker.GetSession(ws, "main")
		if sNT.TotalTokens != 15 || sNT.TotalCostUSD <= 0 {
			t.Fatalf("expected tracker==nil tokens=15 & cost>0, got tokens=%d cost=%f", sNT.TotalTokens, sNT.TotalCostUSD)
		}

		// Direct executeTurn with missing provider emits error cleanly.
		ctx, cancel := context.WithCancel(context.Background())
		mgrNoTracker.mu.Lock()
		mgrNoTracker.runSeq[makeRunKey(ws.ID, "main")]++
		gen := mgrNoTracker.runSeq[makeRunKey(ws.ID, "main")]
		mgrNoTracker.mu.Unlock()
		mgrNoTracker.wg.Add(1)
		mgrNoTracker.executeTurn(pendingLaunch{
			wsID: ws.ID, layerID: "main", providerID: "gone", ctx: ctx, cancel: cancel, gen: gen,
		})
		sGone, _ := mgrNoTracker.GetSession(ws, "main")
		if sGone.Status != StatusError || !strings.Contains(sGone.LastError, "gone") {
			t.Fatalf("expected missing provider error, got %+v", sGone)
		}
	})

	t.Run("helper functions error formatting flags sessionId toolCall prompt", func(t *testing.T) {
		if got := formatRunError(errors.New("boom"), "stream err", "ignored"); got != "stream err" {
			t.Fatalf("unexpected formatRunError stream override: %q", got)
		}
		got := formatRunError(errors.New("boom"), "", "l1\nl2\nl3\nl4\nl5\nl6")
		if strings.Contains(got, "l1") || !strings.Contains(got, "l3") || !strings.Contains(got, "l6") {
			t.Fatalf("expected last 4 stderr lines, got %q", got)
		}
		if got := formatRunError(errors.New("boom"), "", ""); got != "boom" {
			t.Fatalf("unexpected formatRunError plain: %q", got)
		}

		if isUnknownFlagError(nil, "") || !isUnknownFlagError(errors.New("invalid --output-format flag"), "") {
			t.Fatalf("unexpected isUnknownFlagError results")
		}
		if isSyntheticResultSummary(providers.ParsedLine{Data: nil}, "Run completed (x)") {
			t.Fatalf("expected false when Data nil")
		}
		if isIgnoredStatusEnvelope(providers.ParsedLine{EventType: bus.EventStdout, Raw: `{"type":"other"}`, Data: map[string]any{"type": "other"}}, `{"type":"other"}`) {
			t.Fatalf("expected non-status envelope not ignored")
		}
		if extractSessionID(providers.ParsedLine{}) != "" {
			t.Fatalf("expected empty session id for nil data")
		}
		if sid := extractSessionIDFromMap(map[string]any{"step_update": map[string]any{"thread_id": "t-9"}}); sid != "t-9" {
			t.Fatalf("expected nested thread_id t-9, got %q", sid)
		}
		if sid := extractSessionIDFromMap(map[string]any{"unknown": "x"}); sid != "" {
			t.Fatalf("expected empty sid, got %q", sid)
		}

		tc := buildToolCallFromLine(providers.ParsedLine{
			Message: "Tool call: custom detail",
			Data:    map[string]any{"tool_name": "Bash", "state": "done"},
		})
		if tc.Name != "Bash" || tc.Detail != "custom detail" || tc.Status != "done" {
			t.Fatalf("unexpected toolCall: %+v", tc)
		}
		tc2 := buildToolCallFromLine(providers.ParsedLine{Data: map[string]any{"toolError": "perm denied"}})
		if tc2.Name != "tool" || tc2.Detail != "perm denied" || tc2.Status != "running" {
			t.Fatalf("unexpected fallback toolCall: %+v", tc2)
		}

		prompt := buildChatPrompt("Now", "", []Message{
			{Role: "system", Content: "sys note"},
			{Role: "assistant", Content: "   "},
			{Role: "user", Content: strings.Repeat("x", 2000)},
		})
		if !strings.Contains(prompt, "System: sys note") || !strings.Contains(prompt, "…") {
			t.Fatalf("unexpected buildChatPrompt recap: %s", prompt)
		}
	})
}

func TestManager_PersistenceLegacyReloadAndMetadataSyncExtra(t *testing.T) {
	t.Run("in-memory manager legacy raw array corrupt JSON and field normalization", func(t *testing.T) {
		memMgr := NewManager("", providers.NewRegistry(config.CustomProviderConfig{}), nil, nil, nil)
		wsMem := config.Workspace{ID: "ws-mem", Path: ""}
		snaps := memMgr.EnsureWorkspaceChats(wsMem)
		if len(snaps) != 1 || snaps[0].RepoName != "Workspace" {
			t.Fatalf("expected in-memory Workspace fallback, got %+v", snaps)
		}

		// Legacy raw JSON array with nil, empty layerId, missing fields, questions & pendingQuestions.
		dataDir := t.TempDir()
		wsID := "ws/weird:id"
		storeDir := filepath.Join(dataDir, "repochats")
		if err := os.MkdirAll(storeDir, 0o700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		legacy := []any{
			nil,
			map[string]any{"layerId": ""},
			map[string]any{
				"layerId":  "extra",
				"provider": "claude-code",
				"messages": []map[string]any{
					{"id": "m1", "role": "assistant", "content": "Q?", "questions": []map[string]any{{"id": "q1", "question": "Q?"}}},
				},
				"pendingQuestions": []map[string]any{{"id": "q1", "question": "Q?"}},
			},
		}
		raw, _ := json.Marshal(legacy)
		storePath := filepath.Join(storeDir, sanitizeID(wsID)+".json")
		if err := os.WriteFile(storePath, raw, 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		reg := providers.NewRegistry(config.CustomProviderConfig{})
		mgr := NewManager(dataDir, reg, nil, nil, nil)
		ws := config.Workspace{
			ID:              wsID,
			Path:            t.TempDir(),
			DefaultProvider: "claude-code",
			Layers: []config.LayerConfig{
				{ID: ""}, // skipped
				{ID: "api", Path: ""},
			},
		}
		got := mgr.EnsureWorkspaceChats(ws)
		if len(got) != 1 || got[0].RepoName != "api" || got[0].Role != "repo" {
			t.Fatalf("expected api layer defaults, got %+v", got)
		}
		extra, ok := mgr.GetSession(ws, "extra")
		if !ok || extra.WorkspaceID != wsID || extra.ID == "" || extra.Status != StatusIdle || len(extra.PendingQuestions) != 1 {
			t.Fatalf("unexpected normalized legacy session: ok=%v %+v", ok, extra)
		}
		// orderedLayerIDsLocked appends extra sessions sorted alphabetically.
		mgr.mu.Lock()
		order := mgr.orderedLayerIDsLocked(wsID)
		mgr.mu.Unlock()
		if len(order) != 2 || order[0] != "api" || order[1] != "extra" {
			t.Fatalf("expected [api extra], got %v", order)
		}

		// Corrupt JSON file is ignored cleanly.
		corruptDir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(corruptDir, "repochats"), 0o700)
		_ = os.WriteFile(filepath.Join(corruptDir, "repochats", "ws-corrupt.json"), []byte("{not-json"), 0o600)
		mgrCorrupt := NewManager(corruptDir, reg, nil, nil, nil)
		cSnaps := mgrCorrupt.EnsureWorkspaceChats(config.Workspace{ID: "ws-corrupt", Path: filepath.Join(t.TempDir(), "myrepo")})
		if len(cSnaps) != 1 || cSnaps[0].RepoName != "myrepo" {
			t.Fatalf("expected corrupt file fallback to clean myrepo session, got %+v", cSnaps)
		}
	})

	t.Run("syncSessionMetadata common parent sanitizeID truncateRunes and nil clones", func(t *testing.T) {
		mgr := NewManager("", providers.NewRegistry(config.CustomProviderConfig{}), nil, nil, nil)
		s := &Session{}
		if !syncSessionMetadata(s, "R", "/tmp/r", "backend", true, "codex", "gpt-5", "high", mgr) {
			t.Fatalf("expected syncSessionMetadata to report changes")
		}
		if s.RepoName != "R" || s.RepoPath != "/tmp/r" || s.Role != "backend" || !s.ReadOnly ||
			s.Provider != "codex" || s.Model != "gpt-5" || s.Effort != "high" || s.Status != StatusIdle || s.Messages == nil {
			t.Fatalf("unexpected synced session: %+v", s)
		}
		if syncSessionMetadata(s, "R", "/tmp/r", "backend", true, "codex", "gpt-5", "high", mgr) {
			t.Fatalf("expected second syncSessionMetadata call to report no changes")
		}

		// resolveCommonParentDir with <2 concrete dirs returns "".
		wsOne := config.Workspace{Path: t.TempDir(), Layers: []config.LayerConfig{{ID: "hub", Role: "orchestrator", Path: "."}, {ID: "only", Path: ""}}}
		if got := resolveCommonParentDir(wsOne); got != "" {
			t.Fatalf("expected empty common parent for <2 dirs, got %q", got)
		}
		if got := sanitizeID("   "); got != "workspace" {
			t.Fatalf("expected workspace fallback for blank sanitizeID, got %q", got)
		}
		if got := truncateRunes("hello", 0); got != "hello" {
			t.Fatalf("expected unchanged truncateRunes(max<=0), got %q", got)
		}
		if got := truncateRunes("hello", 1); got != "…" {
			t.Fatalf("expected ellipsis for truncateRunes(max=1), got %q", got)
		}
		if cs := cloneSession(nil); cs.Messages == nil {
			t.Fatalf("expected non-nil Messages for cloneSession(nil)")
		}
		if cq := cloneQuestions(nil); cq != nil {
			t.Fatalf("expected nil for cloneQuestions(nil)")
		}
	})
}

func TestTerminal_ExtraPaths(t *testing.T) {
	if got := buildResumeCommandWithBinary("claude", "", "", "s1", "m1", ""); got != "claude --resume s1 --model m1" {
		t.Fatalf("unexpected claude empty repoPath cmd: %q", got)
	}
	if got := buildInteractiveCLICommand("agy", "", "c1", "m1"); got != "agy --conversation c1 --model m1" {
		t.Fatalf("unexpected agy alias cmd: %q", got)
	}
	if got := buildInteractiveCLICommand("gemini", "", "g1", "m1"); got != "gemini --resume g1 --model m1" {
		t.Fatalf("unexpected gemini alias cmd: %q", got)
	}
	if got := buildInteractiveCLICommand("custom", "", "", ""); got != "custom" {
		t.Fatalf("unexpected custom cmd: %q", got)
	}
	if got := buildInteractiveCLICommand("other", "my-bin", "", ""); got != "my-bin" {
		t.Fatalf("unexpected custom binary cmd: %q", got)
	}
	if got := shellArg(""); got != "''" {
		t.Fatalf("expected quoted empty shellArg, got %q", got)
	}
	if got := shellArg("a b"); !strings.Contains(got, "'") {
		t.Fatalf("expected quoted shellArg with space, got %q", got)
	}
	if got := escapeAppleScriptString(`a"b\c`); got != `a\"b\\c` {
		t.Fatalf("unexpected escaped AppleScript: %q", got)
	}
	if got := stripLeadingUnixCD("cd '/tmp' && claude"); got != "claude" {
		t.Fatalf("unexpected stripLeadingUnixCD: %q", got)
	}
	if got := stripLeadingUnixCD("claude"); got != "claude" {
		t.Fatalf("unexpected stripLeadingUnixCD passthrough: %q", got)
	}

	ws := config.Workspace{ID: "ws-term-extra", Name: "Term", Path: t.TempDir(), DefaultProvider: "claude-code"}
	mgr := NewManager(t.TempDir(), providers.NewRegistry(config.CustomProviderConfig{}), nil, nil, nil)
	mgr.SetTerminalLauncher(func(_, _, _ string) (string, error) { return "stub", nil })

	if _, err := mgr.OpenInTerminal(ws, "missing", "", ""); err == nil {
		t.Fatalf("expected error for unknown layer in OpenInTerminal")
	}
	res, err := mgr.OpenInTerminal(ws, "", "", "")
	if err != nil || !res.Launched || res.LayerID != "main" {
		t.Fatalf("expected single-repo empty layerId default to main, got %+v err=%v", res, err)
	}
	if _, err := mgr.OpenMultipleInTerminals(ws, []string{"missing"}, "", ""); err == nil {
		t.Fatalf("expected error for unknown layer in OpenMultipleInTerminals")
	}

	// launchTerminalForOS failure fallbacks with empty PATH.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DISPLAY", ":99")
	if _, err := launchTerminalForOS("linux", ws.Path, "t", "cmd"); err == nil {
		t.Fatalf("expected linux no-terminal error")
	}
	if _, err := launchTerminalForOS("windows", ws.Path, "t", "cd '/x' && cmd"); err == nil {
		t.Fatalf("expected windows no-terminal error")
	}
	if _, err := launchTerminalForOS("darwin", ws.Path, "t", "cmd"); err == nil {
		t.Fatalf("expected darwin osascript error")
	}
}
