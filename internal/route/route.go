// Package route decides which upstream a request goes to, and remembers which ones are
// limited or down.
package route

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// Leaf is a credential target as the walk reaches it.
type Leaf struct {
	Model      *config.Model // the model whose target it is
	Target     *config.Target
	Credential *config.Credential
	Policy     *config.Policy
}

func (l Leaf) key() string { return l.Credential.ID + "/" + l.Target.Model }

// Try makes one attempt at a leaf. Nil means the client has its answer.
type Try func(ctx context.Context, l Leaf) *Failure

// Pass is told of a leaf the walk goes past without asking it, the first time it does: what it
// cools down for, or no class when it is only busy, and how long it is left alone.
type Pass func(l Leaf, why Class, left time.Duration)

type Router struct {
	// Changed, when set, is called after a cooldown starts or ends.
	Changed func()

	// Probe sends a cooled target a small prompt of its own, for policies that probe aside.
	Probe Try

	now func() time.Time

	mu       sync.Mutex
	cooling  map[string]*cooldown // by "<credential>/<upstream model>", and by credential
	busy     map[string]int       // requests in flight, by the same
	turn     map[string]int       // where round-robin starts next, by model
	owed     map[string]*debts    // of weighted turns, by model
	answered map[string]time.Time // when each target last answered, by its key
	kept     map[uint64]place     // where each conversation was answered last, by its hash
	swept    time.Time            // when the old ones of those were last thrown out
}

// place is the target that answered a conversation, which has its prompt cached for a while.
type place struct {
	target string
	at     time.Time
}

// keeps is how long a conversation that says nothing is still kept on its target: as long as
// the longest prompt caches last.
const keeps = time.Hour

// debts are what weighted turns owe each target, for as long as targets and weights stay.
type debts struct {
	targets []config.Target
	owed    []int
}

type cooldown struct {
	until   time.Time
	fails   int
	probing bool      // a request is finding out whether it is over
	inline  bool      // a probe aside was refused as a request: requests probe it instead
	booked  time.Time // when the last failure was booked

	class   Class
	message string
	reset   time.Time // when the upstream said the limit really lifts
}

func New() *Router {
	return &Router{
		now:      time.Now,
		cooling:  map[string]*cooldown{},
		busy:     map[string]int{},
		turn:     map[string]int{},
		owed:     map[string]*debts{},
		answered: map[string]time.Time{},
		kept:     map[uint64]place{},
	}
}

// Walk tries the model's targets in its policy's order until one answers. It returns nil
// once one has, and otherwise the failure that says most; that failure's Wait is when a
// target that was skipped comes back.
func (r *Router) Walk(
	ctx context.Context, cfg *config.Config, m *config.Model, session func() string, try Try, pass Pass,
) *Failure {
	w := &walk{
		r: r, cfg: cfg, session: session, try: try, pass: pass,
		tried: map[string]bool{}, passed: map[string]bool{},
	}
	return w.run(ctx, m)
}

// Insist is Walk for a test: once nothing free has answered, it asks what is cooling down
// too. An answer ends the cooldown, as a probe's does.
func (r *Router) Insist(
	ctx context.Context, cfg *config.Config, m *config.Model, session func() string, try Try, pass Pass,
) *Failure {
	w := &walk{
		r: r, cfg: cfg, session: session, try: try, pass: pass,
		tried: map[string]bool{}, passed: map[string]bool{}, asked: r.now(),
	}
	return w.run(ctx, m)
}

