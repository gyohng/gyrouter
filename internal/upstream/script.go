package upstream

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// script runs the credential's command once for one answer. The command reads the request
// on its stdin as a chat completions body, and prints the answer: lines that begin with
// data: are a chat stream, anything else is the answer's text as it comes.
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

	var said tail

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
		lines   = bufio.NewReaderSize(io.TeeReader(out, a.Heard), 64<<10)
		chat    = dialect.For(dialect.Chat).Reader()
		streams = false // it has printed a data: line, so the rest is a stream too
		stopped = false
	)

	for {
		line, err := lines.ReadBytes('\n')

		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			streams = true

			for _, e := range chat.Read(dialect.Frame{Data: bytes.TrimSpace(data)}) {
				if e.Kind != "start" {
					emit(e)
				}

				stopped = stopped || e.Kind == "stop" || e.Kind == "error"
			}
		} else if len(line) > 0 && !streams {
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

		return errors.New(said.failure(cr.Name, err))
	}

	switch {
	case streams && !stopped:
		return errors.New(cr.Name + "'s stream stopped short") // a cut-off call must not look whole
	case !stopped:
		emit(dialect.Event{Kind: "stop", Stop: "end"})
	}

	return nil
}
