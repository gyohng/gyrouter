package dialect

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash/fnv"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// Request is a generation request in no dialect's terms. A client's body is parsed into
// it, and it is rendered into the body an upstream of another dialect takes.
type Request struct {
	Model    string
	System   []Block   // system, developer, instructions — in order
	Messages []Message // user and assistant turns; system when it comes mid-conversation
	Tools    []Tool
	Choice   Choice
	Parallel *bool // may the model call several tools at once

	MaxTokens   int
	Temperature *float64
	TopP        *float64
	TopK        *int
	Stop        []string
	Stream      bool
	WantsUsage  bool // a chat client asked for the usage chunk
	Format      *Format

	Effort   effort.Intent // how much thinking the client asked for, and how it spelled it
	CacheKey string        // the client's own prompt_cache_key
	User     string        // chat and responses name the end user alike; it stays between them

	// How long OpenAI keeps the cache, as the client wrote it. This too stays between the two.
	CacheFor     string
	CacheOptions jsontext.Value

	From  string          // the dialect it was parsed from
	Extra *shallow.Object // top-level fields with no name here; they go back only to From
	Notes []string        // what was left behind on the way, for the request's trace
}

type Message struct {
	Role   string // user | assistant | system
	Name   string // of who speaks, where several do; only chat has it
	Blocks []Block
}

// Spoken is the turn for a dialect with no names: a user's words begin with theirs.
func (m Message) Spoken() []Block {
	if m.Name == "" || m.Role != "user" {
		return m.Blocks
	}

	blocks := slices.Clone(m.Blocks)

	i := slices.IndexFunc(blocks, func(b Block) bool { return b.Kind == "text" })
	if i < 0 {
		return append(blocks, text(m.Name+":"))
	}

	blocks[i].Text = m.Name + ": " + blocks[i].Text

	return blocks
}

// Block is one piece of a turn. Tool results are blocks of a user turn, as in Anthropic's
// format, the richest of the three.
type Block struct {
	Kind string // text image audio video file thinking redacted call result

	Text   string // text, thinking; the opaque data of redacted
	Media  *Media
	Call   *Call
	Result *Result

	Signature string // the proof a vendor attaches to thinking
	Origin    string // the dialect that issued the proof, or Google; it is only good there
	Cache     string // "", "5m" or "1h": a cache breakpoint ends here
}

// Media is a link, or base64 data with its type.
type Media struct {
	URL    string
	MIME   string
	Data   string
	Name   string
	FileID string // a file uploaded to a vendor, which only its own APIs can open
	Vendor string // whose upload it is: OpenAI or Anthropic
	Detail string // how closely OpenAI is to look at an image
}

type Call struct {
	ID   string
	Name string
	Args jsontext.Value // a JSON object
}

type Result struct {
	ID      string
	Blocks  []Block
	IsError bool
}

// Said is what a tool returned, for a dialect with no flag for a failure: a failed call
// says so first.
func (r *Result) Said() []Block {
	if !r.IsError {
		return r.Blocks
	}

	return append([]Block{text("The tool call failed.")}, r.Blocks...)
}

type Tool struct {
	Name        string
	Description string
	Schema      jsontext.Value
	Strict      *bool
	Custom      bool // takes free text, not JSON; elsewhere it is a function of one string
	Cache       string

	Space, Own string // the Responses namespace it was declared in, and its name there

	withdrawn bool // by a later message, while the request is read
}

// offer adds a tool, in place of one that had its name.
func (r *Request) offer(tool Tool) {
	same := func(old Tool) bool { return old.Name == tool.Name }
	if i := slices.IndexFunc(r.Tools, same); i >= 0 {
		r.Tools[i] = tool
	} else {
		r.Tools = append(r.Tools, tool)
	}
}

// Choice is what the model may do about tools: "" for unsaid, auto, none, required, or
// tool with a name.
type Choice struct {
	Mode string
	Name string
}

