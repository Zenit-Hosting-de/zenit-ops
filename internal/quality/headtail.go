package quality

import (
	"fmt"
	"sync"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// MarkerRoom bounds the "… N Bytes ausgelassen …" line String inserts between head and tail.
const MarkerRoom = 64

// HeadTailBuffer is an io.Writer keeping the first and the last bytes of a stream: a failing
// check prints its first error near the start, its summary at the end.
type HeadTailBuffer struct {
	mu        sync.Mutex
	headLimit int
	head      []byte
	tail      *gitops.TailBuffer
	total     int
}

// NewHeadTailBuffer keeps up to headBytes from the start and tailBytes from the end.
func NewHeadTailBuffer(headBytes, tailBytes int) *HeadTailBuffer {
	return &HeadTailBuffer{headLimit: headBytes, tail: gitops.NewTailBuffer(tailBytes)}
}

// Write never fails.
func (b *HeadTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.total += n
	if room := b.headLimit - len(b.head); room > 0 {
		k := min(room, len(p))
		b.head = append(b.head, p[:k]...)
		p = p[k:]
	}
	if len(p) > 0 {
		_, _ = b.tail.Write(p)
	}
	return n, nil
}

// Truncated reports whether bytes between head and tail were dropped.
func (b *HeadTailBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tail.Truncated()
}

// String returns head and tail joined by a marker naming the dropped byte count, cut at rune boundaries.
func (b *HeadTailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	head, tail := string(b.head), b.tail.String()
	if !b.tail.Truncated() {
		return head + tail
	}
	for i := len(head) - 1; i >= 0 && i >= len(head)-utf8.UTFMax; i-- {
		if utf8.RuneStart(head[i]) {
			if !utf8.FullRuneInString(head[i:]) {
				head = head[:i]
			}
			break
		}
	}
	start := 0
	for start < len(tail) && start < utf8.UTFMax && !utf8.RuneStart(tail[start]) {
		start++
	}
	tail = tail[start:]
	return fmt.Sprintf("%s\n… %d Bytes ausgelassen …\n%s", head, b.total-len(head)-len(tail), tail)
}
