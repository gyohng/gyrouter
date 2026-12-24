package admin

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// config answers with the whole config, less what is the server's own: the password, the
// secret that signs sessions, and the tokens a credential signed in for.
func (s *Server) config(w http.ResponseWriter, r *http.Request) {
	c := *s.Config.Snapshot()
	c.Settings.Password, c.Settings.Secret = "", ""
	c.Credentials = slices.Clone(c.Credentials)

	for i, cr := range c.Credentials {
		if cr.OAuth != nil {
			own := *cr.OAuth
			own.Access, own.Refresh = "", ""
			c.Credentials[i].OAuth = &own
		}
	}

	type told struct {
		config.Meta
		Efforts map[string]string `json:"efforts"`
	}
	kinds, combos := map[string]string{}, map[string]told{}

	for i := range c.Models {
		m := &c.Models[i]

		if kind := c.Kind(m); kind != "" {
			kinds[m.ID] = kind
		}

		if m.Targets[0].Use != "" {
			meta, efforts := c.Described(m)
			combos[m.ID] = told{meta, efforts}
		}
	}

	reply(w, http.StatusOK, struct {
		*config.Config
		Kinds  map[string]string `json:"kinds"`  // what each model is for; none is chat
		Combos map[string]told   `json:"combos"` // what /v1/models tells of them
	}{&c, kinds, combos})
}

// change applies an edit to the config and answers with what was saved, or with the first
// thing wrong with the result.
func (s *Server) change(w http.ResponseWriter, saved any, edit func(c *config.Config) error) {
	was := s.Config.Snapshot()
	err := s.Config.Update(edit)

	switch {
	case errors.Is(err, errMissing):
		refuse(w, http.StatusNotFound, err)
	case err != nil:
		refuse(w, http.StatusBadRequest, err)
	default:
		s.release()
		s.unlearn(was)
		reply(w, http.StatusOK, saved)
	}
}

// release ends the cooldowns of accounts that are gone or parked, and of targets no model has.
func (s *Server) release() {
	now := s.Config.Snapshot()
	cooling, _ := s.Router.State()

	for _, c := range cooling {
		if !now.Asks(c.Key) {
			s.Router.Reset(c.Key)
		}
	}
}

// unlearn forgets what an upstream taught where that would overrule what was set just now. If
// it still holds, the next refusal teaches it again.
func (s *Server) unlearn(was *config.Config) {
	now := s.Config.Snapshot()

	for target := range s.Proxy.Learned() {
		id, name, _ := strings.Cut(target, "/")
		name = name[:max(0, strings.LastIndex(name, "/"))] // the dialect

		if isSetAnew(was, now, id, name) {
			if err := s.Proxy.Forget(target); err != nil {
				s.Log.Error("what was learned could not be forgotten", "err", err)
			}
		}
	}
}

// isSetAnew tells whether an account, or a model that asks it by this name, was set to other
// quirks, efforts or limits.
func isSetAnew(was, now *config.Config, id, name string) bool {
	old, cr := was.Credential(id), now.Credential(id)
	if old == nil || cr == nil || old.BaseURL != cr.BaseURL || old.Compat != cr.Compat {
		return true
	}

	for _, m := range now.Models {
		before := was.Model(m.ID)
		if before == nil {
			continue
		}

		isIt := func(t config.Target) bool { return t.Credential == id && t.Model == name }
		i, j := slices.IndexFunc(before.Targets, isIt), slices.IndexFunc(m.Targets, isIt)
		if i < 0 || j < 0 {
			continue
		}

		a, b := before.Targets[i], m.Targets[j]
		if a.Compat != b.Compat || !maps.Equal(a.Efforts, b.Efforts) ||
			!maps.Equal(before.Efforts, m.Efforts) || before.Meta.MaxOutput != m.Meta.MaxOutput {
			return true
		}
	}

	return false
}

// step is the config around a change that can be undone.
type step struct {
	id            string
	before, after *config.Config
}

