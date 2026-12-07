package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseInterspersed(t *testing.T) {
	fs := newFlagSet("x", io.Discard)
	asJSON := fs.Bool("json", false, "")
	limit := fs.Int("limit", 0, "")
	pos, err := parseInterspersed(fs, []string{"a", "--json", "b", "--limit=3", "c", "--", "--not-a-flag"})
	if err != nil {
		t.Fatal(err)
	}
	if !*asJSON || *limit != 3 {
		t.Fatalf("flags not parsed: json=%v limit=%d", *asJSON, *limit)
	}
	if want := []string{"a", "b", "c", "--not-a-flag"}; !reflect.DeepEqual(pos, want) {
		t.Fatalf("positionals = %v, want %v", pos, want)
	}
	if _, err := parseInterspersed(newFlagSet("y", io.Discard), []string{"a", "--unknown"}); err == nil {
		t.Fatal("unknown flag after a positional must be an error")
	}
	if _, err := parseInterspersed(newFlagSet("z", io.Discard), []string{"a", "-"}); err == nil {
		t.Fatal(`a lone "-" before "--" must be an error`)
	}
	if pos, err := parseInterspersed(newFlagSet("z", io.Discard), []string{"--", "-"}); err != nil || !reflect.DeepEqual(pos, []string{"-"}) {
		t.Fatalf(`"-" after "--" must be positional: pos=%v err=%v`, pos, err)
	}
}

func TestParseInterspersedDashDashAsFlagValue(t *testing.T) {
	cases := []struct {
		args    []string
		wantMsg string
		wantPos []string
	}{
		{[]string{"-m", "--", "p"}, "--", []string{"p"}},
		{[]string{"-m", "--", "p", "--", "-x"}, "--", []string{"p", "-x"}},
		{[]string{"--json", "--", "-m"}, "", []string{"-m"}},
		{[]string{"-m=--", "--", "--"}, "--", []string{"--"}},
		{[]string{"-m", "-m", "--", "-m"}, "-m", []string{"-m"}},
	}
	for _, c := range cases {
		fs := newFlagSet("x", io.Discard)
		fs.Bool("json", false, "")
		msg := fs.String("m", "", "")
		pos, err := parseInterspersed(fs, c.args)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if *msg != c.wantMsg || !reflect.DeepEqual(pos, c.wantPos) {
			t.Fatalf("%v: m=%q pos=%v, want m=%q pos=%v", c.args, *msg, pos, c.wantMsg, c.wantPos)
		}
	}
}

// Old hand-rolled loops parsed numbers with strconv.Atoi; flag.IntVar would read "08" as invalid octal.
// A missing repo path makes a successfully parsed invocation exit 1, a flag error exits 2.
func TestRunNumericFlagsAreDecimal(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	cases := []struct {
		args []string
		want int
	}{
		{[]string{"git", "log", "--limit", "08", "--skip", "010", missing}, 1},
		{[]string{"git", "log", "-n", "0x5", missing}, 2},
		{[]string{"graph-history", "--limit", "08", missing}, 1},
		{[]string{"graph-history", "-n", "0x5", missing}, 2},
		{[]string{"graph-export", "--max-nodes", "08", "--hops", "09", missing}, 1},
		{[]string{"graph-export", "--max-nodes", "0x5", missing}, 2},
		{[]string{"graph-impact", "--hops", "08", "--target", "x", missing}, 1},
		{[]string{"graph-pack", "--task", "x", "--tokens", "08", missing}, 1},
		{[]string{"graph-plan", "--task", "x", "--steps", "08", missing}, 1},
		{[]string{"graph-similar", "--limit", "08", missing}, 1},
		{[]string{"graph-brief", "-t", "08", missing}, 1},
		{[]string{"graph-federated", "--hops", "08", missing}, 1},
		{[]string{"forge", "issues", "--limit", "08", missing}, 1},
		{[]string{"forge", "prs", "-l", "08", missing}, 1},
		{[]string{"forge", "ci", "--limit", "08", missing}, 1},
		{[]string{"search", "foo", "--path", missing, "--context", "08"}, 1},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if _, code := Run(c.args, &out, &errb, "test", t.TempDir()); code != c.want {
			t.Errorf("%v: exit %d, want %d (stderr: %s)", c.args, code, c.want, errb.String())
		}
	}
}

func TestRunDashDashAsFlagValue(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{
		{"git", "commit", "-m", "--", missing},
		{"forge", "push", "--commit", "--", missing},
		{"handoff", "--title", "--", missing},
	} {
		var out, errb bytes.Buffer
		if _, code := Run(args, &out, &errb, "test", t.TempDir()); code != 1 {
			t.Errorf("%v: exit %d, want 1 (stderr: %s)", args, code, errb.String())
		}
	}
}