// allow reads OpenAI's allowed_tools, a choice that narrows the tools to some of those
// declared. Other dialects have no such choice, so the rest are left out of the request.
func (r *Request) allow(choice jsontext.Value) bool {
	type tools struct {
		Mode  string `json:"mode"`
		Tools []struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
			Function  struct {
				Name string `json:"name"`
			} `json:"function"`
			Custom struct {
				Name string `json:"name"`
			} `json:"custom"`
		} `json:"tools"`
	}

	var c struct {
		Type string `json:"type"`
		tools
		Chat *tools `json:"allowed_tools"` // chat holds the same one level down
	}

	if json.Unmarshal(choice, &c) != nil || c.Type != "allowed_tools" {
		return false
	}

	only, allowed := cmp.Or(c.Chat, &c.tools), map[string]bool{}
	for _, t := range only.Tools {
		allowed[cmp.Or(spaced(t.Namespace, t.Name), t.Function.Name, t.Custom.Name)] = true
	}

	r.Tools = slices.DeleteFunc(r.Tools, func(t Tool) bool {
		return !allowed[t.Name] && (t.Space == "" || !allowed[t.Space])
	})
	if len(r.Tools) > 0 {
		r.Choice.Mode = only.Mode
	}

	return true
}

// Format asks for JSON output, to a schema when there is one.
type Format struct {
	Name   string
	Schema jsontext.Value
	Strict *bool
}

// Event is one step of an answer, whichever dialect it arrived in.
type Event struct {
	Kind string // start text thinking signature redacted call args stop usage error

	Text   string // text, thinking, args; the proof of signature; the data of redacted
	Index  int    // which tool call, for call and args
	Call   *Call  // call: its id and name
	Origin string // signature, redacted: the dialect that issued it, or Google
	Stop   string // stop: end length tool filter refusal
	Usage  *Usage
	Err    *Error

	ID, Model string // start
}

// Options is what rendering depends on besides the request.
type Options struct {
	Model     string // the upstream's name for the model
	Compat    config.Compat
	MaxOutput int    // the model's output cap, 0 when unknown
	Session   string // the conversation, for an endpoint that wants a cache key made of it
	Links     bool   // its Chat takes a file as a link too
}

// Codec is one dialect, both ways: toward a client that speaks it and toward an upstream
// that does.
type Codec interface {
	// Parse reads a client's body.
	Parse(body []byte) (*Request, error)
	// Render writes the body an upstream takes. It fails for what the dialect cannot carry.
	Render(r *Request, o Options) ([]byte, error)
	// Reader turns an upstream's stream into events.
	Reader() Reader
	// Decode turns an upstream's whole answer into events.
	Decode(body []byte) ([]Event, error)
	// Writer turns events into the stream a client reads.
	Writer(r *Request) Writer
	// Encode turns events into the whole answer a client reads.
	Encode(r *Request, events []Event) []byte
}

type Reader interface {
	Read(f Frame) []Event
}

type Writer interface {
	Write(e Event) []byte
	// Close ends the stream: closing events are due only once everything else is known.
	Close() []byte
}

// For returns the codec of a dialect.
func For(dialect string) Codec {
	switch dialect {
	case Messages:
		return messagesCodec{}
	case Responses:
		return responsesCodec{}
	case Completions:
		return completionsCodec{}
	}

	return chatCodec{}
}

// Test seams: answers carry an id and a time of their own.
var (
	now   = time.Now
	newID = func(prefix string) string { return prefix + strings.ToLower(rand.Text()[:24]) }
)

func text(s string) Block { return Block{Kind: "text", Text: s} }

// settle gives every tool call a result. A call left open — the user interrupted, the
// client dropped the turn — is refused by messages and confuses the rest, so the missing
// result is written in as an error.
func (r *Request) settle() {
	// A choice among no tools is refused, and the tools may all have been the vendor's own.
	if len(r.Tools) == 0 {
		r.Choice, r.Parallel = Choice{}, nil
	}

	for i := 0; i < len(r.Messages); i++ {
		if r.Messages[i].Role != "assistant" {
			continue
		}

		var next *Message
		if i+1 < len(r.Messages) && r.Messages[i+1].Role == "user" {
			next = &r.Messages[i+1]
		}

		var missing []Block

		for _, b := range r.Messages[i].Blocks {
			if b.Kind == "call" && !next.answers(b.Call.ID) {
				missing = append(missing, r.late(i+1, b.Call.ID))
			}
		}

		switch {
		case len(missing) == 0:
		case next == nil:
			r.Messages = slices.Insert(r.Messages, i+1, Message{Role: "user", Blocks: missing})
		default:
			after := 0
			for j, b := range next.Blocks {
				if b.Kind == "result" {
					after = j + 1
				}
			}

			next.Blocks = slices.Insert(next.Blocks, after, missing...)
		}
	}
}

