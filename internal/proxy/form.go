package proxy

import (
	"bytes"
	"io"
	"mime/multipart"
	"strings"
)

// formModel reads the model field of a multipart form.
func formModel(body []byte, boundary string) string {
	r := multipart.NewReader(bytes.NewReader(body), boundary)

	for {
		part, err := r.NextRawPart()
		if err != nil {
			return ""
		}

		if part.FormName() == "model" {
			name, _ := io.ReadAll(io.LimitReader(part, 1024))

			return strings.TrimSpace(string(name))
		}
	}
}

// formWithModel copies a multipart form with its model field replaced.
func formWithModel(body []byte, boundary, model string) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(body) + len(model))

	r := multipart.NewReader(bytes.NewReader(body), boundary)

	w := multipart.NewWriter(&out)
	if err := w.SetBoundary(boundary); err != nil {
		return nil, err
	}

	for {
		part, err := r.NextRawPart()
		if err == io.EOF {
			break
		}

		if err != nil {
			return nil, err
		}

		to, err := w.CreatePart(part.Header)
		if err != nil {
			return nil, err
		}

		if part.FormName() == "model" {
			io.WriteString(to, model)
			continue
		}

		if _, err := io.Copy(to, part); err != nil {
			return nil, err
		}
	}

	if err := w.Close(); err != nil {
		return nil, err
	}

	return out.Bytes(), nil
}
