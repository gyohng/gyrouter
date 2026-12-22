package dialect

import (
	"encoding/json/v2"
	"net/http"
)

// envelope is an error as a client of the dialect expects it.
func envelope(dialect string, e Error) []byte {
	type details struct {
		Code string `json:"error_code"`
	}

	type inner struct {
		Message string   `json:"message"`
		Type    string   `json:"type"`
		Code    string   `json:"code,omitzero"`
		Details *details `json:"details,omitzero"`
	}

	var body any = struct {
		Error inner `json:"error"`
	}{inner{Message: e.Message, Type: e.Type, Code: e.Code}}

	if dialect == Messages {
		of := inner{Message: e.Message, Type: e.Type}
		if e.Code != "" {
			of.Details = &details{e.Code}
		}

		body = struct {
			Type  string `json:"type"`
			Error inner  `json:"error"`
		}{"error", of}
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
		return sse("error", envelope(dialect, e))

	case Responses:
		return sse("error", raw(struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}{"error", e.Type, e.Message}))
	}

	return sse("", envelope(dialect, e))
}
