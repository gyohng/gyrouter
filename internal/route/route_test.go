package route

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// fixture is three accounts, a few models over them, and a clock the test moves.
type fixture struct {
	t     *testing.T
	r     *Router
	cfg   *config.Config
	clock time.Time

	fails map[string]*Failure // by "<credential>/<upstream model>"; the rest answer
}

func newFixture(t *testing.T) *fixture {
	file, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	target := func(spec string) config.Target {
		if name, ok := strings.CutPrefix(spec, "use:"); ok {
			return config.Target{Use: name}
		}

		if rest, ok := strings.CutPrefix(spec, "park:"); ok {
			credential, model, _ := strings.Cut(rest, "/")
			return config.Target{Credential: credential, Model: model, Parked: true}
		}

		credential, model, _ := strings.Cut(spec, "/")

		return config.Target{Credential: credential, Model: model}
	}

	model := func(id, policy string, specs ...string) config.Model {
		m := config.Model{ID: id, Policy: policy}
		for _, spec := range specs {
			m.Targets = append(m.Targets, target(spec))
		}

		return m
	}

	err = file.Update(func(c *config.Config) error {
		for _, id := range []string{"a", "b", "c"} {
			c.Credentials = append(c.Credentials, config.Credential{
				ID: id, Name: id, Method: "http", APIs: []string{"chat"},
				BaseURL: "http://upstream.test/v1", Auth: "key",
			})
		}

		c.Credentials = append(c.Credentials, config.Credential{
			ID: "narrow", Name: "narrow", Method: "http", APIs: []string{"chat"},
			BaseURL: "http://upstream.test/v1", Auth: "key", Limit: 1,
		}, config.Credential{
			ID: "plan", Name: "plan", Method: "http", APIs: []string{"chat"},
			BaseURL: "http://upstream.test/v1", Auth: "key", Shared: true,
		}, config.Credential{
			ID: "away", Name: "away", Method: "http", APIs: []string{"chat"},
			BaseURL: "http://upstream.test/v1", Auth: "key", Parked: true,
		})

		base := c.Policies[0]
		base.Retries, base.Wait = 0, 0
		c.Policies = nil

		policies := []string{
			"default", "round-robin", "weighted", "random", "sticky", "least-busy", "retrying", "patient", "aside",
			"brief",
		}

		for _, id := range policies {
			p := base
			p.ID, p.Name = id, id

			switch id {
			case "round-robin", "weighted", "random", "sticky", "least-busy":
				p.Strategy = id
			case "retrying":
				p.Retries = 1
			case "patient":
				p.Backoff, p.Wait = config.Duration(30*time.Millisecond), config.Duration(time.Second)
			case "aside":
				p.ProbeAside = true
			case "brief":
				p.Attempts = 2
			}

			c.Policies = append(c.Policies, p)
		}

		c.Models = []config.Model{
			model("one", "", "a/m", "b/m"),
			model("other", "", "a/other"),
			model("two", "", "b/m", "c/m"),
			model("combo", "", "use:one", "use:two"),
			model("spread", "round-robin", "a/m", "b/m", "c/m"),
			model("spread-parked", "round-robin", "park:a/m", "b/m", "c/m"),
			model("weighted", "weighted", "a/m", "park:b/other", "b/m", "c/m"),
			model("random", "random", "a/m", "park:b/other", "b/m", "c/m"),
			model("stuck", "sticky", "a/m", "b/m", "c/m"),
			model("stubborn", "retrying", "a/m", "b/m"),
			model("waits", "patient", "a/m"),
			model("limited", "", "narrow/m", "b/m"),
			model("aside", "aside", "a/m", "b/m"),
			model("alone", "aside", "a/m"),
			model("parked", "", "park:a/m", "b/m"),
			model("leave", "", "away/m", "b/m"),
			model("nobody", "", "away/m", "park:a/m"),
			model("least-away", "least-busy", "use:leave", "use:other"),
			model("least", "least-busy", "a/m", "b/m"),
			model("least-combo", "least-busy", "use:other", "use:two"),
			model("planned", "", "plan/m", "b/m"),
			model("planned-other", "", "plan/other"),
			model("plans", "", "plan/m", "plan/other"),
			model("brief", "brief", "a/m", "b/m", "c/m"),
		}

		for i := range c.Models {
			if c.Models[i].ID == "weighted" {
				c.Models[i].Targets[0].Weight = 3
			}
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	f := &fixture{
		t:     t,
		r:     New(),
		cfg:   file.Snapshot(),
		clock: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
		fails: map[string]*Failure{},
	}
	f.r.now = func() time.Time { return f.clock }

	return f
}

// ask walks the model and returns the targets attempted, in order, and how it ended.
func (f *fixture) ask(model string) (string, *Failure) {
	return f.askBy(f.r.Walk, model)
}

type walker func(
	context.Context, *config.Config, *config.Model, func() string, Try, Pass,
) *Failure

func (f *fixture) askBy(walk walker, model string) (string, *Failure) {
	var trail []string

	end := walk(f.t.Context(), f.cfg, f.cfg.Model(model), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			trail = append(trail, l.key())

			return f.fails[l.key()]
		}, nil)

	return strings.Join(trail, " "), end
}

func (f *fixture) expect(model, trail string, class Class) *Failure {
	f.t.Helper()

	got, end := f.ask(model)

	var ended Class
	if end != nil {
		ended = end.Class
	}

	if got != trail || ended != class {
		f.t.Fatalf("%s: tried [%s] and ended %q; want [%s] and %q", model, got, ended, trail, class)
	}

	return end
}

func TestFailover(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}

	f.expect("one", "a/m b/m", "")
	f.expect("one", "b/m", "") // a is cooling down

	f.clock = f.clock.Add(3 * time.Second)
	f.expect("one", "a/m b/m", "") // its two seconds are over, and it fails the probe

	f.clock = f.clock.Add(3 * time.Second)
	f.expect("one", "b/m", "") // four seconds this time

	f.clock = f.clock.Add(2 * time.Second)
	delete(f.fails, "a/m")
	f.expect("one", "a/m", "")
}

func TestInsist(t *testing.T) {
	f := newFixture(t)
	insist := func(model, trail string, answers bool) {
		t.Helper()
		f.clock = f.clock.Add(time.Second)

		got, end := f.askBy(f.r.Insist, model)
		if got != trail || (end == nil) != answers {
			t.Fatalf("a test of %s tried [%s] and ended %+v", model, got, end)
		}
	}

	f.fails["a/m"] = &Failure{Class: Quota}
	insist("one", "a/m b/m", true)
	insist("one", "b/m", true) // what is free answers, and what cools is left alone

	f.fails["b/m"], f.fails["c/m"] = &Failure{Class: Quota}, &Failure{Class: Quota}
	f.expect("two", "b/m c/m", Quota)
	f.expect("combo", "", RateLimit)
	insist("combo", "a/m b/m c/m", false)

	delete(f.fails, "a/m")
	insist("combo", "a/m", true)
	f.expect("two", "", RateLimit) // the ones it did not come to are cooling still

	f.expect("one", "a/m", "")
	insist("alone", "a/m", true)

	// What a test finds spent it does not ask again through another of the account's models.
	f.fails["plan/m"] = &Failure{Class: Quota}
	insist("plans", "plan/m", false)
	insist("plans", "plan/m", false)
}

// A request that may wait has the account a test is bringing back.
func TestWaitForATest(t *testing.T) {
	f := newFixture(t)
	f.r.now = time.Now
	f.r.Restore([]Cooling{{Key: "a/m", Class: Quota, Until: time.Now().Add(time.Hour)}}, nil)

	asked, done := make(chan bool), make(chan bool)

	go func() {
		defer close(done)

		f.r.Insist(t.Context(), f.cfg, f.cfg.Model("waits"), func() string { return "" },
			func(context.Context, Leaf) *Failure {
				close(asked)
				time.Sleep(200 * time.Millisecond)

				return nil
			}, nil)
	}()

	<-asked
	f.expect("waits", "a/m", "")
	<-done
}

func TestAnswered(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}

	f.expect("one", "a/m b/m", "")

	_, answered := f.r.State()
	if len(answered) != 1 || !answered["b/m"].Equal(f.clock) {
		t.Fatalf("answered %v; want b/m at %v alone", answered, f.clock)
	}
}

