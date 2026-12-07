package quality

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHeadTailBufferKeepsFirstErrorAndEnd(t *testing.T) {
	b := NewHeadTailBuffer(16, 16)
	_, _ = b.Write([]byte("short"))
	if got := b.String(); got != "short" || b.Truncated() {
		t.Fatalf("untruncated: %q", got)
	}

	b = NewHeadTailBuffer(16, 16)
	in := "ERROR first äöü" + strings.Repeat("x", 1000) + "ü summary FAIL"
	for _, c := range []byte(in) {
		_, _ = b.Write([]byte{c})
	}
	got := b.String()
	if !b.Truncated() || !utf8.ValidString(got) || !strings.HasPrefix(got, "ERROR first ä") || !strings.HasSuffix(got, "summary FAIL") {
		t.Fatalf("head+tail: %q", got)
	}
	head, rest, _ := strings.Cut(got, "\n… ")
	num, tail, _ := strings.Cut(rest, " Bytes ausgelassen …\n")
	if n, err := strconv.Atoi(num); err != nil || len(head)+n+len(tail) != len(in) {
		t.Fatalf("omitted count %q wrong for %q", num, got)
	}
}
