package store

import (
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Chat is a session of the admin's own chat page. Its turns are the page's business and are
// kept as it wrote them.
type Chat struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Model   string         `json:"model"`
	Effort  string         `json:"effort"`
	Updated int64          `json:"updated"`         // unix ms
	System  string         `json:"system,omitzero"` // its system prompt; left out of the list
	Turns   jsontext.Value `json:"turns,omitzero"`  // left out of the list
}

// Chats lists the sessions, the last used first.
func (s *Store) Chats() ([]Chat, error) {
	rows, err := s.r.Query(`SELECT id, title, model, effort, updated FROM chats ORDER BY updated DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	all := []Chat{}

	for rows.Next() {
		var c Chat
		if err := rows.Scan(&c.ID, &c.Title, &c.Model, &c.Effort, &c.Updated); err != nil {
			return nil, err
		}

		all = append(all, c)
	}

	return all, rows.Err()
}

// Found is where in a session the words of a search are said.
type Found struct {
	ID   string `json:"id"`
	Turn int    `json:"turn"`
	Text string `json:"text"` // the piece around the longest of the words
}

// FindChats lists the sessions with a turn that has every one of the words, the last used first.
func (s *Store) FindChats(typed string) ([]Found, error) {
	all := []Found{}

	words := strings.Fields(plain(typed))
	if len(words) == 0 {
		return all, nil
	}

	rows, err := s.r.Query(`SELECT id, turns FROM chats ORDER BY updated DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		var kept []byte
		if err := rows.Scan(&id, &kept); err != nil {
			return nil, err
		}

		var turns []struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(kept, &turns); err != nil {
			return nil, fmt.Errorf("chat %s: %w", id, err)
		}

		for i, t := range turns {
			if text, ok := around(t.Text, words); ok {
				all = append(all, Found{id, i, text})
				break
			}
		}
	}

	return all, rows.Err()
}

// plain is a text to search in: in lower case and without accents, letter for letter.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf {
			return r
		}

		d := []rune(norm.NFD.String(string(r)))
		if len(d) > 1 && unicode.Is(unicode.M, d[1]) {
			return d[0]
		}

		return r
	}, strings.ToLower(s))
}

// around cuts from a text that has all the words the piece where the longest stands.
func around(text string, words []string) (string, bool) {
	lower, longest := plain(text), ""

	for _, w := range words {
		if !strings.Contains(lower, w) {
			return "", false
		}

		if len(w) > len(longest) {
			longest = w
		}
	}

	// A plain letter may have other bytes, but the count of letters is the same.
	before, _, _ := strings.Cut(lower, longest)
	at := utf8.RuneCountInString(before)
	letters := []rune(text)

	from := max(0, at-12)
	for from > 0 && from < at && !unicode.IsSpace(letters[from-1]) {
		from++
	}

	piece := string(letters[from:min(len(letters), from+100)])
	if from > 0 {
		piece = "…" + piece
	}

	return piece, true
}

// Chat is one session with its turns, or nil when there is none by that id.
func (s *Store) Chat(id string) (*Chat, error) {
	var turns []byte

	c := Chat{ID: id}
	err := s.r.QueryRow(`SELECT title, model, effort, updated, turns, system FROM chats WHERE id = ?`, id).
		Scan(&c.Title, &c.Model, &c.Effort, &c.Updated, &turns, &c.System)
	c.Turns = turns

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	}

	return &c, nil
}

func (s *Store) SaveChat(c Chat) error {
	_, err := s.w.Exec(`INSERT OR REPLACE INTO chats
		(id, title, model, effort, updated, turns, system) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Title, c.Model, c.Effort, c.Updated, string(c.Turns), c.System)

	return err
}

func (s *Store) DropChat(id string) error {
	_, err := s.w.Exec(`DELETE FROM chats WHERE id = ?`, id)

	return err
}
