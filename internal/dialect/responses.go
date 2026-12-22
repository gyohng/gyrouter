package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// responsesCodec is OpenAI Responses.
type responsesCodec struct{}

type responsesBody struct {
	Model             string          `json:"model"`
	Instructions      string          `json:"instructions,omitzero"`
	Input             []responsesItem `json:"input"`
	Tools             []responsesTool `json:"tools,omitempty"`
	ToolChoice        any             `json:"tool_choice,omitzero"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitzero"`
	MaxOutputTokens   int             `json:"max_output_tokens,omitzero"`
	Temperature       *float64        `json:"temperature,omitzero"`
	TopP              *float64        `json:"top_p,omitzero"`
	Stream            bool            `json:"stream,omitzero"`
	Store             bool            `json:"store"`
	Text              *responsesText  `json:"text,omitzero"`
	PromptCacheKey    string          `json:"prompt_cache_key,omitzero"`
	CacheRetention    string          `json:"prompt_cache_retention,omitzero"`
	CacheOptions      jsontext.Value  `json:"prompt_cache_options,omitzero"`
	User              string          `json:"user,omitzero"`
}

// responsesItem is an input or output item of any type; each type uses its own few fields.
type responsesItem struct {
	Type   string `json:"type,omitzero"` // message when there is a role and no type
	ID     string `json:"id,omitzero"`
	Status string `json:"status,omitzero"`

	Role    string         `json:"role,omitzero"`
	Content jsontext.Value `json:"content,omitzero"` // text or parts
	Text    jsontext.Value `json:"text,omitzero"`    // configuration_update

	CallID    string         `json:"call_id,omitzero"`
	Name      string         `json:"name,omitzero"`
	Namespace string         `json:"namespace,omitzero"` // of the tool called
	Arguments jsontext.Value `json:"arguments,omitzero"` // a string, but for tool_search_call
	Input     *string        `json:"input,omitzero"`     // custom_tool_call
	Output    jsontext.Value `json:"output,omitzero"`    // text or parts

	Summary          *[]responsesPart `json:"summary,omitzero"` // reasoning
	EncryptedContent string           `json:"encrypted_content,omitzero"`

	Tools []responsesTool `json:"tools,omitempty"` // added along the conversation
}

type responsesPart struct {
	Type       string     `json:"type"`
	Text       string     `json:"text,omitzero"`
	Refusal    string     `json:"refusal,omitzero"`
	ImageURL   string     `json:"image_url,omitzero"`
	Detail     string     `json:"detail,omitzero"`
	FileData   string     `json:"file_data,omitzero"`
	FileURL    string     `json:"file_url,omitzero"`
	FileID     string     `json:"file_id,omitzero"`
	Filename   string     `json:"filename,omitzero"`
	InputAudio *chatAudio `json:"input_audio,omitzero"`
}

type responsesTool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name,omitzero"`
	Description string         `json:"description,omitzero"`
	Parameters  jsontext.Value `json:"parameters,omitzero"`
	Strict      *bool          `json:"strict,omitzero"`

	Tools []responsesTool `json:"tools,omitempty"` // of a namespace

	Format *struct {
		Syntax     string `json:"syntax"`
		Definition string `json:"definition"`
	} `json:"format,omitzero"` // of a custom tool's free text
}

type responsesText struct {
	Format *responsesFormat `json:"format,omitzero"`
}

type responsesFormat struct {
	Type   string         `json:"type"`
	Name   string         `json:"name,omitzero"`
	Schema jsontext.Value `json:"schema,omitzero"`
	Strict *bool          `json:"strict,omitzero"`
}