// undoable is a change that can be undone, by the id it answers with, as long as only others
// like it follow, which are undone before it.
func (s *Server) undoable(w http.ResponseWriter, edit func(c *config.Config) error) {
	id := config.NewID()
	s.change(w, map[string]string{"undo": id}, s.undoing(id, edit))
}

// undoing is an edit that is remembered by an id, to be undone.
func (s *Server) undoing(
	id string, edit func(c *config.Config) error,
) func(c *config.Config) error {
	return func(c *config.Config) error {
		if err := edit(c); err != nil {
			return err
		}

		steps := s.standing()
		s.steps = append(steps[max(0, len(steps)-9):], step{id, s.Config.Snapshot(), c})

		return nil
	}
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	s.change(w, struct{}{}, func(c *config.Config) error {
		steps := s.standing()
		last := len(steps) - 1

		at := slices.IndexFunc(steps, func(d step) bool { return d.id == r.PathValue("id") })
		if at < 0 {
			return errLate
		}

		if at < last {
			return errOlder
		}

		*c = *steps[last].before

		s.steps = steps[:last]
		if last > 0 {
			s.steps[last-1].after = c
		}

		return nil
	})
}

// standing is the steps that led to the config there is now: not one that was refused in the
// end, nor any from before a change that cannot be undone.
func (s *Server) standing() []step {
	now := s.Config.Snapshot()
	last := slices.IndexFunc(s.steps, func(d step) bool { return d.after == now })

	return s.steps[:last+1]
}

var (
	errMissing = errors.New("that is not here any more")
	errLate    = errors.New("something else was changed since: it can no longer be undone")
	errOlder   = errors.New("something else was changed since: undo that first")
	errOrder   = errors.New("an order names every one, once")
)

// kind is one of the config's lists of things that carry an id the server gives them.
type kind[T any] struct {
	of    func(*config.Config) *[]T
	id    func(*T) *string
	fresh func(*T)                          // what a new one is given beside its id
	keep  func(old, v *T)                   // what the browser never saw, carried over on a save
	name  func(*T) string                   // what the log goes on calling a deleted one
	drop  func(c *config.Config, id string) // what goes with a deleted one
}

// lists registers making, saving and deleting for one kind.
func lists[T any](s *Server, mux *http.ServeMux, name string, k kind[T]) {
	at := func(c *config.Config, id string) int {
		return slices.IndexFunc(*k.of(c), func(v T) bool { return *k.id(&v) == id })
	}

	mux.Handle("POST /api/"+name, s.session(func(w http.ResponseWriter, r *http.Request) {
		var v T
		if !read(w, r, &v) {
			return
		}

		*k.id(&v) = config.NewID()
		if k.fresh != nil {
			k.fresh(&v)
		}

		s.change(w, &v, func(c *config.Config) error {
			*k.of(c) = append(*k.of(c), v)
			return nil
		})
	}))

	// The list in a new order: its ids, each once.
	mux.Handle("PUT /api/"+name, s.session(func(w http.ResponseWriter, r *http.Request) {
		var ids []string
		if !read(w, r, &ids) {
			return
		}

		s.change(w, struct{}{}, func(c *config.Config) error {
			all := *k.of(c)
			sorted := make([]T, 0, len(all))
			seen := map[string]bool{}

			for _, id := range ids {
				i := at(c, id)
				if i < 0 || seen[id] {
					return errOrder
				}

				seen[id] = true
				sorted = append(sorted, all[i])
			}

			if len(sorted) != len(all) {
				return errOrder
			}

			*k.of(c) = sorted

			return nil
		})
	}))

	mux.Handle("PUT /api/"+name+"/{id}", s.session(func(w http.ResponseWriter, r *http.Request) {
		var v T
		if !read(w, r, &v) {
			return
		}

		*k.id(&v) = r.PathValue("id")

		s.change(w, struct{}{}, func(c *config.Config) error {
			i := at(c, r.PathValue("id"))
			if i < 0 {
				return errMissing
			}

			if k.keep != nil {
				k.keep(&(*k.of(c))[i], &v)
			}

			(*k.of(c))[i] = v

			return nil
		})
	}))

	mux.Handle("DELETE /api/"+name+"/{id}", s.session(func(w http.ResponseWriter, r *http.Request) {
		s.undoable(w, func(c *config.Config) error {
			i := at(c, r.PathValue("id"))
			if i < 0 {
				return errMissing
			}

			if k.name != nil {
				if c.Gone == nil {
					c.Gone = map[string]string{}
				}

				c.Gone[r.PathValue("id")] = k.name(&(*k.of(c))[i])
			}

			*k.of(c) = slices.Delete(*k.of(c), i, i+1)

			if k.drop != nil {
				k.drop(c, r.PathValue("id"))
			}

			return nil
		})
	}))
}