func (w *walk) run(ctx context.Context, m *config.Model) *Failure {
	r, policy := w.r, w.cfg.Policy(m.Policy)
	w.most = policy.Attempts

	var deadline time.Time

	for {
		w.soonest, w.why, w.isPassing, w.isFull = time.Time{}, reason{}, false, true
		if w.model(ctx, m) {
			return w.end
		}

		if w.most > 0 && w.spent >= w.most {
			break
		}

		// Nothing else answered: what was probed aside may be back.
		if w.joined(ctx) {
			continue
		}

		if w.asked.After(w.past) {
			w.past, w.inline = w.asked, true
			continue
		}

		// What was skipped may be back soon enough to be worth waiting for. A busy one is
		// looked at every so often until then, and so is a cooldown: it can be lifted early.
		now := r.now()
		if deadline.IsZero() {
			deadline = now.Add(time.Duration(policy.Wait))
		}

		if w.soonest.IsZero() || w.soonest.After(deadline) {
			break
		}

		if !sleep(ctx, min(w.soonest.Sub(now), time.Second)) {
			return &Failure{Class: Cancelled}
		}
	}

	left := max(w.soonest.Sub(r.now()), time.Second).Round(time.Second)

	message := fmt.Sprintf("every upstream of %s is cooling down or busy", m.ID)
	switch {
	case w.soonest.IsZero():
		message = fmt.Sprintf("every upstream of %s is parked", m.ID)
	case w.isFull:
		message = fmt.Sprintf("every account of %s is at its limit of concurrent requests", m.ID)
	case w.why.message != "":
		why := strings.TrimRight(w.why.message, ". \n")
		message = fmt.Sprintf("%s cannot answer now: %s; it is tried again in %s", m.ID, why, left)
	}

	f := Failure{Class: RateLimit, Lasting: !w.isPassing, Error: dialect.Error{
		Type: "rate_limit_error", Code: "all_targets_cooling", Message: message,
	}}
	switch w.why.class {
	case Overloaded, Server, Network:
		f.Class = w.why.class // the client has not asked too much
	}

	if w.last != nil {
		f = *w.last
	}

	if w.refusal != nil {
		f = *w.refusal
		if f.Unfit && w.why.message != "" {
			f.Message += fmt.Sprintf("; another upstream of %s, which may, is tried again in %s", m.ID, left)
		}
	}

	// Codex gives up at once on a limit that does not say when it lifts.
	soonest := w.soonest
	if f.Class == RateLimit || f.Class == Quota {
		soonest = earlier(soonest, w.back)
		f.Lasting = !w.isPassing && !w.isBack
	}

	f.Wait = 0
	if !soonest.IsZero() {
		f.Wait = max(soonest.Sub(r.now()), time.Second)
	}

	return &f
}

// earlier is the first of two times, where zero is none.
func earlier(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}

	return a
}

// walk is one request finding its upstream.
type walk struct {
	r       *Router
	cfg     *config.Config
	session func() string
	try     Try
	pass    Pass

	tried   map[string]bool // a target reachable through two branches is attempted once, a limited one again
	passed  map[string]bool // and told of once, when it is passed over
	most    int             // the targets it may try; 0 for all
	spent   int             // the targets tried that did more than refuse the request
	refusal *Failure        // the first refusal of the request itself
	last    *Failure
	soonest time.Time // when the first target that was skipped comes back
	why     reason    // what that one failed with; empty when it is only busy
	back    time.Time // when the first of those that were tried and failed does
	end     *Failure  // what stopped the walk; nil for an answer

	isPassing bool // one that was skipped may be back by itself before long
	isBack    bool // or one that was tried and failed
	isFull    bool // those skipped are only at their limits, and none is cooling

	aside  []chan struct{} // probes the walk started beside it, closed as each ends
	inline bool            // they have been waited for: a target still due is probed here

	asked time.Time // when a test began, which asks what cooled before it too; zero for a request
	past  time.Time // the same, once the test has come to that
}

// model walks m's targets and reports whether the walk is over.
func (w *walk) model(ctx context.Context, m *config.Model) bool {
	policy := w.cfg.Policy(m.Policy)

	for _, i := range w.r.order(w.cfg, m, policy, w.session) {
		t := &m.Targets[i]

		isOver := false

		if t.Use != "" {
			isOver = w.model(ctx, w.cfg.Model(t.Use))
		} else {
			l := Leaf{Model: m, Target: t, Credential: w.cfg.Credential(t.Credential), Policy: policy}
			isOver = !w.tried[l.key()] && w.attempt(ctx, l)
		}

		if isOver {
			if w.end == nil && isKeeping(policy) {
				w.r.keep(m, t, w.session())
			}

			return true
		}
	}

	return false
}

// isKeeping tells the policies that leave a conversation where it was answered. Failover means to
// go back to its first target and does it only when told, and sticky goes by the conversation as
// it is.
func isKeeping(p *config.Policy) bool {
	switch p.Strategy {
	case "failover":
		return p.Stay
	case "sticky":
		return false
	}

	return !p.Roam
}

