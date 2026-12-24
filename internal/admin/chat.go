package admin

import (
	"net/http"
	"time"

	"github.com/gyohng/gyrouter/internal/store"
)

func (s *Server) chats(w http.ResponseWriter, _ *http.Request) {
	all, err := s.Store.Chats()
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, all)
}

func (s *Server) findChats(w http.ResponseWriter, r *http.Request) {
	found, err := s.Store.FindChats(r.FormValue("q"))
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, found)
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.Chat(r.PathValue("id"))

	switch {
	case err != nil:
		refuse(w, http.StatusInternalServerError, err)
	case c == nil:
		refuse(w, http.StatusNotFound, errMissing)
	default:
		reply(w, http.StatusOK, c)
	}
}

// saveChat keeps a session, new or changed, whole, and answers with when it did.
func (s *Server) saveChat(w http.ResponseWriter, r *http.Request) {
	var c store.Chat
	if !read(w, r, &c) {
		return
	}

	c.ID, c.Updated = r.PathValue("id"), time.Now().UnixMilli()

	if err := s.Store.SaveChat(c); err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	s.Events.Chats()

	c.Turns, c.System = nil, ""
	reply(w, http.StatusOK, c)
}

// restoreChat brings back a deleted session, with the time it had.
func (s *Server) restoreChat(w http.ResponseWriter, r *http.Request) {
	var c store.Chat
	if !read(w, r, &c) {
		return
	}

	if err := s.Store.SaveChat(c); err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	s.Events.Chats()
	reply(w, http.StatusOK, struct{}{})
}

func (s *Server) dropChat(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DropChat(r.PathValue("id")); err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	s.Events.Chats()
	reply(w, http.StatusOK, struct{}{})
}