func (responsesCodec) Parse(body []byte) (*Request, error) {
	o, err := shallow.Parse(body)
	if err != nil {
		return nil, errors.New("the body has to be a JSON object")
	}

	stored := o.Text("previous_response_id") != "" ||
		o.Has("conversation") && o.Get("conversation").Kind() != 'n'
	if stored {
		return nil, errors.New("the request continues a conversation the upstream stored, " +
			"and this model's upstream stores none: send the conversation itself")
	}

	r := &Request{From: Responses}

	var (
		input, choice jsontext.Value
		instructions  string
		tools         []responsesTool
		format        responsesText
	)

	take(o, "model", &r.Model)
	take(o, "max_output_tokens", &r.MaxTokens)
	take(o, "temperature", &r.Temperature)
	take(o, "top_p", &r.TopP)
	take(o, "stream", &r.Stream)
	take(o, "user", &r.User)
	take(o, "prompt_cache_key", &r.CacheKey)
	take(o, "prompt_cache_retention", &r.CacheFor)
	take(o, "prompt_cache_options", &r.CacheOptions)
	take(o, "parallel_tool_calls", &r.Parallel)

	if take(o, "instructions", &instructions) {
		r.System = []Block{text(instructions)}
	}

	take(o, "tools", &tools)
	r.declare("", tools)

	r.Effort = effort.Read(o) // before the input is taken: a change of level sits in it

	take(o, "input", &input)
	r.Extra = o

	if s := str(input); s != "" {
		r.Messages = []Message{{Role: "user", Blocks: []Block{text(s)}}}
	} else if err := r.items(input); err != nil {
		return nil, err
	}

	if take(o, "tool_choice", &choice) {
		var named struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		}

		switch {
		case r.allow(choice):
		case json.Unmarshal(choice, &named) == nil && named.Name != "":
			r.Choice = Choice{Mode: "tool", Name: spaced(named.Namespace, named.Name)}
		default:
			r.Choice = Choice{Mode: cmp.Or(str(choice), "auto")}
		}
	}

	_ = json.Unmarshal(o.Get("text"), &format)

	if f := format.Format; f != nil && f.Type != "text" {
		r.Format = &Format{Name: f.Name, Schema: f.Schema, Strict: f.Strict}
	}

	r.settle()

	return r, nil
}

// declare adds tools to the request's own. The ones in a namespace, as Codex gives those of
// an MCP server, are functions of a longer name elsewhere. A later one of a name replaces
// the earlier.
func (r *Request) declare(space string, tools []responsesTool) {
	for _, t := range tools {
		tool := Tool{
			Name: spaced(space, t.Name), Description: t.Description,
			Schema: t.Parameters, Strict: t.Strict,
		}

		if space != "" {
			tool.Space, tool.Own = space, t.Name
		}

		switch t.Type {
		case "function":
		case "custom":
			tool.Custom = true

			if f := t.Format; f != nil {
				tool.Description = grammar(tool.Description, f.Syntax, f.Definition)
			}
		case "namespace":
			r.declare(t.Name, t.Tools)
			continue
		default:
			r.Notes = append(r.Notes, "dropped the "+t.Type+" tool, which only its own API has")
			continue
		}

		r.offer(tool)
	}
}

var unnamed = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// spaced is the one name a tool of a namespace goes by where there are none.
func spaced(space, name string) string {
	if space == "" {
		return name
	}

	s := unnamed.ReplaceAllString(strings.TrimSuffix(space, "__")+"__"+name, "_")
	if len(s) > 64 {
		s = s[:47] + "_" + hashed(space+"\n"+name)
	}

	return s
}

// reformat puts a change of output format where the request set it at first, and leaves the
// verbosity beside it.
func reformat(o *shallow.Object, change jsontext.Value) {
	to, err := shallow.Parse(change)
	if err != nil || !to.Has("format") {
		return
	}

	setting, err := shallow.Parse(o.Get("text"))
	if err != nil {
		setting = to
	}

	setting.Set("format", to.Get("format"))
	o.Set("text", setting.Bytes())
}