// hash stands for a conversation with a model: its session may be a whole prompt.
func hash(m *config.Model, session string) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, m.ID, " ", session)

	return h.Sum64()
}

func placed(t *config.Target) string { return t.Use + " " + t.Credential + "/" + t.Model }

// keep notes which of m's targets answered a conversation.
func (r *Router) keep(m *config.Model, t *config.Target, session string) {
	if session == "" {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	r.kept[hash(m, session)] = place{placed(t), now}

	if now.Sub(r.swept) > keeps {
		r.swept = now
		maps.DeleteFunc(r.kept, func(_ uint64, p place) bool { return now.Sub(p.at) > keeps })
	}
}

// keeper is which of m's live targets has a conversation, or -1: none does, or it failed and
// has not answered since, and then the strategy picks another.
func (r *Router) keeper(m *config.Model, live []int, session string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	p := r.kept[hash(m, session)]
	if r.now().Sub(p.at) > keeps {
		return -1
	}

	return slices.IndexFunc(live, func(i int) bool {
		t := &m.Targets[i]
		hasFailed := r.cooling[t.Credential+"/"+t.Model] != nil || r.cooling[t.Credential] != nil

		return placed(t) == p.target && !hasFailed
	})
}

func (w *walk) goPast(l Leaf, why Class, left time.Duration) {
	if w.pass == nil || w.passed[l.key()] {
		return
	}

	w.passed[l.key()] = true
	w.pass(l, why, left)
}

// later notes when a leaf may be asked, and why not now.
func (w *walk) later(until time.Time, why reason) {
	if w.soonest.IsZero() || until.Before(w.soonest) {
		w.soonest, w.why = until, why
	}

	w.isPassing = w.isPassing || !why.isLasting
	w.isFull = w.isFull && why.class == ""
}

// attempt tries one leaf, again after a dropped connection or a server error — one of
// those should not bench an account — and reports whether the walk is over.
func (w *walk) attempt(ctx context.Context, l Leaf) bool {
	if w.most > 0 && w.spent >= w.most {
		w.back, w.isBack = w.r.now(), true // this one may answer the next request
		return false
	}

	claim, until, why := w.r.take(l, w.past)
	if claim == nil {
		w.later(until, why)
		w.goPast(l, why.class, until.Sub(w.r.now()))

		return false
	}

	if len(claim.probes) > 0 && l.Policy.ProbeAside && w.r.Probe != nil && !w.inline &&
		!claim.inline {
		w.aside = append(w.aside, w.r.probeAside(l, claim))
		w.goPast(l, why.class, 0)

		return false
	}

	w.tried[l.key()] = true

	var f *Failure

	for n := 0; ; n++ {
		f = w.try(ctx, l)

		passing := f != nil && !f.Final && !f.Silent && (f.Class == Server || f.Class == Network)
		if !passing || n >= l.Policy.Retries || !sleep(ctx, 250*time.Millisecond<<n) {
			break
		}
	}

	if f != nil && ctx.Err() != nil {
		f = &Failure{Class: Cancelled}
	}

	w.r.give(l, claim, f)

	until, isLasting := w.r.cools(l)
	isLimited := f != nil && (f.Class == RateLimit || f.Class == Overloaded)

	switch {
	case until.IsZero():

	// A limit may lift while the request waits, and then its target is asked again. With no
	// backoff it would be asked without a pause.
	case isLimited && until.After(w.r.now()):
		w.tried[l.key()], w.passed[l.key()] = false, true
		w.later(until, reason{f.Class, f.Message, isLasting})

	default:
		w.back = earlier(w.back, until)
		w.isBack = w.isBack || !isLasting
	}

	// A refusal comes at once, often from a target the request does not fit: the cap is
	// not for those.
	if f == nil || f.Class != Request {
		w.spent++
	}

	if f == nil || f.Final || f.Class == Cancelled {
		w.end = f
		return true
	}

	if f.Class == Request && w.refusal == nil {
		w.refusal = f
	}

	w.last = f

	return false
}

// order is the order the policy's strategy tries m's unparked targets in: the list from
// where it starts, round to where it began, or, least busy, by the requests in flight where
// each leads, the list's order among equals.
func (r *Router) order(
	cfg *config.Config, m *config.Model, p *config.Policy, session func() string,
) []int {
	var live []int
	for i := range m.Targets {
		if !cfg.IsParked(&m.Targets[i]) {
			live = append(live, i)
		}
	}

	n := len(live)
	if n == 0 {
		return nil
	}

	start := -1
	if isKeeping(p) {
		start = r.keeper(m, live, session())
	}

	isKept := start >= 0

	switch {
	case isKept && p.Strategy == "failover": // past that one, it goes on from the top
		return slices.Concat(live[start:start+1], live[:start], live[start+1:])

	case isKept:
	case p.Strategy == "round-robin":
		r.mu.Lock()
		r.turn[m.ID]++
		start = (r.turn[m.ID] - 1) % n
		r.mu.Unlock()

	case p.Strategy == "weighted":
		start = r.weigh(m, live)

	case p.Strategy == "random":
		start = rand.IntN(n)

	case p.Strategy == "sticky":
		h := fnv.New32a()
		h.Write([]byte(session()))
		start = int(h.Sum32() % uint32(n))

	default:
		start = 0
	}

	order := make([]int, n)
	for i := range n {
		order[i] = live[(start+i)%n]
	}

	if p.Strategy == "least-busy" && !isKept {
		r.mu.Lock()
		defer r.mu.Unlock()

		slices.SortStableFunc(order, func(a, b int) int {
			return cmp.Compare(r.load(cfg, &m.Targets[a]), r.load(cfg, &m.Targets[b]))
		})
	}

	return order
}

// weigh picks which of m's live targets a weighted turn starts at. Each is owed its weight
// every turn and the one owed most goes first, so that 3 and 1 make a a b a, not a a a b.
func (r *Router) weigh(m *config.Model, live []int) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	isSame := func(a, b config.Target) bool {
		return a.Credential == b.Credential && a.Model == b.Model && a.Use == b.Use && a.Weight == b.Weight
	}

	d := r.owed[m.ID]
	if d == nil || !slices.EqualFunc(d.targets, m.Targets, isSame) {
		d = &debts{m.Targets, make([]int, len(m.Targets))}
		r.owed[m.ID] = d
	}

	owed := d.owed
	first, total := 0, 0

	for n, i := range live {
		weight := max(m.Targets[i].Weight, 1)
		owed[i] += weight
		total += weight

		if owed[i] > owed[live[first]] {
			first = n
		}
	}

	owed[live[first]] -= total

	return first
}