func TestRefusalCoolsNothing(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Request, Status: 400}
	f.fails["b/m"] = &Failure{Class: Server, Status: 500}

	// The refusal is what the client can act on, though the server error came last.
	if end := f.expect("one", "a/m b/m", Request); end.Status != 400 {
		t.Errorf("status %d", end.Status)
	}

	f.expect("one", "a/m", Request) // a was not benched; b was
}

func TestAuthCoolsTheCredential(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Auth, Status: 401, Error: dialect.Error{Message: "bad key."}}

	f.expect("one", "a/m b/m", "")

	end := f.expect("other", "", RateLimit) // another model of the same account
	if end.Code != "all_targets_cooling" || end.Wait != 5*time.Minute {
		t.Errorf("got %q, back in %v", end.Code, end.Wait)
	}
	if end.Message != "other cannot answer now: bad key; it is tried again in 5m0s" {
		t.Errorf("said %q", end.Message)
	}
}

// A client is told to give up only where none of the targets may be back by itself soon.
func TestLasting(t *testing.T) {
	tests := []struct {
		a, b Failure
		want bool
	}{
		{Failure{Class: Quota}, Failure{Class: Auth}, true},
		{Failure{Class: Quota, Wait: 72 * time.Hour}, Failure{Class: NotFound}, true},
		{Failure{Class: Quota, Wait: time.Minute}, Failure{Class: Auth}, false},
		{Failure{Class: Quota}, Failure{Class: RateLimit}, false},
	}

	for _, tt := range tests {
		f := newFixture(t)
		f.fails["a/m"], f.fails["b/m"] = &tt.b, &tt.a

		// As they fail, and then while they cool down.
		for _, tried := range []string{"a/m b/m", ""} {
			class := RateLimit
			if tried != "" {
				class = tt.a.Class
			}

			if end := f.expect("one", tried, class); end.Lasting != tt.want {
				t.Errorf("%s in %v and %s: lasting is %v", tt.a.Class, tt.a.Wait, tt.b.Class, end.Lasting)
			}
		}
	}
}

