package store

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Bodies are the four payloads of a request: what the client sent, what went upstream on
// the last attempt, what came back, and what the client got. Streams are kept as they
// were received, so a translation can be reproduced from the log alone.
type Bodies struct {
	Request  []byte `json:"request"`
	Sent     []byte `json:"sent"`
	Received []byte `json:"received"`
	Response []byte `json:"response"`
}

// Bodies returns what was kept of a request, or nil when nothing was or is any more.
func (s *Store) Bodies(id int64) (*Bodies, error) {
	var b Bodies

	err := s.r.QueryRow(`SELECT request, sent, received, response FROM bodies WHERE id = ?`, id).
		Scan(&b.Request, &b.Sent, &b.Received, &b.Response)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}

	return &b, err
}

// half is how much of a body is kept from each end.
const half = 32 << 10

// Clip keeps the head and the tail of what is written to it, and counts what went by in
// between. The zero value is ready.
type Clip struct {
	head, tail []byte
	n          int
}

func (c *Clip) Write(p []byte) (int, error) {
	c.n += len(p)

	take := min(half-len(c.head), len(p))
	c.head = append(c.head, p[:take]...)

	c.tail = append(c.tail, p[take:]...)
	if len(c.tail) > 2*half {
		c.tail = append(c.tail[:0], c.tail[len(c.tail)-half:]...)
	}

	return len(p), nil
}

// Bytes is what was kept, with a line where the middle was saying how much it held.
func (c *Clip) Bytes() []byte {
	tail := c.tail[max(0, len(c.tail)-half):]

	cut := c.n - len(c.head) - len(tail)
	if cut == 0 {
		return slices.Concat(c.head, tail)
	}

	return slices.Concat(c.head, fmt.Appendf(nil, "\n… %d bytes …\n", cut), tail)
}

// A client's token for an MCP server travels inside the body.
var token = regexp.MustCompile(`(?i)("(?:authorization(?:_token)?|x-api-key)"\s*:\s*")[^"]*`)

// tidy is a body made fit to keep: media replaced by its length, tokens masked, and the
// whole clipped.
func tidy(b []byte) []byte {
	b = token.ReplaceAll(withoutMedia(b), []byte("${1}…"))

	var c Clip
	c.Write(b)

	return c.Bytes()
}

var base64 = func() (is [256]bool) {
	for _, c := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=_-" {
		is[c] = true
	}

	return is
}()

// withoutMedia replaces every long run of base64 by a note of its length: an image is of
// no use in a log.
func withoutMedia(b []byte) []byte {
	const long = 512

	var out []byte
	kept, start := 0, 0

	for i := 0; i <= len(b); i++ {
		if i < len(b) && base64[b[i]] {
			continue
		}

		if i-start >= long {
			out = append(out, b[kept:start]...)
			out = fmt.Appendf(out, "<%d bytes of base64>", i-start)
			kept = i
		}

		start = i + 1
	}

	if kept == 0 {
		return b
	}

	return append(out, b[kept:]...)
}