// load is the requests in flight where a target leads: its credential's, or the least of
// the targets of the model it uses that can be tried now. The caller holds mu.
func (r *Router) load(cfg *config.Config, t *config.Target) int {
	if t.Use == "" {
		return r.busy[t.Credential]
	}

	used := cfg.Model(t.Use)
	least := math.MaxInt

	for i := range used.Targets {
		u := &used.Targets[i]
		if cfg.IsParked(u) || r.isCooling(u) {
			continue
		}

		least = min(least, r.load(cfg, u))
	}

	return least
}

// isCooling reports whether a target, or its whole credential, is being left alone. The
// caller holds mu.
func (r *Router) isCooling(t *config.Target) bool {
	now := r.now()

	for _, key := range []string{t.Credential + "/" + t.Model, t.Credential} {
		if c := r.cooling[key]; c != nil && now.Before(c.until) {
			return true
		}
	}

	return false
}

// claim is one attempt on a leaf: when it began, and the cooldowns it is the probe of.
// Only those, and the ones booked before it began, are its to end.
type claim struct {
	began  time.Time
	probes []*cooldown
	inline bool // one of them is to be probed by a request
}

// reason is why a leaf is left alone: what its cooldown was booked for, and nothing at all when
// it is only busy.
type reason struct {
	class     Class
	message   string
	isLasting bool
}

// isLasting tells a cooldown that ends only when somebody mends it, or a limit lifts later than
// the next probe.
func (c *cooldown) isLasting() bool {
	return c.class == Auth || c.class == NotFound || c.class == Quota && !c.until.Equal(c.reset)
}

// glance is how often a request that waits looks whether a busy leaf is free.
const glance = 100 * time.Millisecond