// late takes a call's result out of the messages that follow, up to the next reply: Codex may
// record a notice of its own before it. One that never came is written in as an error.
func (r *Request) late(from int, id string) Block {
	isIt := func(b Block) bool { return b.Kind == "result" && b.Result.ID == id }

	for i := from; i < len(r.Messages) && r.Messages[i].Role != "assistant"; i++ {
		m := &r.Messages[i]

		at := slices.IndexFunc(m.Blocks, isIt)
		if at < 0 {
			continue
		}

		found := m.Blocks[at]
		if m.Blocks = slices.Delete(m.Blocks, at, at+1); len(m.Blocks) == 0 {
			r.Messages = slices.Delete(r.Messages, i, i+1)
		}

		return found
	}

	return Block{Kind: "result", Result: &Result{
		ID: id, Blocks: []Block{text("no result was given")}, IsError: true,
	}}
}

// errSeveral refuses a request for more than one answer, which only the pipe can carry.
var errSeveral = errors.New(
	"this model's upstream gives one answer, and the request asks for several")

// Several reports whether r asks for more than one answer.
func (r *Request) Several() bool {
	var n int

	return json.Unmarshal(r.Extra.Get("n"), &n) == nil && n > 1
}

// Tokens estimates the size of a request for an upstream that cannot count it: four
// characters a token, and a flat thousand for a picture or a file.
func (r *Request) Tokens() int {
	chars, media := 0, 0

	var count func(blocks []Block)
	count = func(blocks []Block) {
		for _, b := range blocks {
			chars += len(b.Text)

			switch {
			case b.Media != nil:
				media++
			case b.Call != nil:
				chars += len(b.Call.Name) + len(b.Call.Args)
			case b.Result != nil:
				count(b.Result.Blocks)
			}
		}
	}

	count(r.System)

	for _, m := range r.Messages {
		count(m.Blocks)
	}

	for _, t := range r.Tools {
		chars += len(t.Name) + len(t.Description) + len(t.Schema)
	}

	return chars/4 + media*1000
}

func (m *Message) answers(id string) bool {
	return m != nil && slices.ContainsFunc(m.Blocks, func(b Block) bool {
		return b.Kind == "result" && b.Result.ID == id
	})
}

// marked reports whether the client set a cache breakpoint anywhere.
func (r *Request) marked() bool {
	in := func(blocks []Block) bool {
		return slices.ContainsFunc(blocks, func(b Block) bool { return b.Cache != "" })
	}

	return in(r.System) ||
		slices.ContainsFunc(r.Tools, func(t Tool) bool { return t.Cache != "" }) ||
		slices.ContainsFunc(r.Messages, func(m Message) bool { return in(m.Blocks) })
}

// WithoutThinking is the request with the thinking of earlier turns left out, for an
// upstream that will not take it back: proofs are bound to the account that issued them.
func (r *Request) WithoutThinking() *Request {
	bare := *r
	bare.Messages = make([]Message, len(r.Messages))

	for i, m := range r.Messages {
		m.Blocks = slices.DeleteFunc(slices.Clone(m.Blocks),
			func(b Block) bool { return b.Kind == "thinking" || b.Kind == "redacted" })
		bare.Messages[i] = m
	}

	return &bare
}

// Worded is the request with each text file written out as its words, for a model that
// takes no files.
func (r *Request) Worded() *Request {
	worded := *r
	worded.Messages = make([]Message, len(r.Messages))

	for i, m := range r.Messages {
		m.Blocks = wordedBlocks(m.Blocks)
		worded.Messages[i] = m
	}

	return &worded
}

func wordedBlocks(blocks []Block) []Block {
	out := slices.Clone(blocks)

	for i, b := range out {
		if b.Result != nil {
			res := *b.Result
			res.Blocks = wordedBlocks(res.Blocks)
			out[i].Result = &res
		}

		if b.Kind != "file" {
			continue
		}

		if s, ok := b.Media.titled(); ok {
			out[i] = Block{Kind: "text", Text: s, Cache: b.Cache}
		}
	}

	return out
}

// Unthought reports whether the model's last turn called tools with none of Anthropic's
// own thinking before them. Anthropic takes such a turn back with its thinking, or does
// not think at all.
func (r *Request) Unthought() bool {
	for _, m := range slices.Backward(r.Messages) {
		if m.Role != "assistant" {
			continue
		}

		calls, thought := false, false

		for _, b := range m.Blocks {
			calls = calls || b.Kind == "call"
			thought = thought || b.Origin == Messages && (b.Kind == "redacted" || b.Signature != "")
		}

		return calls && !thought
	}

	return false
}