// items reads a Responses input list into turns. Calls, results and reasoning are items
// of their own there; here they join the turn they belong to.
func (r *Request) items(input jsontext.Value) error {
	var items []responsesItem
	if err := json.Unmarshal(input, &items); err != nil {
		return errors.New("input has to be text or a list of items")
	}

	// turn returns the last turn if it has the role, or a new one.
	turn := func(role string) *Message {
		if n := len(r.Messages); n == 0 || r.Messages[n-1].Role != role {
			r.Messages = append(r.Messages, Message{Role: role})
		}

		return &r.Messages[len(r.Messages)-1]
	}

	for _, it := range items {
		switch cmp.Or(it.Type, "message") {
		case "message":
			blocks := responsesBlocks(it.Content)

			switch {
			case it.Role == "assistant":
				m := turn("assistant")
				m.Blocks = append(m.Blocks, blocks...)
			case it.Role == "user":
				r.Messages = append(r.Messages, Message{Role: "user", Blocks: blocks})
			case len(r.Messages) == 0:
				r.System = append(r.System, blocks...)
			default:
				r.Messages = append(r.Messages, Message{Role: "system", Blocks: blocks})
			}

		case "reasoning":
			b := Block{Kind: "thinking"}

			var parts []responsesPart
			_ = json.Unmarshal(it.Content, &parts)

			if it.Summary != nil {
				parts = append(*it.Summary, parts...)
			}

			for i, p := range parts {
				if i > 0 {
					b.Text += "\n\n"
				}

				b.Text += p.Text
			}

			switch signature, origin := unproof(it.EncryptedContent, Responses); {
			case origin == "redacted":
				b = Block{Kind: "redacted", Text: signature, Origin: Messages}
			case origin == Responses && signature != "":
				b.Signature, b.Origin = it.ID+":"+signature, origin
			default:
				b.Signature, b.Origin = signature, origin
			}

			m := turn("assistant")
			m.Blocks = append(m.Blocks, b)

		case "function_call", "custom_tool_call":
			args := jsontext.Value("{}")

			if it.Input != nil {
				args = raw(map[string]string{"input": *it.Input})
			} else if said := jsontext.Value(str(it.Arguments)); said.IsValid() {
				args = said
			}

			m := turn("assistant")
			call := &Call{ID: it.CallID, Name: spaced(it.Namespace, it.Name), Args: args}
			m.Blocks = append(m.Blocks, Block{Kind: "call", Call: call})

		case "function_call_output", "custom_tool_call_output":
			result := Block{Kind: "result"}
			result.Result = &Result{ID: it.CallID, Blocks: responsesBlocks(it.Output)}

			if n := len(r.Messages); n > 0 && r.Messages[n-1].isResults() {
				r.Messages[n-1].Blocks = append(r.Messages[n-1].Blocks, result)
			} else {
				r.Messages = append(r.Messages, Message{Role: "user", Blocks: []Block{result}})
			}

		case "tool_search_output", "additional_tools":
			r.declare("", it.Tools)

		case "configuration_update": // its change of effort is read with the rest of effort
			reformat(r.Extra, it.Text)

		case "item_reference":
			return errors.New("the request refers to items the upstream stored, " +
				"and this model's upstream stores none: send the items themselves")

		case "compaction", "compaction_summary":
			return errors.New("the conversation was compacted into an item only OpenAI can read, " +
				"and this model's upstream speaks another API")

		case "compaction_trigger":
			return errors.New("only OpenAI can compact a conversation this way, " +
				"and this model's upstream speaks another API")

		default:
			r.Notes = append(r.Notes, "dropped a "+it.Type+" item, which only its own API has")
		}
	}

	return nil
}

// responsesBlocks reads content: a string, or a list of parts.
func responsesBlocks(content jsontext.Value) []Block {
	if s := str(content); s != "" {
		return []Block{text(s)}
	}

	var parts []responsesPart
	_ = json.Unmarshal(content, &parts)

	var blocks []Block

	for _, p := range parts {
		switch p.Type {
		case "input_text", "output_text", "text", "summary_text":
			blocks = append(blocks, text(p.Text))
		case "refusal":
			blocks = append(blocks, text(p.Refusal))
		case "input_image":
			m := mediaFrom(p.ImageURL)
			m.Detail = p.Detail

			if m.FileID = p.FileID; m.FileID != "" {
				m.Vendor = "OpenAI"
			}

			blocks = append(blocks, Block{Kind: "image", Media: m})
		case "input_file":
			m := fileMedia(p.FileData, p.Filename, p.FileID)
			if p.FileData == "" {
				m.URL = p.FileURL
			}

			blocks = append(blocks, Block{Kind: "file", Media: m})
		case "input_audio":
			if a := p.InputAudio; a != nil {
				m := &Media{MIME: "audio/" + a.Format, Data: a.Data}
				blocks = append(blocks, Block{Kind: "audio", Media: m})
			}
		}
	}

	return blocks
}