func TestStatedWaitIsProbed(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Quota, Wait: 72 * time.Hour}

	f.expect("one", "a/m b/m", "")

	f.clock = f.clock.Add(4 * time.Minute)
	f.expect("one", "b/m", "")

	f.clock = f.clock.Add(2 * time.Minute) // three days were stated; five minutes is the probe
	f.expect("one", "a/m b/m", "")
}

func TestRestore(t *testing.T) {
	before := newFixture(t)
	before.fails["a/m"] = &Failure{Class: Quota, Message: "balance has run out"}
	before.expect("one", "a/m b/m", "")

	cooling, answered := before.r.State()

	f := newFixture(t)
	f.r.Restore(cooling, answered)

	if _, got := f.r.State(); !got["b/m"].Equal(before.clock) {
		t.Errorf("answered before the restart: %v", got)
	}

	f.expect("one", "b/m", "") // a run that starts again still leaves a alone

	f.clock = f.clock.Add(5 * time.Minute)
	f.expect("one", "a/m", "") // probed, and it answered

	if cooling, _ := f.r.State(); len(cooling) != 0 {
		t.Errorf("still cooling: %+v", cooling)
	}
}

func TestRenewed(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Quota, Wait: 72 * time.Hour}
	f.fails["b/m"] = &Failure{Class: Auth}
	f.expect("one", "a/m b/m", "auth")

	left := func() (keys string) {
		cooling, _ := f.r.State()
		for _, c := range cooling {
			keys += c.Key + " "
		}

		return keys
	}

	f.r.Renewed("a", f.clock.Add(-time.Second))
	if got := left(); got != "a/m b " {
		t.Errorf("after a reading older than the refusal: %q", got)
	}

	f.r.Renewed("a", f.clock.Add(time.Second))
	f.r.Renewed("b", f.clock.Add(time.Second))
	if got := left(); got != "b " {
		t.Errorf("after a newer one: %q", got)
	}
}