// A model's id is its name, chosen by the operator, so it has calls of its own.

// addModels makes every model of a list, or none when one of them is refused. Asked to join, one
// that exists is given the targets instead, after its own.
func (s *Server) addModels(w http.ResponseWriter, r *http.Request) {
	var list []config.Model
	if !read(w, r, &list) {
		return
	}

	isJoin := r.URL.Query().Has("join")

	s.undoable(w, func(c *config.Config) error {
		for i := range list {
			m := &list[i]
			if m.ID != path.Clean(m.ID) {
				return errPath
			}

			at := slices.IndexFunc(c.Models, func(o config.Model) bool { return o.ID == m.ID })
			if isJoin && at >= 0 {
				join(&c.Models[at], m.Targets)
				continue
			}

			m.Created = time.Now().Unix()
			c.Models = append(c.Models, *m)
		}

		return nil
	})
}

// join gives a model more targets, each next to the last one that is asked for the same: another
// account comes before another model. One with nothing in common goes to the end.
func join(m *config.Model, more []config.Target) {
	for _, t := range more {
		at := len(m.Targets)

		for i, o := range m.Targets {
			if o.Use == "" && o.Model == t.Model {
				at = i + 1
			}
		}

		m.Targets = slices.Insert(m.Targets, at, t)
	}
}

// errPath refuses an id that is not the path it would be asked for at.
var errPath = errors.New("a model id is a path like folder/name, with one slash between names")

// putModel saves a model. Under a new id it is renamed, and whatever named it — another
// model's target, a key's list — follows.
func (s *Server) putModel(w http.ResponseWriter, r *http.Request) {
	var m config.Model
	if !read(w, r, &m) {
		return
	}

	was := r.PathValue("id")

	s.change(w, &m, func(c *config.Config) error {
		i := slices.IndexFunc(c.Models, func(o config.Model) bool { return o.ID == was })
		if i < 0 {
			return errMissing
		}

		if m.ID != path.Clean(m.ID) {
			return errPath
		}

		m.Created = c.Models[i].Created
		c.Models[i] = m

		if m.ID == was {
			return nil
		}

		for _, o := range c.Models {
			for j := range o.Targets {
				if o.Targets[j].Use == was {
					o.Targets[j].Use = m.ID
				}
			}
		}

		for _, k := range c.Keys {
			for j, pattern := range k.Models {
				if pattern == was || pattern == "!"+was {
					k.Models[j] = pattern[:len(pattern)-len(was)] + m.ID
				}
			}
		}

		return nil
	})
}

