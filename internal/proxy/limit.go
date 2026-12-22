package proxy

import (
	"fmt"
	"slices"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
)

// over is why a key may not ask now: its tokens for the day are spent, or its requests for
// the minute. A request that may go ahead is counted. Tokens are known once an answer is in
// the log, so those under way can carry a key past its day's worth.
func (s *Server) over(k *config.Key, now time.Time) *route.Failure {
	if k.Daily > 0 {
		y, m, d := now.Date()
		midnight := time.Date(y, m, d, 0, 0, 0, 0, now.Location())

		spent, err := s.Store.Spent(k.ID, midnight)
		if err != nil {
			s.Log.Error("a key's tokens were not counted", "key", k.Name, "err", err)
		}

		if spent >= k.Daily {
			return limited(route.Quota, midnight.AddDate(0, 0, 1).Sub(now),
				"this key has used its %d tokens for today", k.Daily)
		}
	}

	if k.Rate <= 0 {
		return nil
	}

	s.rates.Lock()
	defer s.rates.Unlock()

	old := func(t time.Time) bool { return now.Sub(t) >= time.Minute }
	last := slices.DeleteFunc(s.asked[k.ID], old)

	if n := len(last); n >= k.Rate {
		s.asked[k.ID] = last

		return limited(route.RateLimit, last[n-k.Rate].Add(time.Minute).Sub(now),
			"this key may make %d requests a minute", k.Rate)
	}

	if s.asked == nil {
		s.asked = map[string][]time.Time{}
	}

	s.asked[k.ID] = append(last, now)

	return nil
}

func limited(class route.Class, wait time.Duration, format string, args ...any) *route.Failure {
	return &route.Failure{
		Class: class,
		Wait:  wait,
		Error: dialect.Error{Type: "rate_limit_error", Message: fmt.Sprintf(format, args...)},
	}
}