// Parameters is a tool's schema, which every dialect wants spelled out.
func (t Tool) Parameters() jsontext.Value {
	if t.Custom {
		return freeText
	}

	if t.Schema == nil {
		return noParameters
	}

	o, err := shallow.Parse(t.Schema)

	switch {
	case err != nil:
	case len(o.Keys()) == 0:
		return noParameters
	case o.Text("type") == "object" && !o.Has("properties"): // OpenAI refuses it so
		o.Set("properties", jsontext.Value(`{}`))
		return o.Bytes()
	}

	return t.Schema
}

var noParameters = jsontext.Value(`{"type":"object","properties":{}}`)

// freeText is the schema a tool that takes free text gets where tools take JSON.
var freeText = jsontext.Value(
	`{"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}`)

// grammar is a free-text tool's description with the grammar its input follows.
func grammar(description, syntax, definition string) string {
	if definition == "" {
		return description
	}

	return fmt.Sprintf("%s\n\nThe input follows this %s grammar:\n%s",
		description, syntax, definition)
}

// freeInput is the text a free-text tool was given, read from the arguments freeText asks.
func freeInput(args string) string {
	var a struct {
		Input string `json:"input"`
	}
	_ = json.Unmarshal([]byte(args), &a)

	return a.Input
}

// cacheKey is the client's own prompt_cache_key, or one made of the session for an
// endpoint known to take it.
func cacheKey(r *Request, o Options) string {
	if r.CacheKey != "" || !o.Compat.PromptCacheKey || o.Session == "" {
		return r.CacheKey
	}

	return CacheKey(o.Session)
}

// CacheKey is the prompt_cache_key made of a session, the same however it is asked.
func CacheKey(session string) string { return "gy-" + hashed(session) }

// plain joins the text of blocks, and reports whether they held anything else.
func plain(blocks []Block) (string, bool) {
	var b strings.Builder
	only := true

	for _, block := range blocks {
		if block.Kind != "text" {
			only = false
			continue
		}

		if b.Len() > 0 && block.Text != "" {
			b.WriteString("\n\n")
		}

		b.WriteString(block.Text)
	}

	return b.String(), only
}

// dataURL is how chat and responses carry inline media.
// attached is every block of r that carries media, those inside tool results among them.
func (r *Request) attached() []Block {
	var all []Block

	for _, m := range r.Messages {
		for _, b := range m.Blocks {
			blocks := []Block{b}
			if b.Kind == "result" {
				blocks = b.Result.Blocks
			}

			for _, b := range blocks {
				if b.Media != nil {
					all = append(all, b)
				}
			}
		}
	}

	return all
}

// foreign refuses a request that refers to a file uploaded to another vendor than the one
// a dialect is spoken to.
func (r *Request) foreign(vendor string) error {
	for _, b := range r.attached() {
		if m := b.Media; m.FileID != "" && m.Vendor != vendor {
			return fmt.Errorf("a file uploaded to %s by its file_id opens only there", m.Vendor)
		}
	}

	return nil
}

func (m *Media) dataURL() string {
	if m.Data == "" {
		return m.URL
	}

	return "data:" + m.MIME + ";base64," + m.Data
}

// mediaFrom reads a link that may be a data URL.
func mediaFrom(url string) *Media {
	rest, ok := strings.CutPrefix(url, "data:")
	if !ok {
		return &Media{URL: url}
	}

	mt, data, _ := strings.Cut(rest, ";base64,")
	mt, _, _ = strings.Cut(mt, ";") // a charset is no part of what the file is

	return &Media{MIME: mt, Data: data}
}

// isPDF goes by the type of data, and by the name at the end of a link.
func (m *Media) isPDF() bool {
	link, err := url.Parse(m.URL)

	return m.MIME == "application/pdf" || err == nil && strings.EqualFold(path.Ext(link.Path), ".pdf")
}

// Words is a file's contents where its type says they are text.
func (m *Media) Words() (string, bool) {
	if m == nil || !strings.HasPrefix(m.MIME, "text/") && m.MIME != "application/json" ||
		m.Data == "" {
		return "", false
	}

	b, err := base64.StdEncoding.DecodeString(m.Data)
	if err != nil {
		return "", false
	}

	// Excel saves its CSV in Windows-1252, or in UTF-16 behind a byte order mark.
	if !utf8.Valid(b) {
		read := unicode.BOMOverride(charmap.Windows1252.NewDecoder())
		b, _, err = transform.Bytes(read, b)
	}

	return string(b), err == nil
}

// titled is a text file's words headed by its name, as it is given where files are not.
func (m *Media) titled() (string, bool) {
	s, ok := m.Words()
	if !ok {
		return "", false
	}

	return strings.TrimPrefix(m.Name+"\n\n"+s, "\n\n"), true
}

