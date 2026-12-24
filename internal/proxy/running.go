package proxy

import (
	"context"
	"maps"
	"slices"
)

// Running is a request still being answered, as the log shows it.
type Running struct {
	ID         int64  `json:"id"`
	TS         int64  `json:"ts"` // unix ms at arrival
	Key        string `json:"key"`
	Model      string `json:"model"`
	API        string `json:"api"`
	Stream     bool   `json:"stream"`
	Session    string `json:"session"`    // as the client names it: the page's own chats by their ids
	Credential string `json:"credential"` // the id of the one being asked now, "" while it waits for one
	Upstream   string `json:"upstream"`   // the model's name there
	IsOver     bool   `json:"isOver,omitzero"`

	stop context.CancelFunc
}

// begin counts r as running until end is given the id it returns; Stop can cut it short
// through stop.
func (s *Server) begin(r Running, stop context.CancelFunc) int64 {
	s.runs.Lock()
	defer s.runs.Unlock()

	if s.running == nil {
		s.running = map[int64]*Running{}
	}

	s.next++
	r.ID, r.stop = s.next, stop
	s.running[r.ID] = &r
	s.moved(r)

	if s.closing {
		stop()
	}

	return r.ID
}

func (s *Server) end(id int64) {
	s.runs.Lock()
	defer s.runs.Unlock()

	r := *s.running[id]
	r.IsOver = true

	delete(s.running, id)
	s.moved(r)
}

// asks notes the target a running request is at. A probe of the router's own is not among them.
func (s *Server) asks(id int64, credential, upstream string) {
	s.runs.Lock()
	defer s.runs.Unlock()

	if r, ok := s.running[id]; ok {
		r.Credential, r.Upstream = credential, upstream
		s.moved(*r)
	}
}

// moved tells whoever listens of a request. It is called with runs held, so that what it
// tells arrives in the order it happened.
func (s *Server) moved(r Running) {
	if s.Moved != nil {
		s.Moved(r)
	}
}

// Running is what is being answered now, oldest first.
func (s *Server) Running() []Running {
	s.runs.Lock()
	defer s.runs.Unlock()

	all := make([]Running, 0, len(s.running))
	for _, id := range slices.Sorted(maps.Keys(s.running)) {
		all = append(all, *s.running[id])
	}

	return all
}

// Close cancels all that is running or still begins, for gyrouter to go down.
func (s *Server) Close() {
	s.runs.Lock()
	defer s.runs.Unlock()

	s.closing = true
	for _, r := range s.running {
		r.stop()
	}
}

func (s *Server) isClosing() bool {
	s.runs.Lock()
	defer s.runs.Unlock()

	return s.closing
}

// Stop cancels a running request; one that has ended already is left as it is.
func (s *Server) Stop(id int64) {
	s.runs.Lock()
	defer s.runs.Unlock()

	if r, ok := s.running[id]; ok {
		r.stop()
	}
}
