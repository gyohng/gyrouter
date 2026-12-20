package dialect

import (
	"io"
	"strings"
	"testing"
)

func TestScanner(t *testing.T) {
	stream := "event: message_start\ndata: {\"a\":1}\n\n" +
		": keepalive\n\n" +
		"\n" +
		"data: one\r\ndata: two\r\n\r\n" +
		"data:{\"tight\":true}\n\n" +
		"data: [DONE]"

	want := []Frame{
		{Name: "message_start", Data: []byte(`{"a":1}`)},
		{},
		{Data: []byte("one\ntwo")},
		{Data: []byte(`{"tight":true}`)},
		{Data: []byte("[DONE]")},
	}

	s := NewScanner(strings.NewReader(stream))
	var raw strings.Builder

	for i, w := range want {
		f, err := s.Next()
		if err != nil {
			t.Fatalf("event %d: %v", i, err)
		}

		if f.Name != w.Name || string(f.Data) != string(w.Data) {
			t.Errorf("event %d: got %q %q, want %q %q", i, f.Name, f.Data, w.Name, w.Data)
		}

		raw.Write(f.Raw)
	}

	if _, err := s.Next(); err != io.EOF {
		t.Errorf("after the last event: %v, want EOF", err)
	}

	// A blank line that stood between two events is not passed on, and the last event is
	// closed; everything else is the upstream's bytes.
	if got, want := raw.String(), strings.Replace(stream, "\n\n\n", "\n\n", 1)+"\n\n"; got != want {
		t.Errorf("raw bytes differ:\n got %q\nwant %q", got, want)
	}
}
