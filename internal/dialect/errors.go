package dialect

import (
	"encoding/json/v2"
	"net/http"
)

// envelope is an error as a client of the dialect expects it.
func envelope(dialect string, e Error) []byte {
	type inner struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code,omitzero"`
	}

	var body any = struct {
		Error inner `json:"error"`
	}{inner{e.Message, e.Type, e.Code}}

	if dialect == Messages {
		body = struct {
			Type  string `json:"type"`
			Error inner  `json:"error"`
		}{"error", inner{Message: e.Message, Type: e.Type}}
	}

	out, _ := json.Marshal(body)

	return out
}

// WriteError answers a request with an error in the dialect of the endpoint called.
func WriteError(w http.ResponseWriter, dialect string, status int, e Error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(append(envelope(dialect, e), '\n'))
}

// StreamError is the event that reports a failure inside a stream already under way.
func StreamError(dialect string, e Error) []byte {
	switch dialect {
	case Messages:
		return []byte("event: error\ndata: " + string(envelope(dialect, e)) + "\n\n")

	case Responses:
		data, _ := json.Marshal(struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}{"error", e.Type, e.Message})

		return []byte("event: error\ndata: " + string(data) + "\n\n")
	}

	return []byte("data: " + string(envelope(dialect, e)) + "\n\n")
}
