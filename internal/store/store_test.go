package store

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()

	s, err := Open(dir, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

// written closes the store, which writes what is queued, and opens it again.
func written(t *testing.T, s *Store, dir string) *Store {
	t.Helper()

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = open(t, dir)
	t.Cleanup(func() { s.Close() })

	return s
}

func TestLog(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(hour int) int64 { return day.Add(time.Duration(hour) * time.Hour).UnixMilli() }

	media := strings.Repeat("QUJD", 400)

	rows := []Request{
		{TS: at(1), Key: "k1", Model: "fast", Served: "glm/flash", Credential: "c1", Upstream: "glm-flash",
			API: "chat", Stream: true, Status: 200, Attempts: 2, Trace: jsontext.Value(`[{"note":"moved on: Лимит, \"llama3.3:70b\" gone"}]`),
			TTFT: 100, Duration: 600, Input: 10, Output: 20, CacheRead: 5, Reasoning: 4, Cost: 0.25,
			Bodies: &Bodies{
				Request:  []byte(`{"image":"` + media + `","headers":{"Authorization": "Bearer abc"},"authorization_token":"abc"}`),
				Received: []byte(`{"b64_json":"` + media + `"}`),
				Response: []byte("data: hello\n\n"),
			}},
		{TS: at(1), Key: "k1", Model: "fast", Served: "glm/flash", Credential: "c1", Upstream: "glm-flash",
			API: "chat", Status: 200, Attempts: 1, Trace: jsontext.Value(`[]`),
			TTFT: 300, Duration: 500, Input: 30, Output: 40, Cost: 0.5},
		{TS: at(2), Key: "k2", Model: "fast", Served: "", Credential: "", Upstream: "",
			API: "messages", Status: 429, Error: "rate_limit", Attempts: 3, Trace: jsontext.Value(`[]`),
			Duration: 50},
		{TS: at(3), Key: "k2", Model: "claude/haiku", Served: "claude/haiku", Credential: "c2", Input: 7,
			Upstream: "claude-haiku", API: "messages", Status: 499, Error: "cancelled", Attempts: 1,
			Trace: jsontext.Value(`[]`), Duration: 70},
	}

	for _, r := range rows {
		s.Add(r)
	}

	s = written(t, s, dir)

	answered, err := s.Answered()
	if err != nil || len(answered) != 1 || answered["c1/glm-flash"].UnixMilli() != at(1)+600 {
		t.Errorf("answered %v, %v", answered, err)
	}

	keys, err := s.KeysUsed()
	if err != nil || !maps.Equal(keys, map[string]int64{"k1": at(1), "k2": at(3)}) {
		t.Errorf("keys used %v, %v", keys, err)
	}

	models, err := s.ModelsUsed()
	if err != nil || models["fast"] != at(2) || models["glm/flash"] != at(1) {
		t.Errorf("models used %v, %v", models, err)
	}

	t.Run("in files that are the owner's alone", func(t *testing.T) {
		for _, name := range []string{"gyrouter.db", "gyrouter.db-wal"} {
			if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %v, %v", name, info.Mode(), err)
			}
		}
	})

	t.Run("rows appear, the newest first", func(t *testing.T) {
		got, err := s.Requests(Query{From: day})
		if err != nil || len(got) != 4 {
			t.Fatalf("%d rows, %v", len(got), err)
		}

		first := rows[0]
		first.ID, first.Bodies, first.Speed = 1, nil, 40 // 20 tokens in the 500ms after the first

		if fmt.Sprint(got[3]) != fmt.Sprint(first) {
			t.Errorf("read  %+v\nwrote %+v", got[3], first)
		}
	})

	t.Run("and can be picked", func(t *testing.T) {
		for _, tt := range []struct {
			q    Query
			want string
		}{
			{Query{From: day, Key: "k2"}, "4 3"},
			{Query{From: day, Model: "glm/flash"}, "2 1"},
			{Query{From: day, Error: "rate_limit"}, "3"},
			{Query{From: day, Outcome: "ok"}, "2 1"},
			{Query{From: day, Outcome: "failed"}, "3"},
			{Query{From: day, Outcome: "fellback"}, "1"},
			{Query{From: day, Text: "moved"}, "1"},
			{Query{From: day, Text: "Flash  moved"}, "1"},
			{Query{From: day, Text: "moved k2"}, ""},
			{Query{From: day, Text: "лимит"}, "1"},
			{Query{From: day, Text: `"llama3.3:70b" gone`}, "1"},
			{Query{From: day, Text: "fl_sh"}, ""}, // no wildcards: it is searched for as typed
			{Query{From: day, Before: 3}, "2 1"},
			{Query{From: day, After: 1, Until: 2}, "2"},
			{Query{From: day.Add(90 * time.Minute), To: day.Add(150 * time.Minute)}, "3"},
		} {
			got, err := s.Requests(tt.q)
			if err != nil {
				t.Fatal(err)
			}

			var ids []string
			for _, r := range got {
				ids = append(ids, fmt.Sprint(r.ID))
			}

			if strings.Join(ids, " ") != tt.want {
				t.Errorf("%+v picked %v, want %s", tt.q, ids, tt.want)
			}
		}
	})

	t.Run("sums are right", func(t *testing.T) {
		all := Query{From: day, To: day.Add(24 * time.Hour)}

		got, err := s.Analytics(all, []string{"key", "model"}, 0)
		if err != nil {
			t.Fatal(err)
		}

		want := []Sum{
			{Group: []string{"k1", "fast"}, Requests: 2, FellBack: 1, Input: 40, Output: 60, CacheRead: 5,
				Reasoning: 4, Cost: 0.75, TTFT: 200, Duration: 550, Speed: 60, Last: at(1)},
			{Group: []string{"k2", "claude/haiku"}, Requests: 1, Input: 7, Uncosted: 1, Duration: 70,
				Last: at(3)},
			{Group: []string{"k2", "fast"}, Requests: 1, Errors: 1, Last: at(2)},
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}

		mine, err := s.Analytics(Query{From: all.From, To: all.To, Key: "k2"}, []string{"model"}, 0)
		if err != nil || len(mine) != 2 || mine[0].Group[0] != "claude/haiku" {
			t.Errorf("one key's models: %+v, %v", mine, err)
		}

		hourly, err := s.Analytics(all, nil, time.Hour)
		if err != nil || len(hourly) != 3 || hourly[0].T != at(1) || hourly[0].Requests != 2 {
			t.Errorf("by the hour: %+v, %v", hourly, err)
		}

		// A stretch begins where the window does.
		late := day.Add(30 * time.Minute)

		shifted, err := s.Analytics(Query{From: late, To: all.To}, nil, time.Hour)
		if err != nil || shifted[0].T != late.UnixMilli() {
			t.Errorf("by the hour, from half past: %+v, %v", shifted, err)
		}

		if _, err := s.Analytics(all, []string{"trace; DROP TABLE requests"}, 0); err == nil {
			t.Error("grouped by something that is no column")
		}
	})

	t.Run("speeds are of answers alone, the oldest first", func(t *testing.T) {
		got, err := s.Speeds(Query{From: day})
		if err != nil || len(got.Points) != 2 || got.Points[0].Speed != 40 || got.Points[1].Speed != 80 {
			t.Errorf("speeds %+v, %v", got, err)
		}
	})

	t.Run("a price set later counts for what had none", func(t *testing.T) {
		for _, model := range []string{"claude/haiku", "glm/flash"} {
			if err := s.Price(model, config.Price{Input: 1e6, Output: 5}); err != nil {
				t.Fatal(err)
			}
		}

		got, err := s.Analytics(Query{From: day}, []string{"model"}, 0)
		if err != nil || got[0].Cost != 7 || got[0].Uncosted != 0 || got[1].Cost != 0.75 {
			t.Errorf("costs %+v, %v", got, err)
		}
	})

	t.Run("bodies are kept without media and tokens", func(t *testing.T) {
		b, err := s.Bodies(1)
		if err != nil || b == nil {
			t.Fatal(b, err)
		}

		want := `{"image":"<1600 bytes of base64>","headers":{"Authorization": "…"},"authorization_token":"…"}`
		if string(b.Request) != want || string(b.Response) != "data: hello\n\n" || b.Sent != nil {
			t.Errorf("kept %s, %q, %q", b.Request, b.Response, b.Sent)
		}

		if string(b.Received) != `{"b64_json":"<1600 bytes of base64>"}` {
			t.Errorf("a picture that came is kept as %s", b.Received)
		}

		if b, err := s.Bodies(2); b != nil || err != nil {
			t.Errorf("bodies nobody kept: %v, %v", b, err)
		}
	})

	t.Run("old rows go", func(t *testing.T) {
		s.Add(Request{TS: time.Now().UnixMilli(), Trace: jsontext.Value(`[]`)})

		// The writer gets to it within a quarter of a second.
		for range 100 {
			if len(must(s.Requests(Query{}))) == 5 {
				break
			}

			time.Sleep(10 * time.Millisecond)
		}

		for _, forever := range []int{0, -1} {
			if s.Sweep(forever, forever) != nil || len(must(s.Requests(Query{}))) != 5 {
				t.Fatalf("a log kept for %d days was swept", forever)
			}
		}

		if err := s.Sweep(1, 0); err != nil {
			t.Fatal(err)
		}

		got := must(s.Requests(Query{}))
		if b, _ := s.Bodies(1); len(got) != 1 || got[0].ID != 5 || b != nil {
			t.Errorf("%d rows left, bodies of the first: %v", len(got), b)
		}
	})
}