// take claims a leaf for one attempt. It is not free while its target or credential cools
// down, while another request is probing either, or while either is at its limit;
// until then says when to look again, and why what it cools down for. A cooldown booked before
// past does not hold it.
func (r *Router) take(l Leaf, past time.Time) (cl *claim, until time.Time, why reason) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	id := l.Credential.ID
	cools := []*cooldown{r.cooling[l.key()], r.cooling[id]}

	for _, c := range cools {
		switch {
		case c == nil:
		case c.probing:
			return nil, now.Add(glance), reason{class: c.class}
		case now.Before(c.until) && !c.booked.Before(past):
			return nil, c.until, reason{c.class, c.message, c.isLasting()}
		default:
			why.class = c.class
		}
	}

	isFull := func(limit int, key string) bool { return limit > 0 && r.busy[key] >= limit }

	if isFull(l.Credential.Limit, id) || isFull(l.Target.Limit, l.key()) {
		return nil, now.Add(glance), reason{}
	}

	// A cooldown that has run out is not over until an attempt says so, and one request
	// finds that out at a time.
	cl = &claim{began: now}

	for _, c := range cools {
		if c != nil {
			c.probing = true
			cl.probes = append(cl.probes, c)
			cl.inline = cl.inline || c.inline
		}
	}

	r.busy[id]++
	r.busy[l.key()]++

	return cl, time.Time{}, why
}

// probeLimit is how long a probe aside may take: no client is waiting on it.
const probeLimit = 2 * time.Minute

// probeAside settles a claim on a cooled target with Probe, while the request that found it
// due goes on to the next. A probe refused as a request says nothing of the cooldown, and
// requests probe that target from then on.
func (r *Router) probeAside(l Leaf, cl *claim) chan struct{} {
	done := make(chan struct{})

	go func() {
		defer close(done)

		ctx, cancel := context.WithTimeout(context.Background(), probeLimit)
		defer cancel()

		f := r.Probe(ctx, l)

		if f != nil && f.Class == Request {
			r.mu.Lock()
			for _, c := range cl.probes {
				c.inline = true
			}
			r.mu.Unlock()
		}

		r.give(l, cl, f)
	}()

	return done
}

// joined waits for the probes the walk started aside, and reports whether there were any.
func (w *walk) joined(ctx context.Context) bool {
	if len(w.aside) == 0 {
		return false
	}

	for _, done := range w.aside {
		select {
		case <-done:
		case <-ctx.Done():
			return false
		}
	}

	w.aside, w.inline = nil, true

	return true
}

// Answering is told as a leaf's answer begins, which ends the cooldown it was a probe of: others
// need not wait for the last of a long answer.
func (r *Router) Answering(l Leaf) {
	isOver := false

	r.mu.Lock()
	for _, key := range []string{l.key(), l.Credential.ID} {
		if c := r.cooling[key]; c != nil && c.probing {
			delete(r.cooling, key)
			isOver = true
		}
	}
	r.mu.Unlock()

	if isOver && r.Changed != nil {
		r.Changed()
	}
}

// give returns a leaf with how its attempt went.
func (r *Router) give(l Leaf, cl *claim, f *Failure) {
	if r.settle(l, cl, f) && r.Changed != nil {
		r.Changed()
	}
}

// settle books the outcome of an attempt, and reports whether a cooldown began or ended.
// An attempt that began before a cooldown was booked, and is not its probe, tells nothing
// new of it: a long answer that started earlier does not end it, and a failure that was
// on its way already does not count twice.
func (r *Router) settle(l Leaf, cl *claim, f *Failure) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	id := l.Credential.ID

	for _, key := range []string{id, l.key()} {
		if r.busy[key]--; r.busy[key] <= 0 {
			delete(r.busy, key)
		}
	}

	isNews := func(c *cooldown) bool {
		return slices.Contains(cl.probes, c) || cl.began.After(c.booked)
	}

	if f == nil {
		r.answered[l.key()] = r.now()
		cooled := false

		for _, key := range []string{l.key(), id} {
			if c := r.cooling[key]; c != nil && isNews(c) {
				delete(r.cooling, key)
				cooled = true
			}
		}

		return cooled
	}

	for _, c := range cl.probes {
		c.probing = false
	}

	if f.Class == Request || f.Class == Cancelled {
		return false
	}

	// A wrong key is wrong for every model, and a shared limit is every model's.
	key := l.key()
	limited := f.Class == Quota || f.Class == RateLimit

	if f.Class == Auth || limited && l.Credential.Shared {
		key = id
	}

	c := r.cooling[key]
	if c != nil && !isNews(c) {
		return false
	}

	if c == nil {
		c = &cooldown{}
		r.cooling[key] = c

		// Its answer began, which ended the cooldown, and then broke off: the streak goes on.
		for _, p := range cl.probes {
			if p.class == f.Class {
				c.fails = max(c.fails, p.fails)
			}
		}
	}

	c.fails++
	c.class, c.message = f.Class, f.Message

	probe := time.Duration(l.Policy.Probe)
	wait := probe

	switch f.Class {
	case RateLimit, Overloaded, Server, Network:
		wait = time.Duration(l.Policy.Backoff) << min(c.fails-1, 16)
	}

	now := r.now()
	c.reset, c.booked = time.Time{}, now

	if f.Wait > 0 {
		wait = f.Wait
		c.reset = now.Add(f.Wait)
	}

	// However far off the upstream says its reset is, look again after the probe interval:
	// resets happen early. By the clock on the wall: the monotonic one stops while a laptop sleeps.
	c.until = now.Add(min(wait, probe)).Round(0)

	return true
}