func TestComboTriesATargetOnce(t *testing.T) {
	f := newFixture(t)
	for _, key := range []string{"a/m", "b/m", "c/m"} {
		f.fails[key] = &Failure{Class: Overloaded}
	}

	f.expect("combo", "a/m b/m c/m", Overloaded)
}

func TestRoundRobin(t *testing.T) {
	f := newFixture(t)
	f.fails["b/m"] = &Failure{Class: Request}

	f.expect("spread", "a/m", "")
	f.expect("spread", "b/m c/m", "")
	f.expect("spread", "c/m", "")
	f.expect("spread", "a/m", "")

	// A parked target takes no turn of its own.
	f = newFixture(t)
	for _, want := range []string{"b/m", "c/m", "b/m", "c/m"} {
		f.expect("spread-parked", want, "")
	}
}

func TestWeighted(t *testing.T) {
	f := newFixture(t)

	for range 2 {
		for _, want := range []string{"a/m", "b/m", "a/m", "c/m", "a/m"} {
			f.expect("weighted", want, "")
		}
	}

	// What fails falls to the next in the list, whatever its weight.
	f.fails["a/m"] = &Failure{Class: Request}
	f.expect("weighted", "a/m b/m", "")

	// New weights begin anew, with nothing to make up for from the old ones.
	f = newFixture(t)
	m := f.cfg.Model("weighted")

	weigh := func(a int) {
		m.Targets = slices.Clone(m.Targets)
		m.Targets[0].Weight = a
	}

	weigh(90)
	for range 4 {
		f.expect("weighted", "a/m", "")
	}

	weigh(1)
	for _, want := range []string{"a/m", "b/m", "c/m", "a/m", "b/m", "c/m"} {
		f.expect("weighted", want, "")
	}
}

func TestRandom(t *testing.T) {
	f := newFixture(t)
	started := map[string]int{}

	for range 300 {
		trail, _ := f.ask("random")
		started[trail]++
	}

	for _, key := range []string{"a/m", "b/m", "c/m"} {
		if started[key] < 50 {
			t.Errorf("of 300 requests %d started at %s", started[key], key)
		}
	}

	if len(started) != 3 {
		t.Errorf("requests started at %v", started)
	}
}

func TestSticky(t *testing.T) {
	f := newFixture(t)

	first := func(session string) string {
		var got string

		f.r.Walk(t.Context(), f.cfg, f.cfg.Model("stuck"), func() string { return session },
			func(ctx context.Context, l Leaf) *Failure {
				got = l.key()
				return nil
			}, nil)

		return got
	}

	var seen []string

	for _, session := range []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"} {
		if first(session) != first(session) {
			t.Fatalf("session %q moved", session)
		}

		seen = append(seen, first(session))
	}

	slices.Sort(seen)
	if len(slices.Compact(seen)) < 2 {
		t.Errorf("six sessions all landed on %s", seen[0])
	}
}

func TestRetries(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Network}

	f.expect("stubborn", "a/m a/m b/m", "")
}

func TestFinalFailureEndsTheWalk(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Network, Final: true}

	f.expect("stubborn", "a/m", Network)
}

func TestCancelled(t *testing.T) {
	f := newFixture(t)

	ctx, cancel := context.WithCancel(t.Context())

	var tries int

	end := f.r.Walk(ctx, f.cfg, f.cfg.Model("one"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			tries++
			cancel()

			return &Failure{Class: Network}
		}, nil)

	if tries != 1 || end.Class != Cancelled {
		t.Errorf("%d tries, ended %s", tries, end.Class)
	}

	f.expect("one", "a/m", "") // a client that leaves benches nobody
}