// A log that cannot be written says why, until it can.
func TestFailure(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()

	told := make(chan string, 9)
	s.Failing = func() { told <- s.Failure() }

	for _, tt := range []struct{ pragma, want string }{
		{"PRAGMA query_only = 1", "readonly"}, {"PRAGMA query_only = 0", ""},
	} {
		if _, err := s.w.Exec(tt.pragma); err != nil {
			t.Fatal(err)
		}
		s.Add(Request{Model: "one", Trace: jsontext.Value("[]")})

		if said := <-told; !strings.Contains(said, tt.want) || (said == "") != (tt.want == "") {
			t.Errorf("after %s it says %q", tt.pragma, said)
		}
	}
}

func TestBodyRows(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	for range 5 {
		s.Add(Request{Trace: jsontext.Value(`[]`), Bodies: &Bodies{Request: []byte("{}")}})
	}

	s = written(t, s, dir)

	if err := s.Sweep(0, 2); err != nil {
		t.Fatal(err)
	}

	for id, kept := range map[int64]bool{3: false, 4: true, 5: true} {
		if b, _ := s.Bodies(id); (b != nil) != kept {
			t.Errorf("bodies of row %d: kept %v, want %v", id, b != nil, kept)
		}
	}
}

// TestShrink checks that the disk gets back what was swept.
func TestShrink(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	for range 50 {
		body := bytes.Repeat([]byte("a"), 50_000)
		s.Add(Request{Trace: jsontext.Value(`[]`), Bodies: &Bodies{Request: body}})
	}

	s = written(t, s, dir)

	if err := s.Sweep(0, 1); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"gyrouter.db", "gyrouter.db-wal"} {
		if f, err := os.Stat(filepath.Join(dir, name)); err != nil || f.Size() > 500_000 {
			t.Errorf("%s after the sweep: %v, %v", name, f, err)
		}
	}
}