// Cooling is a target, or a whole credential, that is being left alone.
type Cooling struct {
	Key     string    `json:"key"` // "<credential>/<upstream model>", or a credential's id
	Class   Class     `json:"class"`
	Message string    `json:"message"`
	Fails   int       `json:"fails"`
	Until   time.Time `json:"until"`          // when it is next tried
	Reset   time.Time `json:"reset,omitzero"` // when the upstream said its limit lifts
}

// cools tells until when a leaf cools down, if it does, and whether only mending it ends that.
func (r *Router) cools(l Leaf) (until time.Time, isLasting bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, key := range []string{l.key(), l.Credential.ID} {
		if c := r.cooling[key]; c != nil && c.until.After(until) {
			until, isLasting = c.until, c.isLasting()
		}
	}

	return until, isLasting
}

// HasAnswered tells whether a target ever did, as one that is not there never has.
func (r *Router) HasAnswered(l Leaf) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return !r.answered[l.key()].IsZero()
}

// State is what is cooling down, and when each target last answered.
func (r *Router) State() (cooling []Cooling, answered map[string]time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for key, c := range r.cooling {
		cooling = append(cooling, Cooling{key, c.class, c.message, c.fails, c.until, c.reset})
	}

	slices.SortFunc(cooling, func(a, b Cooling) int { return strings.Compare(a.Key, b.Key) })

	return cooling, maps.Clone(r.answered)
}

// Asked is the cooldowns of what is still asked. A target that was parked or deleted under a
// request that then failed has one too, of concern to nobody.
func Asked(cfg *config.Config, cooling []Cooling) []Cooling {
	return slices.DeleteFunc(cooling, func(c Cooling) bool { return !cfg.Asks(c.Key) })
}

// Restore takes up the cooldowns a previous run was keeping, and when its targets last answered.
func (r *Router) Restore(cooling []Cooling, answered map[string]time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	maps.Copy(r.answered, answered)

	now := r.now()

	for _, c := range cooling {
		r.cooling[c.Key] = &cooldown{
			until: c.Until, fails: c.Fails, booked: now,
			class: c.Class, message: c.Message, reset: c.Reset,
		}
	}
}

// Reset ends the cooldown of a target, or of a credential and every target on it.
func (r *Router) Reset(key string) {
	r.mu.Lock()

	maps.DeleteFunc(r.cooling, func(k string, _ *cooldown) bool {
		return k == key || strings.HasPrefix(k, key+"/")
	})

	r.mu.Unlock()

	if r.Changed != nil {
		r.Changed()
	}
}

// Renewed ends the cooldowns for quota of a credential that were booked before at, when its
// account was seen to have quota left.
func (r *Router) Renewed(credential string, at time.Time) {
	r.mu.Lock()

	n := len(r.cooling)
	maps.DeleteFunc(r.cooling, func(k string, c *cooldown) bool {
		isOf := k == credential || strings.HasPrefix(k, credential+"/")
		return isOf && c.class == Quota && c.booked.Before(at)
	})
	isOver := len(r.cooling) < n

	r.mu.Unlock()

	if isOver && r.Changed != nil {
		r.Changed()
	}
}

// sleep waits for d and reports whether ctx is still alive.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
