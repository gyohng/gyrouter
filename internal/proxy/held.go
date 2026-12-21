package proxy

import (
	"maps"
	"time"

	"github.com/gyohng/gyrouter/internal/route"
)

// A Responses upstream keeps the responses it makes, and previous_response_id can continue
// one only there: the request goes back to the target that made it.

// holdFor is how long gyrouter remembers where a response was made.
const holdFor = 24 * time.Hour

type hold struct {
	target string // "<credential>/<upstream model>"
	at     time.Time
}

func heldAt(l route.Leaf) string {
	return l.Credential.ID + "/" + l.Target.Model
}

// made remembers that a target made a response.
func (c *call) made(l route.Leaf, id string) {
	s, now := c.s, time.Now()

	s.holds.Lock()
	defer s.holds.Unlock()

	if s.held == nil {
		s.held = map[string]hold{}
	}

	if len(s.held) >= 4096 {
		maps.DeleteFunc(s.held, func(_ string, h hold) bool { return now.Sub(h.at) > holdFor })
	}

	s.held[c.key.ID+"/"+id] = hold{heldAt(l), now}
}

// holder is the target that made the response this request continues; "" when it continues
// none, or one gyrouter did not see made.
func (c *call) holder() string {
	if c.fields == nil {
		return ""
	}

	id := c.fields.Text("previous_response_id")
	if id == "" {
		return ""
	}

	c.s.holds.Lock()
	defer c.s.holds.Unlock()

	h, ok := c.s.held[c.key.ID+"/"+id]
	if !ok || time.Since(h.at) > holdFor {
		return ""
	}

	return h.target
}