func TestClip(t *testing.T) {
	var c Clip

	c.Write(bytes.Repeat([]byte("a"), half-1))
	c.Write([]byte("ab"))

	if got := c.Bytes(); len(got) != half+1 {
		t.Errorf("a body that fits was cut to %d bytes", len(got))
	}

	for range 100 {
		c.Write(bytes.Repeat([]byte("b"), 5000))
	}

	c.Write([]byte("the end"))

	got := string(c.Bytes())
	mark := fmt.Sprintf("\n… %d bytes …\n", 500008-half)

	if len(got) != 2*half+len(mark) || !strings.Contains(got, "a"+mark+"b") || !strings.HasSuffix(got, "bthe end") {
		t.Errorf("kept %d bytes: %q … %q", len(got), got[half-10:half+40], got[len(got)-20:])
	}
}

func TestTidyLongBody(t *testing.T) {
	const field = `"authorization": "`
	secret := strings.Repeat("secret-", 40)

	// The token lies across the place where the kept tail begins.
	after := strings.Repeat("a b ", half/4-20)
	body := field + secret + `"` + strings.Repeat("c d ", 3*half) + field + secret + `"` + after

	got := string(tidy([]byte(body)))
	if strings.Contains(got, "secret") || !strings.HasPrefix(got, field+`…"`) {
		t.Errorf("a token was kept: %q", got[:60])
	}

	if !strings.HasSuffix(got, after) || !strings.Contains(got, " bytes …\n") || len(got) > 2*half+40 {
		t.Errorf("%d bytes were kept of %d", len(got), len(body))
	}
}