func (responsesCodec) Render(r *Request, o Options) ([]byte, error) {
	if r.Several() {
		return nil, errSeveral
	}

	if len(r.Stop) > 0 {
		return nil, errors.New("the Responses API takes no stop sequences")
	}

	if err := r.foreign("OpenAI"); err != nil {
		return nil, err
	}

	// OpenAI takes no cap under 16 here, and Claude Code asks for a single token as a probe.
	most := r.MaxTokens
	if most > 0 {
		most = max(most, 16)
	}

	body := responsesBody{
		Model:             o.Model,
		ParallelToolCalls: r.Parallel,
		MaxOutputTokens:   most,
		Temperature:       r.Temperature,
		TopP:              r.TopP,
		Stream:            r.Stream,
		PromptCacheKey:    cacheKey(r, o),
		CacheRetention:    r.CacheFor,
		CacheOptions:      r.CacheOptions,
		User:              r.User,
		Input:             []responsesItem{},
	}

	body.Instructions, _ = plain(r.System)

	for _, t := range r.Tools {
		body.Tools = append(body.Tools, responsesTool{
			Type: "function", Name: t.Name, Description: t.Description,
			Parameters: t.Parameters(), Strict: t.Strict,
		})
	}

	switch r.Choice.Mode {
	case "":
	case "tool":
		body.ToolChoice = jsontext.Value(fmt.Sprintf(`{"type":"function","name":%s}`, raw(r.Choice.Name)))
	default:
		body.ToolChoice = r.Choice.Mode
	}

	if f := r.Format; f != nil {
		body.Text = &responsesText{Format: &responsesFormat{Type: "json_object"}}

		if f.Schema != nil {
			body.Text.Format = &responsesFormat{
				Type: "json_schema", Name: cmp.Or(f.Name, "answer"), Schema: f.Schema, Strict: f.Strict,
			}
		}
	}

	for _, m := range r.Messages {
		items, err := responsesItems(m)
		if err != nil {
			return nil, err
		}

		body.Input = append(body.Input, items...)
	}

	return withExtra(raw(body), r, Responses), nil
}

// responsesItems is one turn as input items: results first, then what was said, with
// calls and reasoning as items of their own.
func responsesItems(m Message) ([]responsesItem, error) {
	var (
		items []responsesItem
		parts []responsesPart
	)

	kind := "input_text"
	if m.Role == "assistant" {
		kind = "output_text"
	}

	// said closes the message being gathered, so that items keep their order around it.
	said := func() {
		if len(parts) > 0 {
			items = append(items, responsesItem{Type: "message", Role: m.Role, Content: raw(parts)})
			parts = nil
		}
	}

	for _, b := range foremost(m.Spoken()) {
		switch b.Kind {
		case "text":
			if b.Text != "" {
				parts = append(parts, responsesPart{Type: kind, Text: b.Text})
			}

		case "image":
			parts = append(parts, responsesPart{
				Type: "input_image", ImageURL: b.Media.dataURL(), Detail: b.Media.Detail,
				FileID: b.Media.FileID,
			})

		case "file":
			p := responsesPart{
				Type: "input_file", Filename: b.Media.filename(), FileData: b.Media.dataURL(),
			}
			if b.Media.Data == "" {
				p.FileData, p.FileURL, p.FileID = "", b.Media.URL, b.Media.FileID
			}

			parts = append(parts, p)

		case "audio":
			_, format, _ := strings.Cut(b.Media.MIME, "/")
			parts = append(parts, responsesPart{
				Type: "input_audio", InputAudio: &chatAudio{b.Media.Data, audioFormat(format)},
			})

		case "thinking":
			if b.Origin != Responses || b.Signature == "" {
				continue
			}

			said()

			id, encrypted, _ := strings.Cut(b.Signature, ":")
			summary := []responsesPart{}

			if b.Text != "" {
				summary = append(summary, responsesPart{Type: "summary_text", Text: b.Text})
			}

			items = append(items, responsesItem{
				Type: "reasoning", ID: id, Summary: &summary, EncryptedContent: encrypted,
			})

		case "redacted":

		case "call":
			said()

			items = append(items, responsesItem{
				Type: "function_call", CallID: plainID(b.Call.ID), Name: b.Call.Name,
				Arguments: raw(string(b.Call.Args)),
			})

		case "result":
			out := responsesItem{Type: "function_call_output", CallID: plainID(b.Result.ID)}

			if only, ok := plain(b.Result.Said()); ok {
				out.Output = raw(only)
			} else {
				inner, err := responsesItems(Message{Role: "user", Blocks: b.Result.Said()})
				if err != nil {
					return nil, err
				}

				out.Output = inner[0].Content
			}

			items = append(items, out)

		default:
			return nil, fmt.Errorf("responses cannot carry %s", b.Kind)
		}
	}

	said()

	return items, nil
}

// foremost puts reasoning that ends a turn at its head. Its proof may have arrived last, as
// Azure's does, and OpenAI refuses reasoning with nothing after it.
func foremost(blocks []Block) []Block {
	n := len(blocks)
	for n > 0 && blocks[n-1].Kind == "thinking" && blocks[n-1].Origin == Responses {
		n--
	}

	return slices.Concat(blocks[n:], blocks[:n])
}
