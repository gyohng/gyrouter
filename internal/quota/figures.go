package quota

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
)

// Figure is a number in an answer, and where it is there: data.balances.0.total.
type Figure struct {
	Path  string  `json:"path"`
	Value float64 `json:"value"`
}

// Figures is every number that an address, or a path on the credential's host, answers with:
// what a tracker of the url kind can be told to show.
func Figures(ctx context.Context, cr *config.Credential, address string) ([]Figure, error) {
	return fetch(ctx, cr, address, figures)
}

// figures finds them in order. Money is often written as a string.
func figures(body []byte) ([]Figure, error) {
	var found []Figure

	dec := jsontext.NewDecoder(bytes.NewReader(body))

	for {
		tok, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("the answer is not JSON")
		}

		kind, n := dec.StackIndex(dec.StackDepth())
		isName := kind == '{' && n%2 == 1

		if isName || tok.Kind() != '0' && tok.Kind() != '"' {
			continue
		}

		if v, err := strconv.ParseFloat(tok.String(), 64); err == nil {
			path := strings.ReplaceAll(strings.TrimPrefix(string(dec.StackPointer()), "/"), "/", ".")
			found = append(found, Figure{path, v})
		}
	}

	if len(found) == 0 {
		return nil, errors.New("the answer has no numbers in it")
	}

	return found, nil
}

// picked reads the figures that a tracker of the url kind names.
func picked(t config.Tracker, body []byte) (Reading, error) {
	all, err := figures(body)
	if err != nil {
		return Reading{}, err
	}

	at := map[string]float64{}
	for _, f := range all {
		at[f.Path] = f.Value
	}

	for _, path := range []string{t.Left, t.Used, t.Limit} {
		if _, ok := at[path]; !ok && path != "" {
			return Reading{}, fmt.Errorf("the answer has no number at %s", path)
		}
	}

	var r Reading

	left, used := at[t.Left], at[t.Used]
	q := Quota{Name: "Used", Amount: used, Limit: at[t.Limit], Unit: cmp.Or(t.Unit, "USD")}

	switch {
	case t.Used == "" && t.Limit == "":
		q.Name, q.Amount = "Balance", left
	case t.Used == "":
		q.Amount = q.Limit - left
	case t.Limit == "" && t.Left != "":
		q.Limit = used + left
	}

	if t.Left != "" && left <= 0 {
		r.Refused = tooLittle
	}

	r.Quotas = []Quota{q}

	return r, nil
}
