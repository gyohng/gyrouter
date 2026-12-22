package store

import (
	"database/sql"
	"encoding/json/jsontext"
	"errors"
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
