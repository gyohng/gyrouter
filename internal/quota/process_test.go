package quota

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/upstream"
)

func TestWindows(t *testing.T) {
	at := time.UnixMilli(1797789600000)

	got := windows(map[string]upstream.Window{
		"seven_day": {Used: 0.44, ResetsAt: 1798336800}, "five_hour": {Used: 0.125, ResetsAt: 1797800000},
		"264d05e766ec": {Used: 1, ResetsAt: 1798336800, IsScoped: true},
		"0123456789ab": {Used: 0.5, ResetsAt: 1798336800, IsScoped: true},
	}, at)

	want := "5 hours 12.5/100 % @1797800000000; 1 week 44/100 % @1798336800000; " +
		"some models 50/100 % @1798336800000; 1 week, Fable 100/100 % @1798336800000"
	if show(got) != want || got.At != at.UnixMilli() {
		t.Errorf("got  %s at %d\nwant %s", show(got), got.At, want)
	}

	if windows(nil, time.Time{}).Error == "" {
		t.Error("a CLI that has said nothing yet reads as a reading with figures")
	}
}

func TestAgy(t *testing.T) {
	const said = `{"conversation_id":"","status":"SUCCESS","response":"` +
		`Gemini Models\tWeekly Limit Remaining\t90%\t2026-12-27T09:50:54Z\n` +
		`Gemini Models\tFive Hour Limit Remaining\t79%\t2026-12-21T01:52:54Z\n` +
		`Claude and GPT models\tWeekly Limit Remaining\t100%\t\n"}`

	got, err := agy([]byte(said))
	if err != nil {
		t.Fatal(err)
	}

	week := time.Date(2026, 12, 27, 9, 50, 54, 0, time.UTC).UnixMilli()
	hours := time.Date(2026, 12, 21, 1, 52, 54, 0, time.UTC).UnixMilli()

	want := fmt.Sprintf("Gemini Models, weekly 10/100 %% @%d; Gemini Models, five hour 21/100 %% @%d; "+
		"Claude and GPT models, weekly 0/100 %% @0", week, hours)
	if show(got) != want {
		t.Errorf("got  %s\nwant %s", show(got), want)
	}

	_, err = agy([]byte(`{"status":"ERROR","error":"not signed in"}`))
	if err == nil || err.Error() != "not signed in" {
		t.Errorf("a refusal reads as %v", err)
	}
}

// An agent is asked by a second agy beside it.
func TestAgyAgent(t *testing.T) {
	command := filepath.Join(t.TempDir(), "agy")
	said := `#!/bin/sh
[ "$*" = "usage --json" ] && echo '{"status":"SUCCESS","response":"Gemini Models\\tWeekly Limit Remaining\\t90%"}'
`
	if err := os.WriteFile(command, []byte(said), 0o700); err != nil {
		t.Fatal(err)
	}

	r := &Reader{Local: &upstream.Local{Dir: t.TempDir()}}

	for _, cr := range []config.Credential{
		{ID: "c1", Method: "cli", Driver: "agy", Command: command},
		{ID: "c2", Method: "acp", Command: command + " acp"},
	} {
		got := r.Again(t.Context(), config.Tracker{ID: cr.ID, Kind: "agy"}, &cr)
		if want := "Gemini Models, weekly 10/100 % @0"; got.Error != "" || show(got) != want {
			t.Errorf("%s: got %s, %q; want %s", cr.Method, show(got), got.Error, want)
		}
	}
}

func TestCodex(t *testing.T) {
	got, err := codex([]byte(`{"rateLimits":{"primary":{"usedPercent":1}},"rateLimitsByLimitId":{` +
		`"codex":{"primary":{"usedPercent":25,"windowDurationMins":300,"resetsAt":1798000000},` +
		`"secondary":{"usedPercent":60,"windowDurationMins":10080,"resetsAt":1798400000}},` +
		`"spark":{"limitName":"Spark","primary":{"usedPercent":3,"windowDurationMins":1440}}}}`))
	if err != nil {
		t.Fatal(err)
	}

	const want = "5 hours 25/100 % @1798000000000; 1 week 60/100 % @1798400000000; " +
		"Spark, 1 day 3/100 % @0"
	if show(got) != want {
		t.Errorf("got  %s\nwant %s", show(got), want)
	}

	for said, want := range map[string]bool{
		`"primary":{"usedPercent":0}`:                                                            true,
		`"primary":{"usedPercent":100}`:                                                          false,
		`"primary":{"usedPercent":0},"secondary":{"usedPercent":100}`:                            false,
		`"primary":{"usedPercent":0},"spendControlReached":true`:                                 false,
		`"primary":{"usedPercent":0},"rateLimitReachedType":"workspace_member_credits_depleted"`: false,
	} {
		if got, err := codex([]byte(`{"rateLimits":{` + said + `}}`)); err != nil || got.HasRoom != want {
			t.Errorf("%s has room: %v, %v", said, got.HasRoom, err)
		}
	}

	if _, err := codex([]byte(`{"rateLimits":{}}`)); err == nil {
		t.Error("an account without limits reads as one with figures")
	}
}

func TestScript(t *testing.T) {
	r := &Reader{Local: &upstream.Local{Dir: t.TempDir()}}
	cr := &config.Credential{ID: "c1", Method: "script", Env: "PLAN=Team"}

	tests := []struct {
		name, command, want, fails string
	}{
		{
			name: "what it prints is the reading, and it runs as the credential does",
			command: `echo "{\"plan\":\"$PLAN\",\"quotas\":` +
				`[{\"name\":\"Seats\",\"amount\":3,\"limit\":5,\"unit\":\"requests\"}]}"`,
			want: "Team; Seats 3/5 requests @0",
		},
		{name: "a failure says why", command: `echo "no such account" >&2; exit 1`,
			fails: "no such account"},
		{name: "and so does an answer that is no reading", command: `echo hello`,
			fails: "not what this kind reads"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := r.Again(t.Context(), config.Tracker{ID: "t1", Kind: "script", Command: tt.command}, cr)

			if got.Error != "" || tt.fails != "" {
				if tt.fails == "" || !strings.Contains(got.Error, tt.fails) {
					t.Errorf("it failed with %q, want %q", got.Error, tt.fails)
				}

				return
			}

			if show(got) != tt.want {
				t.Errorf("got  %s\nwant %s", show(got), tt.want)
			}
		})
	}
}