func TestOneRequestProbes(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}
	f.expect("one", "a/m b/m", "")

	f.clock = f.clock.Add(3 * time.Second)
	delete(f.fails, "a/m")

	var during string

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("one"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			during, _ = f.ask("one") // a second request, while this one probes a
			return nil
		}, nil)

	if during != "b/m" {
		t.Errorf("the second request tried [%s]", during)
	}

	f.expect("one", "a/m", "")
}

// TestAnswering is a probe whose answer has begun: the target is free before its end.
func TestAnswering(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}
	f.expect("one", "a/m b/m", "")

	f.clock = f.clock.Add(3 * time.Second)
	delete(f.fails, "a/m")

	var during string

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("one"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			f.r.Answering(l)
			during, _ = f.ask("one")

			return nil
		}, nil)

	if during != "a/m" {
		t.Errorf("the second request tried [%s]", during)
	}
}

// TestBrokenOff is of an account whose answers begin and then break off: it fails as often as
// one that does not answer, and is left alone for longer each time.
func TestBrokenOff(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Network}
	f.expect("one", "a/m b/m", "")

	f.clock = f.clock.Add(3 * time.Second)

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("one"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			f.r.Answering(l)
			return &Failure{Class: Network, Final: true}
		}, nil)

	f.clock = f.clock.Add(3 * time.Second) // past the first wait, and short of the second
	f.expect("one", "b/m", "")
}

// TestLateNews is what an attempt that was under way when a cooldown was booked says of it:
// nothing new, whether it answers or fails. The cooldown stays, and ends when it was to.
func TestLateNews(t *testing.T) {
	cases := []struct {
		name string
		late *Failure // how the earlier attempt ends
	}{
		{name: "a long answer does not end a cooldown booked during it"},
		{name: "a failure on its way already does not count twice",
			late: &Failure{Class: RateLimit}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)

			f.r.Walk(t.Context(), f.cfg, f.cfg.Model("other"), func() string { return "" },
				func(ctx context.Context, l Leaf) *Failure {
					f.clock = f.clock.Add(time.Second)
					f.fails["a/other"] = &Failure{Class: RateLimit}
					f.expect("other", "a/other", RateLimit) // books a 2s cooldown

					return c.late
				}, nil)

			f.expect("other", "", RateLimit) // still cooling, whatever the first one said

			f.clock = f.clock.Add(2 * time.Second) // the backoff of one failure, not of two
			delete(f.fails, "a/other")
			f.expect("other", "a/other", "")
		})
	}
}

func TestLimit(t *testing.T) {
	f := newFixture(t)

	var during string

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("limited"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			during, _ = f.ask("limited")
			return nil
		}, nil)

	if during != "b/m" {
		t.Errorf("the second request tried [%s]", during)
	}

	f.expect("limited", "narrow/m", "")
}

// A target's limit is of its model alone: the account's others go on.
func TestTargetLimit(t *testing.T) {
	f := newFixture(t)
	f.cfg.Model("one").Targets[0].Limit = 1

	var same, other string

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("one"), func() string { return "" },
		func(context.Context, Leaf) *Failure {
			same, _ = f.ask("one")
			other, _ = f.ask("other")

			return nil
		}, nil)

	if same != "b/m" || other != "a/other" {
		t.Errorf("the second request tried [%s], and one for another model [%s]", same, other)
	}

	f.expect("one", "a/m", "")
}