// alias makes a model that is another by one more name, for the same keys and on the same
// policy: for clients that ask for what it was called before.
func (s *Server) alias(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
		Of string `json:"of"`
	}
	if !read(w, r, &in) {
		return
	}

	s.undoable(w, func(c *config.Config) error {
		at := slices.IndexFunc(c.Models, func(m config.Model) bool { return m.ID == in.Of })
		if at < 0 {
			return errMissing
		}

		c.Models = append(c.Models, config.Model{
			ID: in.ID, Targets: []config.Target{{Use: in.Of}}, Created: time.Now().Unix(),
			Policy: c.Models[at].Policy, Hidden: c.Models[at].Hidden,
		})

		for i := range c.Keys {
			k := &c.Keys[i]
			for _, pattern := range k.Models {
				if pattern == in.Of || pattern == "!"+in.Of {
					k.Models = append(k.Models, pattern[:len(pattern)-len(in.Of)]+in.ID)
				}
			}

			// One that may use a folder has to be given the name outside of it. A key of denials
			// alone is not: a first name to allow would be all it allowed.
			allows := func(pattern string) bool { return !strings.HasPrefix(pattern, "!") }
			if k.Allows(in.Of) && !k.Allows(in.ID) && slices.ContainsFunc(k.Models, allows) {
				k.Models = append(k.Models, in.ID)
			}
		}

		return nil
	})
}

// deleteModels deletes the models it is given the ids of.
func (s *Server) deleteModels(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if !read(w, r, &ids) {
		return
	}

	s.undoable(w, func(c *config.Config) error {
		if !hasModels(c, ids) {
			return errMissing
		}

		dropModels(c, func(m config.Model) bool { return slices.Contains(ids, m.ID) })

		return nil
	})
}

// hasModels tells whether there is a model by each of the ids.
func hasModels(c *config.Config, ids []string) bool {
	return !slices.ContainsFunc(ids, func(id string) bool {
		return !slices.ContainsFunc(c.Models, func(m config.Model) bool { return m.ID == id })
	})
}

// assign puts models on a policy, or hides them or shows them again, leaving the rest as it is.
func (s *Server) assign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Models []string `json:"models"`
		Policy *string  `json:"policy"` // empty for the default one
		Hidden *bool    `json:"hidden"`
	}
	if !read(w, r, &in) {
		return
	}

	s.undoable(w, func(c *config.Config) error {
		if !hasModels(c, in.Models) {
			return errMissing
		}

		for i := range c.Models {
			m := &c.Models[i]
			if !slices.Contains(in.Models, m.ID) {
				continue
			}

			if in.Policy != nil {
				m.Policy = *in.Policy
			}

			if in.Hidden != nil {
				m.Hidden = *in.Hidden
			}
		}

		return nil
	})
}

// retarget has the models that ask some credentials for one upstream model ask them for another.
// One that asks a credential for both is left as it is. With "" for the credential the names are
// of models here, which others use.
func (s *Server) retarget(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Credentials []string `json:"credentials"`
		From        string   `json:"from"`
		To          string   `json:"to"`

		// the model that went first, before and after
		Was config.Model `json:"was"`
		Now config.Model `json:"now"`
	}
	if !read(w, r, &in) {
		return
	}

	asks := func(m *config.Model, credential, name string) int {
		return slices.IndexFunc(m.Targets, func(t config.Target) bool {
			return t.Credential == credential && cmp.Or(t.Use, t.Model) == name
		})
	}

	s.undoable(w, func(c *config.Config) error {
		for i := range c.Models {
			m := &c.Models[i]
			for _, id := range in.Credentials {
				at := asks(m, id, in.From)
				if at < 0 || asks(m, id, in.To) >= 0 {
					continue
				}

				if id == "" {
					if m.ID != in.To {
						m.Targets[at].Use = in.To
					}
					continue
				}

				m.Targets[at].Model = in.To
				if at == 0 {
					follow(m, &in.Was, &in.Now)
				}
			}
		}

		return nil
	})
}

