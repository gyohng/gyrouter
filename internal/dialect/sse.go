package dialect

import (
	"bufio"
	"bytes"
	"io"
)

// Frame is one server-sent event: the bytes it arrived in, and what they say.
type Frame struct {
	Raw  []byte // the whole event, its closing blank line included
	Name string // the event: field
	Data []byte // the data: lines, joined by newlines
}

// Scanner reads a stream one event at a time. An event is the unit: a line is never
// handed on half-read.
type Scanner struct {
	r *bufio.Reader
}

func NewScanner(r io.Reader) *Scanner {
	return &Scanner{r: bufio.NewReaderSize(r, 32<<10)}
}

// Buffered reports whether more of the stream has already arrived. When it has not, what
// was written so far should be flushed to the client.
func (s *Scanner) Buffered() bool { return s.r.Buffered() > 0 }

// Next returns the next event, and io.EOF after the last one.
func (s *Scanner) Next() (Frame, error) {
	var f Frame

	for {
		line, err := s.r.ReadBytes('\n')
		f.Raw = append(f.Raw, line...)

		text := bytes.TrimRight(line, "\r\n")
		if len(text) == 0 && err == nil {
			if len(f.Raw) == len(line) {
				f.Raw = f.Raw[:0] // a blank line between events
				continue
			}

			return f, nil
		}

		field, value, _ := bytes.Cut(text, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))

		switch string(field) {
		case "event":
			f.Name = string(value)
		case "data":
			if f.Data != nil {
				f.Data = append(f.Data, '\n')
			}

			f.Data = append(f.Data, value...)
		}

		if err != nil {
			if err != io.EOF || len(f.Raw) == 0 {
				return Frame{}, err
			}

			// Some streams end after their last event without the blank line that closes
			// it, or without any newline. A client would discard the event, so close it.
			if len(line) > 0 {
				f.Raw = append(f.Raw, '\n')
			}

			return Frame{Raw: append(f.Raw, '\n'), Name: f.Name, Data: f.Data}, nil
		}
	}
}