func TestParked(t *testing.T) {
	f := newFixture(t)
	f.expect("parked", "b/m", "")
	f.expect("leave", "b/m", "")
	f.expect("least-away", "b/m", "")

	if end := f.expect("nobody", "", RateLimit); !strings.Contains(end.Message, "is parked") {
		t.Errorf("with every target parked it says %q", end.Message)
	}

	cooling := []Cooling{{Key: "a"}, {Key: "a/m"}, {Key: "a/gone"}, {Key: "away"}, {Key: "away/m"}, {Key: "gone"}}
	if left := Asked(f.cfg, cooling); len(left) != 2 || left[0].Key != "a" || left[1].Key != "a/m" {
		t.Errorf("still asked, of those cooling down: %+v", left)
	}
}

func TestLeastBusy(t *testing.T) {
	f := newFixture(t)

	var during string

	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("least"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			during, _ = f.ask("least")
			return nil
		}, nil)

	if during != "b/m" {
		t.Errorf("beside a request on a, the next tried [%s]", during)
	}

	f.expect("least", "a/m", "") // nothing in flight: the list's order

	// A model a combo uses is as busy as the least busy of its own targets.
	f.r.Walk(t.Context(), f.cfg, f.cfg.Model("other"), func() string { return "" },
		func(ctx context.Context, l Leaf) *Failure {
			during, _ = f.ask("least-combo")
			return nil
		}, nil)

	if during != "b/m" {
		t.Errorf("beside a request on a, the combo tried [%s]", during)
	}
}

func TestLoad(t *testing.T) {
	f := newFixture(t)
	f.r.busy["c"] = 1
	f.r.cooling["b/m"] = &cooldown{until: f.clock.Add(time.Minute)}

	// two is b, idle but cooling, and c, busy: it can be tried only on c.
	if n := f.r.load(f.cfg, &config.Target{Use: "two"}); n != 1 {
		t.Errorf("two counts %d in flight", n)
	}
}

func TestSharedLimit(t *testing.T) {
	f := newFixture(t)
	f.fails["plan/m"] = &Failure{Class: Quota}
	f.fails["a/m"] = &Failure{Class: Quota}

	f.expect("planned", "plan/m b/m", "")
	f.expect("planned-other", "", RateLimit) // the plan's quota is every model's

	f.expect("one", "a/m b/m", "")
	f.expect("other", "a/other", "") // a's limits are each model's own
}

func TestAttempts(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: Server}
	f.fails["b/m"] = &Failure{Class: Server}

	f.expect("brief", "a/m b/m", Server) // c is never reached

	if n := f.r.busy["c"]; n != 0 {
		t.Errorf("c, never tried, is left %d busy", n)
	}

	// Nor is a client told to give up, or to wait for a and b: asked again, c may answer.
	f = newFixture(t)
	f.fails["a/m"] = &Failure{Class: Quota}
	f.fails["b/m"] = &Failure{Class: Quota}

	if end := f.expect("brief", "a/m b/m", Quota); end.Lasting || end.Wait != time.Second {
		t.Errorf("with c untried, lasting is %v and the wait %v", end.Lasting, end.Wait)
	}
	f.expect("brief", "c/m", "")

	// A refusal does not count against the cap.
	f = newFixture(t)
	f.fails["a/m"] = &Failure{Class: Request}
	f.fails["b/m"] = &Failure{Class: Server}
	f.expect("brief", "a/m b/m c/m", "")

	// With its tries spent, a request does not wait for a target it may not ask.
	f = newFixture(t)
	f.fails["b/m"] = &Failure{Class: Server}
	f.fails["c/m"] = &Failure{Class: Server}
	f.r.Restore([]Cooling{{Key: "a/m", Class: Quota, Until: f.clock.Add(time.Minute)}}, nil)
	f.cfg.Policy("brief").Wait = config.Duration(time.Hour)
	f.expect("brief", "b/m c/m", Server)
}

func TestWait(t *testing.T) {
	f := newFixture(t)
	f.r.now = time.Now

	f.fails["a/m"] = &Failure{Class: Server}
	f.expect("waits", "a/m", Server)

	delete(f.fails, "a/m")

	began := time.Now()
	f.expect("waits", "a/m", "") // cooling for 30ms, and the policy waits up to a second

	if waited := time.Since(began); waited < 20*time.Millisecond || waited > 500*time.Millisecond {
		t.Errorf("waited %v", waited)
	}
}