// follow gives a model the name and figures of the one that went first, where it had the same before.
func follow(m, was, now *config.Model) {
	if m.Meta.Name == was.Meta.Name {
		m.Meta.Name = now.Meta.Name
	}
	if m.Meta.Price == was.Meta.Price {
		m.Meta.Price = now.Meta.Price
	}
	if m.Meta.Context == was.Meta.Context {
		m.Meta.Context = now.Meta.Context
	}
	if m.Meta.MaxOutput == was.Meta.MaxOutput {
		m.Meta.MaxOutput = now.Meta.MaxOutput
	}
	if m.Meta.Reasoning == was.Meta.Reasoning {
		m.Meta.Reasoning = now.Meta.Reasoning
	}
	if m.Meta.Tools == was.Meta.Tools {
		m.Meta.Tools = now.Meta.Tools
	}
	if slices.Equal(m.Meta.Input, was.Meta.Input) {
		m.Meta.Input = slices.Clone(now.Meta.Input)
	}
	if slices.Equal(m.Meta.Output, was.Meta.Output) {
		m.Meta.Output = slices.Clone(now.Meta.Output)
	}
	if maps.Equal(m.Efforts, was.Efforts) {
		m.Efforts = maps.Clone(now.Efforts)
	}
}

// move files models in a folder, or at the top level.
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Models []string `json:"models"`
		To     string   `json:"to"`
	}
	if !read(w, r, &in) {
		return
	}

	s.undoable(w, func(c *config.Config) error {
		if in.To != "" && !isFolder(in.To) {
			return errPath
		}
		if !hasModels(c, in.Models) {
			return errMissing
		}

		return rename(c, func(name string) string {
			if !slices.Contains(in.Models, name) {
				return name
			}

			return path.Join(in.To, path.Base(name))
		})
	})
}

// renameFolder files a folder's models, however deep, under another name.
func (s *Server) renameFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To string `json:"to"`
	}
	if !read(w, r, &in) {
		return
	}

	was, now := r.PathValue("path")+"/", in.To+"/"

	s.undoable(w, func(c *config.Config) error {
		if !isFolder(in.To) {
			return errPath
		}

		if !slices.ContainsFunc(c.Models, func(m config.Model) bool { return strings.HasPrefix(m.ID, was) }) {
			return errMissing
		}

		return rename(c, func(name string) string {
			if rest, ok := strings.CutPrefix(name, was); ok {
				return now + rest
			}

			return name
		})
	})
}

func isFolder(name string) bool {
	return name != "." && fs.ValidPath(name)
}

// rename gives models the names that to has for them, and what names them follows, a key's
// globs too. It is refused where a key would come to reach a model it did not, or lose one.
func rename(c *config.Config, to func(name string) string) error {
	reach := func() (allowed []bool) {
		for i := range c.Keys {
			for _, m := range c.Models {
				allowed = append(allowed, c.Keys[i].Allows(m.ID))
			}
		}

		return allowed
	}

	before := reach()

	for i := range c.Models {
		m := &c.Models[i]
		m.ID = to(m.ID)

		for j := range m.Targets {
			m.Targets[j].Use = to(m.Targets[j].Use)
		}
	}

	for _, k := range c.Keys {
		for j, pattern := range k.Models {
			name, denies := strings.CutPrefix(pattern, "!")
			name = to(name)

			if denies {
				name = "!" + name
			}
			k.Models[j] = name
		}
	}

	for i, allowed := range reach() {
		if allowed != before[i] {
			k, m := c.Keys[i/len(c.Models)], c.Models[i%len(c.Models)]
			return fmt.Errorf("key %q would gain or lose %s: change what it may use first", k.Name, m.ID)
		}
	}

	return nil
}

// dropCredential takes out what a deleted credential was used for: its trackers and its targets.
func dropCredential(c *config.Config, id string) {
	c.Trackers = slices.DeleteFunc(c.Trackers, func(t config.Tracker) bool { return t.Credential == id })

	for i := range c.Models {
		m := &c.Models[i]
		m.Targets = slices.DeleteFunc(m.Targets, func(t config.Target) bool { return t.Credential == id })
	}

	dropModels(c, func(m config.Model) bool { return len(m.Targets) == 0 })
}

// dropPolicy puts the models of a deleted policy back on the default one.
func dropPolicy(c *config.Config, id string) {
	for i := range c.Models {
		if c.Models[i].Policy == id {
			c.Models[i].Policy = ""
		}
	}
}

