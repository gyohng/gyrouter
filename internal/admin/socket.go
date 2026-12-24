package admin

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/store"
)

// Events is what the open pages are told as it happens. The zero value is ready.
type Events struct {
	mu     sync.Mutex
	subs   map[chan []byte]bool
	closed bool
}

// Close ends every open socket, for the pages to look for the server that comes next.
func (e *Events) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()

	for sub := range e.subs {
		close(sub)
	}

	e.subs, e.closed = nil, true
}

// Requests tells of requests that have just been logged.
func (e *Events) Requests(rows []store.Request) { e.publish("requests", rows) }

// Running tells of one request that began, moved to another target, or ended.
func (e *Events) Running(r proxy.Running) { e.publish("running", r) }

// State tells of a field of State that changed. It is read as it is told, so that of two
// changes at once the pages end with the later.
func (e *Events) State(field string, now func() any) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tell("state", map[string]any{field: now()})
}

// Quota tells what trackers show now, by their ids.
func (e *Events) Quota(readings map[string]quota.Reading) {
	if len(readings) > 0 {
		e.publish("quota", readings)
	}
}

// Config tells that the config was saved: each page asks for it again.
func (e *Events) Config() { e.publish("config", nil) }

// Chats tells that a chat was saved, brought back or deleted.
func (e *Events) Chats() { e.publish("chats", nil) }

// SignIn tells how the sign-in of a credential ended; without a failure it went well.
func (e *Events) SignIn(credential, failure string) {
	e.publish("signin", map[string]string{"credential": credential, "error": failure})
}

// message is what a page is sent: what happened, and what there is to know of it.
func message(event string, data any) []byte {
	m, _ := json.Marshal(struct {
		Event string `json:"event"`
		Data  any    `json:"data"`
	}{event, data}, jsontext.AllowInvalidUTF8(true)) // an upstream's words are cut at any byte

	return m
}

func (e *Events) publish(event string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tell(event, data)
}

// tell sends a message to every page. The caller holds mu.
func (e *Events) tell(event string, data any) {
	if len(e.subs) == 0 {
		return
	}

	m := message(event, data)

	for sub := range e.subs {
		select {
		case sub <- m:
		default:
			// A page too slow to keep up is let go; it reconnects and is told what it missed.
			delete(e.subs, sub)
			close(sub)
		}
	}
}

// join returns what is published from now on; the channel is closed when there is no more.
func (e *Events) join() chan []byte {
	sub := make(chan []byte, 256)

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		close(sub)
		return sub
	}

	if e.subs == nil {
		e.subs = map[chan []byte]bool{}
	}

	e.subs[sub] = true

	return sub
}

func (e *Events) leave(sub chan []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()

	delete(e.subs, sub)
}

// hello is the first a page is told: how things are, what is known of the quotas, and the
// requests logged since the last one it knows of. After too many, or from a log begun anew, it has to read them again.
type hello struct {
	State   State                    `json:"state"`
	Quota   map[string]quota.Reading `json:"quota"`
	Missed  []store.Request          `json:"missed"`
	IsStale bool                     `json:"isStale"`
}

func (s *Server) hello(after int64) (hello, error) {
	st, err := s.now()
	if err != nil {
		return hello{}, err
	}

	known := s.Quota.Known(s.Config.Snapshot().Trackers)

	missed, err := s.Store.Requests(store.Query{After: after})
	if len(missed) == store.Page || st.Logged < after {
		return hello{State: st, Quota: known, IsStale: true}, err
	}

	return hello{State: st, Quota: known, Missed: missed}, err
}

// socket is a page's one connection: hello, then each change as it happens.
func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)

	conn, err := websocket.Accept(w, r, nil) // from the page's own origin only
	if err != nil {
		return
	}
	defer conn.CloseNow()

	// Joined before looking, so that nothing falls in between; what then comes twice the page
	// knows by its id.
	sub := s.Events.join()
	defer s.Events.leave(sub)

	first, err := s.hello(after)
	if err != nil {
		s.Log.Error("a page could not be told how things are", "err", err)
		return
	}

	ctx := conn.CloseRead(r.Context())

	tell := func(m []byte) error {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()

		return conn.Write(ctx, websocket.MessageText, m)
	}

	if tell(message("hello", first)) != nil {
		return
	}

	// A word now and then keeps a proxy from closing a quiet socket, and tells the page that
	// it still stands.
	alive := time.NewTicker(15 * time.Second)
	defer alive.Stop()

	for {
		var m []byte

		select {
		case <-ctx.Done():
			return
		case <-alive.C:
			m = message("alive", nil)
		case told, ok := <-sub:
			if !ok {
				conn.Close(websocket.StatusGoingAway, "")
				return
			}

			m = told
		}

		// A new password ends the sessions there were, and what they listened to.
		if !s.signedIn(r) || tell(m) != nil {
			return
		}
	}
}