// filename is the name OpenAI is given a file's data under, as it takes none without.
func (m *Media) filename() string {
	if m.Name != "" || m.Data == "" {
		return m.Name
	}

	if _, ok := m.Words(); ok {
		return "document.txt"
	}

	return "document.pdf"
}

// fileMedia is an OpenAI file part: its data, as a data URL or bare base64 as the reference
// has it, of the type its name tells, or failing that its bytes; or its upload. OpenRouter
// takes a link there too.
func fileMedia(data, name, id string) *Media {
	m := mediaFrom(data)
	if m.URL != "" && !strings.HasPrefix(m.URL, "https://") && !strings.HasPrefix(m.URL, "http://") {
		mt := mime.TypeByExtension(path.Ext(name))
		if mt == "" {
			b, _ := base64.StdEncoding.DecodeString(data)
			mt = http.DetectContentType(b)
		}

		mt, _, _ = strings.Cut(mt, ";")
		m = &Media{MIME: mt, Data: data}
	}

	m.Name, m.FileID = name, id
	if id != "" {
		m.Vendor = "OpenAI"
	}

	return m
}

// Google is the origin of the proof Gemini gives with a tool call over chat. It takes the
// call back only with it. Between the two it travels as the proof of the thinking before
// the call, which clients of every dialect hand back.
const Google = "google"

// proof marks a thinking proof with the dialect that issued it when it travels through a
// client of another: gy:<dialect>:<proof>. Sent back, it is recognised and returned only
// to where it is good.
func proof(signature, origin, through string) string {
	if origin == through || signature == "" {
		return signature
	}

	return "gy:" + origin + ":" + signature
}

// unsigned is the mark of thinking that came without a proof. A messages client may take
// thinking with an empty signature for cut short and send it back as text, and DeepSeek
// refuses a conversation whose thinking does not come back. Over Responses, OpenAI would look
// for an item it never made.
const unsigned = "gy:" + Chat + ":"

func unproof(marked, through string) (signature, origin string) {
	rest, ok := strings.CutPrefix(marked, "gy:")
	if !ok {
		return marked, through
	}

	origin, signature, _ = strings.Cut(rest, ":")

	return signature, origin
}

// Tool call ids travel between vendors with different rules for them. One that does not
// fit is replaced by a stand-in derived from it, the same wherever the id appears.

// shortID is an id chat takes: at most 40 characters.
func shortID(id string) string {
	if len(id) <= 40 {
		return id
	}

	return standIn(id)
}

// plainID is an id messages takes: up to 64 letters, digits, _ and -.
func plainID(id string) string {
	plain := !strings.ContainsFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '_' || c == '-')
	})

	if plain && id != "" && len(id) <= 64 {
		return id
	}

	return standIn(id)
}

// shortName is a tool's name as chat takes it: at most 64 characters.
func shortName(name string) string {
	if len(name) <= 64 {
		return name
	}

	return name[:47] + "_" + hashed(name)
}

// Mend makes a call by an upstream one for the client: a name that was shortened is whole again,
// and an id that an earlier call of the conversation has, as Kimi's count from 0 in every answer,
// gives way to a new one.
func (r *Request) Mend(c *Call) {
	for _, t := range r.Tools {
		if shortName(t.Name) == c.Name {
			c.Name = t.Name
			break
		}
	}

	for _, m := range r.Messages {
		for _, b := range m.Blocks {
			if b.Kind == "call" && plainID(b.Call.ID) == plainID(c.ID) {
				c.ID = newID("call_")
				return
			}
		}
	}
}

// nineID is an id Mistral takes: nine letters and digits.
func nineID(id string) string {
	if len(id) == 9 && plainID(id) == id && !strings.ContainsAny(id, "_-") {
		return id
	}

	return hashed(id)[:9]
}

func standIn(id string) string { return "call_" + hashed(id) }

func hashed(s string) string {
	h := fnv.New64a()
	h.Write([]byte(s))

	return fmt.Sprintf("%016x", h.Sum64())
}

// raw is v as JSON. What an upstream or a client wrote is not always UTF-8.
func raw(v any) jsontext.Value {
	out, _ := json.Marshal(v, jsontext.AllowInvalidUTF8(true))

	return out
}

// str reads a JSON string, or returns "" for anything else.
func str(v jsontext.Value) string {
	var s string
	if v.Kind() == '"' {
		_ = json.Unmarshal(v, &s)
	}

	return s
}
