package admin

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// A chat needs the admin's session and no API key, and is kept as the page wrote it.
func TestChat(t *testing.T) {
	d := newDesk(t)

	d.ok("POST", "/api/models", fmt.Sprintf(
		`[{"id":"works","targets":[{"credential":%q,"model":"good"}]}]`, d.account("first")), nil)

	var answer struct {
		Output []struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}

	d.ok("POST", "/api/chat", `{"model":"works","input":[{"role":"user","content":"hi"}]}`, &answer)

	if len(answer.Output) != 1 || answer.Output[0].Content[0].Text != "hello" {
		t.Errorf("answered %+v", answer)
	}

	res, err := http.Post(d.url+"/api/chat", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a stranger got %d", res.StatusCode)
	}

	d.ok("PUT", "/api/chats/c1", `{"title":"hi","model":"works","updated":5,"turns":[{"text":"hi"}]}`, nil)

	var kept struct {
		ID      string `json:"id"`
		Updated int64  `json:"updated"`
		Turns   []struct {
			Text string `json:"text"`
		} `json:"turns"`
	}

	d.ok("GET", "/api/chats/c1", "", &kept)

	if kept.ID != "c1" || kept.Updated <= 5 || len(kept.Turns) != 1 || kept.Turns[0].Text != "hi" {
		t.Errorf("kept %+v", kept)
	}

	d.ok("PUT", "/api/chats/c2", `{"title":"b","model":"works","turns":[{"text":"no"},
		{"text":"İ said that Überraschung comes with a zebra"}]}`, nil)

	for typed, want := range map[string]string{
		"zebra über": "[{c2 1 …with a zebra}]",
		"zebra no":   "[]",
		" ":          "[]",
	} {
		var found []struct {
			ID   string `json:"id"`
			Turn int    `json:"turn"`
			Text string `json:"text"`
		}

		d.ok("GET", "/api/chats/search?q="+url.QueryEscape(typed), "", &found)

		if got := fmt.Sprint(found); got != want {
			t.Errorf("%q finds %s, not %s", typed, got, want)
		}
	}

	d.ok("DELETE", "/api/chats/c1", "", nil)

	if status, _ := d.call("GET", "/api/chats/c1", "", nil); status != http.StatusNotFound {
		t.Errorf("a deleted chat answers %d", status)
	}

	d.ok("POST", "/api/chats", `{"id":"c1","title":"hi","model":"works","updated":7,"turns":[{"text":"hi"}]}`, nil)
	d.ok("GET", "/api/chats/c1", "", &kept)

	if kept.Updated != 7 || len(kept.Turns) != 1 {
		t.Errorf("brought back as %+v", kept)
	}
}
