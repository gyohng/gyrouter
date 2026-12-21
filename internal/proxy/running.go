package proxy

import (
	"context"
	"maps"
	"slices"
)

// Running is a request still being answered, as the log shows it.
type Running struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"` // unix ms at arrival
	Key    string `json:"key"`
	Model  string `json:"model"`
	API    string `json:"api"`
	Stream bool   `json:"stream"`

	stop context.CancelFunc
}

// begin counts r as running until end is called; Stop can cut it short through stop.
func (s *Server) begin(r Running, stop context.CancelFunc) (end func()) {
	s.runs.Lock()
	defer s.runs.Unlock()

	if s.running == nil {
		s.running = map[int64]*Running{}
	}

	s.next++
	r.ID, r.stop = s.next, stop
	s.running[r.ID] = &r
	s.moved()

	return func() {
		s.runs.Lock()
		defer s.runs.Unlock()

		delete(s.running, r.ID)
		s.moved()
	}
}

// moved tells whoever listens what is running now. It is called with runs held, so the
// lists it tells arrive in the order they were made.
func (s *Server) moved() {
	if s.Moved != nil {
		s.Moved(s.list())
	}
}

func (s *Server) list() []Running {
	all := make([]Running, 0, len(s.running))
	for _, id := range slices.Sorted(maps.Keys(s.running)) {
		all = append(all, *s.running[id])
	}

	return all
}

// Running is what is being answered now, oldest first.
func (s *Server) Running() []Running {
	s.runs.Lock()
	defer s.runs.Unlock()

	return s.list()
}

// Stop cancels a running request; one that has ended already is left as it is.
func (s *Server) Stop(id int64) {
	s.runs.Lock()
	defer s.runs.Unlock()

	if r, ok := s.running[id]; ok {
		r.stop()
	}
}
