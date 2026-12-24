package upstream

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// script runs the credential's command once for one answer. The command reads the request
// on its stdin as a chat completions body, and prints the answer: lines that begin with
// data: are a chat stream, JSON may be a whole chat completion, and anything else is the
// answer's text as it comes.
func (p *Local) script(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	body, err := dialect.For(dialect.Chat).Render(a.Request, dialect.Options{Model: a.Model})
	if err != nil {
		return Unfit(err.Error())
	}

	if a.Effort != "" {
		o, _ := shallow.Parse(body)
		o.SetValue("reasoning_effort", a.Effort)
		body = o.Bytes()
	}

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	cmd, err := p.command(ctx, cr, dir, []string{"sh", "-c", cr.Command})
	if err != nil {
		return err
	}

	var said, printed tail

	a.Told.Write(body)
	cmd.Stdin, cmd.Stderr = bytes.NewReader(body), &said

	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	defer reap(cmd)

	var (
		lines   = bufio.NewReaderSize(io.TeeReader(out, io.MultiWriter(a.Heard, &printed)), 64<<10)
		chat    = dialect.For(dialect.Chat).Reader()
		begun   = false // it has printed something, which settles what the rest is
		streams = false
		stopped = false
		isJSON  = false
		held    []byte // JSON, until all of it is there to be read
	)

	for {
		line, err := lines.ReadBytes('\n')

		if !begun && len(bytes.TrimSpace(line)) > 0 {
			begun, streams = true, isStream(line)
			isJSON = bytes.HasPrefix(line, []byte("{"))
		}

		data, ok := bytes.CutPrefix(line, []byte("data:"))

		switch {
		case streams && ok:
			for _, e := range chat.Read(dialect.Frame{Data: bytes.TrimSpace(data)}) {
				if e.Kind != "start" {
					emit(e)
				}

				stopped = stopped || e.Kind == "stop" || e.Kind == "error"
			}
		case isJSON:
			held = append(held, line...)
		case !streams && len(line) > 0:
			emit(dialect.Event{Kind: "text", Text: string(line)})
		}

		if err != nil {
			break
		}
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if events, _ := completion(held); len(events) > 0 && events[0].Kind == "error" {
			emit(events[0])
			return nil
		}

		if begun && !streams && said.isEmpty() {
			return errors.New(lastWords(string(printed.kept)))
		}

		return errors.New(said.failure(cr.Name, err))
	}

	// A pipe ends as its last command does, whatever became of the first.
	if !begun {
		return errors.New(cmp.Or(strings.TrimSpace(string(said.kept)), cr.Name+" printed nothing"))
	}

	if isJSON {
		events, err := completion(held)
		if err != nil {
			return err
		}

		for _, e := range events {
			emit(e)
			stopped = stopped || e.Kind == "stop" || e.Kind == "error"
		}
	}

	switch {
	case streams && !stopped:
		return errors.New(cr.Name + "'s stream stopped short") // a cut-off call must not look whole
	case !stopped:
		emit(dialect.Event{Kind: "stop", Stop: "end"})
	}

	return nil
}

// completion reads JSON that a script printed: a chat completion, an error in its place, or
// an answer that is JSON itself.
func completion(body []byte) ([]dialect.Event, error) {
	var got struct {
		Choices []struct {
			Message jsontext.Value `json:"message"`
		} `json:"choices"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}

	err := json.Unmarshal(body, &got)

	switch {
	case err == nil && got.Error.Message != "":
		return []dialect.Event{{Kind: "error", Err: dialect.ParseError(body)}}, nil
	case err == nil && len(got.Choices) > 0 && got.Choices[0].Message != nil:
		events, err := dialect.For(dialect.Chat).Decode(body)
		if err != nil {
			return nil, err
		}

		return events[1:], nil // the start has been told
	}

	return []dialect.Event{{Kind: "text", Text: string(body)}}, nil
}

// isStream tells by its first line whether a script prints a chat stream: a comment, as
// OpenRouter opens with, or data that is JSON. An answer may well have data: in it further on.
func isStream(line []byte) bool {
	data, ok := bytes.CutPrefix(line, []byte("data:"))

	isJSON := ok && bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))

	return isJSON || bytes.HasPrefix(line, []byte(": "))
}