// A limit that lifts while a request waits is asked again, as often as the wait allows.
func TestWaitForLimit(t *testing.T) {
	f := newFixture(t)
	f.r.now = time.Now
	m := f.cfg.Model("one")
	m.Policy = "patient"

	ask := func(class Class, limited int) (asked int, end *Failure) {
		end = f.r.Walk(t.Context(), f.cfg, m, func() string { return "" },
			func(context.Context, Leaf) *Failure {
				if asked++; asked <= limited {
					return &Failure{Class: class}
				}

				return nil
			}, nil)

		return asked, end
	}

	for _, class := range []Class{RateLimit, Overloaded} {
		if asked, end := ask(class, 3); asked != 4 || end != nil {
			t.Errorf("%s: asked %d times, and ended in %v", class, asked, end)
		}
	}

	f.cfg.Policy("patient").Wait = config.Duration(100 * time.Millisecond)

	asked, end := ask(RateLimit, 1000)
	if asked < 3 || asked > 8 || end == nil || end.Class != RateLimit || end.Wait <= 0 || end.Lasting {
		t.Errorf("asked %d times, and ended in %+v", asked, end)
	}

	f.r.Reset("a")
	f.r.Reset("b")
	f.cfg.Policy("patient").Backoff = 0

	if asked, _ := ask(RateLimit, 1000); asked != 2 {
		t.Errorf("with no backoff, asked %d times", asked)
	}
}

// A request that waits for a cooldown goes on soon after it is lifted by hand.
func TestWaitForReset(t *testing.T) {
	f := newFixture(t)
	f.r.now = time.Now
	f.cfg.Policy("patient").Wait = config.Duration(time.Minute)
	f.r.Restore([]Cooling{{Key: "a/m", Class: Quota, Until: time.Now().Add(20 * time.Second)}}, nil)

	time.AfterFunc(100*time.Millisecond, func() { f.r.Reset("a/m") })

	began := time.Now()
	f.expect("waits", "a/m", "")

	if waited := time.Since(began); waited > 5*time.Second {
		t.Errorf("waited %v", waited)
	}
}

// A request waits for a busy credential as long as the policy says, not for one look.
func TestWaitForBusy(t *testing.T) {
	f := newFixture(t)
	f.r.now = time.Now
	f.cfg.Policy("patient").Wait = config.Duration(900 * time.Millisecond)

	narrow := f.cfg.Credential("narrow")
	m := f.cfg.Model("waits")
	m.Targets[0].Credential = narrow.ID

	claim, _, _ := f.r.take(Leaf{Model: m, Target: &m.Targets[0], Credential: narrow}, time.Time{})
	time.AfterFunc(600*time.Millisecond, func() {
		f.r.give(Leaf{Model: m, Target: &m.Targets[0], Credential: narrow}, claim, nil)
	})

	f.expect("waits", "narrow/m", "")
}

// settled waits for the router to say so of a cooldown, as a probe aside ends on its own.
func (f *fixture) settled(cond func(c *cooldown) bool) {
	f.t.Helper()

	for range 200 {
		f.r.mu.Lock()
		done := cond(f.r.cooling["a/m"])
		f.r.mu.Unlock()

		if done {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	f.t.Fatal("the probe aside never settled")
}

func TestProbeAside(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}
	f.expect("aside", "a/m b/m", "")

	f.clock = f.clock.Add(3 * time.Second)
	delete(f.fails, "a/m")

	release, probed := make(chan struct{}), make(chan string, 1)
	f.r.Probe = func(ctx context.Context, l Leaf) *Failure {
		probed <- l.key()
		<-release

		return f.fails[l.key()]
	}

	f.expect("aside", "b/m", "") // a is due, and probed beside the request, which b answers
	if got := <-probed; got != "a/m" {
		t.Fatalf("probed %s", got)
	}

	f.expect("aside", "b/m", "") // the probe is still out

	close(release)
	f.settled(func(c *cooldown) bool { return c == nil })

	f.expect("aside", "a/m", "")
}

func TestProbeAsideAlone(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}
	f.expect("alone", "a/m", RateLimit)

	f.clock = f.clock.Add(3 * time.Second)
	delete(f.fails, "a/m")

	f.r.Probe = func(ctx context.Context, l Leaf) *Failure { return nil }

	f.expect("alone", "a/m", "") // nothing else to try: the walk waits for its probe, then asks a
}