// dropModels deletes models and the targets that use them, and in turn the models left with none.
func dropModels(c *config.Config, isDropped func(config.Model) bool) {
	gone := map[string]bool{}
	for _, m := range c.Models {
		if isDropped(m) {
			gone[m.ID] = true
		}
	}

	for n := -1; n != len(gone); {
		n = len(gone)

		for i := range c.Models {
			m := &c.Models[i]
			m.Targets = slices.DeleteFunc(m.Targets, func(t config.Target) bool { return gone[t.Use] })

			if len(m.Targets) == 0 {
				gone[m.ID] = true
			}
		}
	}

	c.Models = slices.DeleteFunc(c.Models, func(m config.Model) bool { return gone[m.ID] })
}

// settings saves the settings. A password in them is a new one, in the clear; without one
// the old stays. Tailscale has its own call, which brings the node up or down with it.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	var set config.Settings
	if !read(w, r, &set) {
		return
	}

	if set.PrivateAdmin && !isNear(r) {
		refuse(w, http.StatusBadRequest, errLockout)
		return
	}

	password := set.Password

	err := s.Config.Update(func(c *config.Config) error {
		set.Password, set.Secret = c.Settings.Password, c.Settings.Secret
		set.Tailscale = c.Settings.Tailscale
		c.Settings = set

		if password == "" {
			return nil
		}

		return setPassword(&c.Settings, password)
	})
	if err != nil {
		refuse(w, http.StatusBadRequest, err)
		return
	}

	// The new secret signed everyone out; whoever changed the password stays.
	if password != "" {
		s.signIn(w, r, s.Config.Snapshot().Settings.Secret)
	}

	reply(w, http.StatusOK, struct{}{})
}

// export hands out the config file as it is, secrets and all: a backup, to be kept like one.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	name := fmt.Sprintf("gyrouter-%s.json", time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/json")

	json.MarshalWrite(w, s.Config.Snapshot(), jsontext.WithIndent("  "), json.Deterministic(true))
}

// replace takes a config in whole, in place of the one there is. The password stays this
// instance's own: a backup from elsewhere must not lock its operator out, nor does it make the
// admin UI private for one who would not reach it then. So does its node on the tailnet, which
// only its own switch starts and stops. Settings and policies that the file leaves out stay.
func (s *Server) replace(w http.ResponseWriter, r *http.Request) {
	next := config.Config{Settings: s.Config.Snapshot().Settings}
	if !read(w, r, &next) {
		return
	}

	s.undoable(w, func(c *config.Config) error {
		next.Settings.PrivateAdmin = next.Settings.PrivateAdmin && isNear(r)
		next.Settings.Password, next.Settings.Secret = c.Settings.Password, c.Settings.Secret
		next.Settings.Tailscale = c.Settings.Tailscale

		if next.Policies == nil {
			next.Policies = c.Policies
		}

		// Tokens are renewed all along, and those of an older file may be good no longer.
		for _, now := range next.Credentials {
			i := slices.IndexFunc(c.Credentials, func(cr config.Credential) bool { return cr.ID == now.ID })
			if i < 0 || now.OAuth == nil || c.Credentials[i].OAuth == nil {
				continue
			}

			if had := c.Credentials[i].OAuth; had.Expires.After(now.OAuth.Expires) {
				now.OAuth.Access, now.OAuth.Refresh, now.OAuth.Expires =
					had.Access, had.Refresh, had.Expires
			}
		}

		// The log goes on naming what was here.
		gone := map[string]string{}
		for _, cr := range c.Credentials {
			gone[cr.ID] = cr.Name
		}
		for _, k := range c.Keys {
			gone[k.ID] = k.Name
		}

		maps.Copy(gone, c.Gone)
		maps.Copy(gone, next.Gone)
		next.Gone = gone

		*c = next

		return nil
	})
}
