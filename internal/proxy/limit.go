package proxy

import (
	"fmt"
	"slices"
	"strings"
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
		spent, err := s.Spent(k.ID, now)
		if err != nil {
			s.Log.Error("a key's tokens were not counted", "key", k.Name, "err", err)
		}

		if spent >= k.Daily {
			wait := Resets(now).Sub(now)
			left := strings.TrimSuffix((wait.Truncate(time.Minute) + time.Minute).String(), "0s")

			return limited(route.Quota, wait,
				"this key has used its %d tokens for today; its next day begins in %s", k.Daily, left)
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
			"this key's requests are limited to %d a minute", k.Rate)
	}

	if s.asked == nil {
		s.asked = map[string][]time.Time{}
	}

	s.asked[k.ID] = append(last, now)

	return nil
}

// Spent is how many tokens a key has used of its day, which begins at the server's midnight.
func (s *Server) Spent(key string, now time.Time) (int, error) {
	return s.Store.Spent(key, midnight(now))
}

// Resets is when the next day of a key begins.
func Resets(now time.Time) time.Time { return midnight(now).AddDate(0, 0, 1) }

func midnight(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

func limited(class route.Class, wait time.Duration, format string, args ...any) *route.Failure {
	return &route.Failure{
		Class: class,
		Wait:  wait,
		Error: dialect.Error{Type: "rate_limit_error", Code: "key_limit", Message: fmt.Sprintf(format, args...)},
	}
}
