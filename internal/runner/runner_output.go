package runner

const maxJobOutputBufferBytes = 64 * 1024

// boundedTailBuffer retains at most max bytes from the tail of a stream while
// counting total bytes written for token-estimation fallback.
type boundedTailBuffer struct {
	max   int
	buf   []byte
	total int64
}

func newBoundedTailBuffer(maxBytes int) *boundedTailBuffer {
	if maxBytes <= 0 {
		maxBytes = maxJobOutputBufferBytes
	}
	return &boundedTailBuffer{max: maxBytes}
}

func (b *boundedTailBuffer) WriteString(s string) {
	if len(s) == 0 {
		return
	}
	b.total += int64(len(s))
	if b.max <= 0 {
		return
	}
	if len(s) >= b.max {
		if cap(b.buf) < b.max {
			b.buf = make([]byte, b.max)
		} else {
			b.buf = b.buf[:b.max]
		}
		copy(b.buf, s[len(s)-b.max:])
		return
	}
	if overflow := len(b.buf) + len(s) - b.max; overflow > 0 {
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
	}
	if len(b.buf)+len(s) > cap(b.buf) {
		nextCap := cap(b.buf) * 2
		if nextCap < len(b.buf)+len(s) {
			nextCap = len(b.buf) + len(s)
		}
		if nextCap > b.max {
			nextCap = b.max
		}
		nb := make([]byte, len(b.buf), nextCap)
		copy(nb, b.buf)
		b.buf = nb
	}
	b.buf = append(b.buf, s...)
}

func (b *boundedTailBuffer) WriteByte(c byte) error {
	b.total++
	if b.max <= 0 {
		return nil
	}
	if len(b.buf) >= b.max {
		copy(b.buf, b.buf[1:])
		b.buf[len(b.buf)-1] = c
		return nil
	}
	b.buf = append(b.buf, c)
	return nil
}

func (b *boundedTailBuffer) String() string {
	return string(b.buf)
}

func (b *boundedTailBuffer) TotalBytes() int64 {
	return b.total
}