func TestLearned(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	first := quirk.Learned{Thinking: "adaptive", Drop: []string{"temperature"}}
	later := quirk.Learned{Thinking: "adaptive", Levels: []string{"low", "high"}, MaxOutput: 64000}

	for _, l := range []quirk.Learned{first, later} {
		if err := s.Learn("c1/claude-haiku/messages", l); err != nil {
			t.Fatal(err)
		}
	}

	s = written(t, s, dir)

	got, err := s.Learned()
	if err != nil || len(got) != 1 || fmt.Sprint(got["c1/claude-haiku/messages"]) != fmt.Sprint(later) {
		t.Errorf("learned %+v, %v", got, err)
	}
}

func TestCooling(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	out := route.Cooling{Key: "kimi", Class: route.Quota, Message: "balance has run out", Fails: 3,
		Until: time.UnixMilli(1798070400000).UTC()}

	if err := s.Cool([]route.Cooling{{Key: "a/m", Class: route.Server}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cool([]route.Cooling{out}); err != nil {
		t.Fatal(err)
	}

	s = written(t, s, dir)

	got, err := s.Cooling()
	if err != nil || len(got) != 1 || fmt.Sprint(got[0]) != fmt.Sprint(out) {
		t.Errorf("cooling %+v, %v", got, err)
	}
}

func TestStated(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)

	said := quota.Reading{At: 5, Quotas: []quota.Quota{{Name: "Requests", Amount: 1, Limit: 10}}}

	for _, all := range []map[string]quota.Reading{{"headers/old": said}, {"headers/a": said}} {
		if err := s.State(all); err != nil {
			t.Fatal(err)
		}
	}

	s = written(t, s, dir)

	got, err := s.Stated()
	if err != nil || len(got) != 1 || fmt.Sprint(got["headers/a"]) != fmt.Sprint(said) {
		t.Errorf("stated %+v, %v", got, err)
	}
}

func TestFindChats(t *testing.T) {
	s := open(t, t.TempDir())

	turns := []byte(`[{"text":"Hi"},{"text":"И вот ещё résumé"}]`)
	if err := s.SaveChat(Chat{ID: "a", Turns: turns}); err != nil {
		t.Fatal(err)
	}

	for typed, want := range map[string]string{
		"еще":        "И вот ещё résumé",
		"ЕЩЁ resume": "И вот ещё résumé",
		"hi":         "Hi",
		"nothing":    "",
	} {
		got, err := s.FindChats(typed)
		if err != nil {
			t.Fatal(err)
		}

		if want == "" && len(got) > 0 || want != "" && (len(got) != 1 || got[0].Text != want) {
			t.Errorf("%s: found %+v, want %q", typed, got, want)
		}
	}
}

func TestChats(t *testing.T) {
	s := open(t, t.TempDir())

	first := Chat{ID: "a", Title: "Hello", Model: "glm", Effort: "high", Updated: 1, Turns: []byte("[]"),
		System: "Be brief."}
	second := Chat{ID: "b", Title: "Code", Model: "glm", Updated: 2, Turns: []byte("[]")}

	// The first is said again after the second, so it leads the list.
	again := first
	again.Updated, again.Turns = 3, []byte(`[{"role":"user","text":"hi"}]`)

	for _, c := range []Chat{first, second, again} {
		if err := s.SaveChat(c); err != nil {
			t.Fatal(err)
		}
	}

	all, err := s.Chats()
	if err != nil || len(all) != 2 || all[0].ID != "a" || all[0].Turns != nil {
		t.Errorf("listed %+v, %v", all, err)
	}

	if got, err := s.Chat("a"); err != nil || got == nil || fmt.Sprint(*got) != fmt.Sprint(again) {
		t.Errorf("kept %+v, %v", got, err)
	}

	if err := s.DropChat("a"); err != nil {
		t.Fatal(err)
	}

	if got, err := s.Chat("a"); got != nil || err != nil {
		t.Errorf("after it was deleted: %+v, %v", got, err)
	}
}