func TestProbeAsideRefused(t *testing.T) {
	f := newFixture(t)
	f.fails["a/m"] = &Failure{Class: RateLimit}
	f.expect("aside", "a/m b/m", "")

	f.clock = f.clock.Add(3 * time.Second)

	probes := 0
	f.r.Probe = func(ctx context.Context, l Leaf) *Failure {
		probes++
		return &Failure{Class: Request}
	}

	f.expect("aside", "b/m", "")
	f.settled(func(c *cooldown) bool { return c.inline && !c.probing })

	f.expect("aside", "a/m b/m", "") // the request probes a itself now, and a is still limited

	if probes != 1 {
		t.Errorf("probed aside %d times", probes)
	}
}

// say asks a model as part of a conversation.
func (f *fixture) say(model, session, want string) {
	f.t.Helper()

	by := func(
		ctx context.Context, cfg *config.Config, m *config.Model, _ func() string, try Try, pass Pass,
	) *Failure {
		return f.r.Walk(ctx, cfg, m, func() string { return session }, try, pass)
	}

	if got, _ := f.askBy(by, model); got != want {
		f.t.Fatalf("%s: tried [%s], want [%s]", session, got, want)
	}
}

// A conversation stays with the target that answered it, and moves only when that one fails.
func TestKeep(t *testing.T) {
	f := newFixture(t)

	say := func(session, want string) {
		t.Helper()
		f.say("spread", session, want)
	}

	say("x", "a/m")
	say("x", "a/m")
	say("y", "b/m")
	say("x", "a/m")

	// It moves off a limit, takes the turn of a new one, and does not go back.
	f.fails["a/m"] = &Failure{Class: RateLimit}
	say("x", "a/m b/m")
	delete(f.fails, "a/m")
	f.clock = f.clock.Add(time.Minute)
	say("x", "b/m")
	say("z", "c/m")

	// One that broke off is not gone back to, though its short cooldown is over by then.
	f.fails["c/m"] = &Failure{Class: Server, Final: true}
	say("z", "c/m")
	delete(f.fails, "c/m")
	f.clock = f.clock.Add(time.Minute)
	say("z", "a/m") // whose turn it is

	// After an hour its cache is gone, and it is as good as new.
	f.clock = f.clock.Add(2 * time.Hour)
	say("x", "b/m")

	f.cfg.Policy("round-robin").Roam = true
	say("x", "c/m")
	say("x", "a/m")
}

// Failover goes back to its first target, unless it is to leave a conversation where it is.
func TestStay(t *testing.T) {
	for _, tt := range []struct {
		stay        bool
		then, after string // where x goes with a back, and with b failing as well
	}{
		{false, "a/m", "a/m"},
		{true, "b/m", "b/m a/m"},
	} {
		f := newFixture(t)
		f.cfg.Policy("default").Stay = tt.stay

		m := f.cfg.Model("one")
		m.Targets = append(m.Targets, config.Target{Credential: "c", Model: "m"})

		f.fails["a/m"] = &Failure{Class: RateLimit}
		f.say("one", "x", "a/m b/m")

		delete(f.fails, "a/m")
		f.clock = f.clock.Add(time.Minute)
		f.say("one", "x", tt.then)
		f.say("one", "y", "a/m")

		f.fails["b/m"] = &Failure{Class: RateLimit}
		f.say("one", "x", tt.after)
	}
}
