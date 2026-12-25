package upstream

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
)

// codexItem is what codex app-server says of a thread's turn: an item begun, a delta of
// one, the tokens used, the turn ended.
type codexItem struct {
	Turn   string `json:"turnId"`
	ItemID string `json:"itemId"`
	Delta  string `json:"delta"`
	Item   struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Phase string `json:"phase"`
	} `json:"item"`
	Usage struct {
		Last struct {
			Input     int `json:"inputTokens"`
			Cached    int `json:"cachedInputTokens"`
			Output    int `json:"outputTokens"`
			Reasoning int `json:"reasoningOutputTokens"`
		} `json:"last"`
	} `json:"tokenUsage"`
	Ended struct {
		Status string `json:"status"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"turn"`
}

// thread asks codex app-server, in a thread of its own. Unlike codex exec it hands the
// answer over as it is written.
func (p *Local) thread(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	g, err := p.agent(cr)
	if err != nil {
		return err
	}
	defer g.release()

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}

	place := map[string]any{
		"model": a.Model, "cwd": dir, "approvalPolicy": "never", "sandbox": codexSandbox(cr),
		"ephemeral": true,
	}
	if err := g.call(ctx, "thread/start", place, &started); err != nil {
		return err
	}

	id := started.Thread.ID
	defer g.tell("thread/unsubscribe", map[string]string{"threadId": id})

	stop := func(turn string) {
		g.notify("turn/interrupt", map[string]string{"threadId": id, "turnId": turn})
	}

	var (
		found  = callsIn(a.Request)
		phases = map[string]string{} // of the messages begun, by item
		spoke  bool                  // a message of the answer has begun already
		own    string                // the tool of its own codex reached for
		used   dialect.Usage
		ended  = make(chan codexItem, 1)
	)

	say := func(text string) {
		for _, e := range found.text(text) {
			emit(e)
		}
	}

	g.listen(id, func(m rpc) {
		var c codexItem
		_ = json.Unmarshal(m.Params, &c)

		switch m.Method {
		case "item/started":
			switch c.Item.Type {
			case "agentMessage":
				phases[c.Item.ID] = c.Item.Phase

				if c.Item.Phase != "commentary" && spoke {
					say("\n\n")
				}

				spoke = spoke || c.Item.Phase != "commentary"
			case "userMessage", "reasoning":
			default:
				if !cr.Tools {
					own = c.Item.Type
					go stop(c.Turn)
				}
			}

		case "item/agentMessage/delta":
			if phases[c.ItemID] == "commentary" {
				emit(dialect.Event{Kind: "thinking", Text: c.Delta})
				return
			}

			say(c.Delta)

		case "item/reasoning/textDelta", "item/reasoning/summaryTextDelta":
			emit(dialect.Event{Kind: "thinking", Text: c.Delta})

		case "thread/tokenUsage/updated":
			u := c.Usage.Last
			used = dialect.Usage{
				Input: u.Input - u.Cached, CacheRead: u.Cached, Output: u.Output, Reasoning: u.Reasoning,
			}

		case "turn/completed":
			ended <- c
		}
	}, a.Heard)
	defer g.unlisten(id)

	f := flatten(a.Request, cr.Tools, false)

	images, err := f.shown("codex", true, true)
	if err != nil {
		return err
	}

	io.WriteString(a.Told, f.prompt)

	input := []any{map[string]any{"type": "text", "text": f.prompt, "text_elements": []any{}}}
	for _, m := range images {
		url := m.URL
		if m.Data != "" {
			url = fmt.Sprintf("data:%s;base64,%s", m.MIME, m.Data)
		}

		input = append(input, map[string]string{"type": "image", "url": url})
	}

	var turn struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}

	asked := map[string]any{"threadId": id, "input": input}
	if a.Effort != "" {
		asked["effort"] = a.Effort
	}

	if err := g.call(ctx, "turn/start", asked, &turn); err != nil {
		return err
	}

	var done codexItem

	select {
	case done = <-ended:
	case <-ctx.Done():
		stop(turn.Turn.ID)
		return ctx.Err()
	case <-g.gone:
		return errGone
	}

	switch t := done.Ended; {
	case own != "":
		return fmt.Errorf("%s reached for a tool of its own, %s, and was stopped", cr.Name, own)
	case t.Error != nil:
		return errors.New(t.Error.Message)
	case t.Status != "completed":
		return fmt.Errorf("%s ended its turn %s", cr.Name, t.Status)
	}

	emit(dialect.Event{Kind: "usage", Usage: &used})

	for _, e := range found.end("end") {
		emit(e)
	}

	return nil
}

// codex is a credential's codex app-server. One that runs codex exec gets an app-server beside
// it, of the same home and login.
func (p *Local) codex(cr *config.Credential) (*agent, error) {
	if cr.Method != "acp" {
		cr = beside(cr, "app-server")
	}

	return p.agent(cr)
}

// beside is a credential whose CLI is asked as the agent that a command of it starts.
func beside(cr *config.Credential, command string) *config.Credential {
	agent := *cr
	agent.Method, agent.Command = "acp", cr.Command+" "+command

	return &agent
}

// CodexLimits is what codex says of its account's limits, as it is.
func (p *Local) CodexLimits(ctx context.Context, cr *config.Credential) ([]byte, error) {
	g, err := p.codex(cr)
	if err != nil {
		return nil, err
	}
	defer g.release()

	var said jsontext.Value
	err = g.call(ctx, "account/rateLimits/read", nil, &said)

	return said, err
}

// codexModels is what codex lists, each with the efforts it takes that
// gyrouter knows by name.
func (p *Local) codexModels(ctx context.Context, cr *config.Credential) ([]Listed, error) {
	g, err := p.codex(cr)
	if err != nil {
		return nil, err
	}
	defer g.release()

	var list struct {
		Data []struct {
			ID      string `json:"model"`
			Name    string `json:"displayName"`
			Hidden  bool   `json:"hidden"`
			Efforts []struct {
				Level string `json:"reasoningEffort"`
			} `json:"supportedReasoningEfforts"`
		} `json:"data"`
	}

	if err := g.call(ctx, "model/list", map[string]any{}, &list); err != nil {
		return nil, err
	}

	var models []Listed

	for _, m := range list.Data {
		if m.Hidden {
			continue
		}

		l := Listed{ID: m.ID, Name: m.Name}
		for _, e := range m.Efforts {
			if slices.Contains(effort.Levels, e.Level) {
				l.Efforts = append(l.Efforts, e.Level)
			}
		}

		models = append(models, l)
	}

	return models, nil
}
