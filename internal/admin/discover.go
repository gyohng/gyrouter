package admin

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// known is all there is to learn of some models of an upstream, listed there or not.
func (s *Server) known(
	ctx context.Context, cr *config.Credential, names []string,
) ([]upstream.Listed, error) {
	found := make([]upstream.Listed, len(names))
	models, unlisted := s.listed(ctx, cr)

	for i, name := range names {
		found[i].ID = name

		for _, m := range models {
			if m.ID == name {
				found[i] = m
			}
		}
	}

	return found, cmp.Or(s.Catalog.Describe(ctx, cr, found), unlisted)
}

func isBlank(l upstream.Listed) bool {
	return reflect.DeepEqual(l, upstream.Listed{ID: l.ID})
}

// discover fills in what models leave unsaid, each from its first target, and answers with
// those that gained something and those nothing is known of. A combo is told of by its members.
func (s *Server) discover(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if !read(w, r, &ids) {
		return
	}

	cfg := s.Config.Snapshot()
	if !hasModels(cfg, ids) {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	names := map[string][]string{} // by credential, so that each is asked once

	for i := range cfg.Models {
		m := &cfg.Models[i]
		if t := m.Targets[0]; t.Use == "" && slices.Contains(ids, m.ID) {
			names[t.Credential] = append(names[t.Credential], t.Model)
		}
	}

	found, refused := s.askAll(r.Context(), cfg, names)

	var out struct {
		Undo    string   `json:"undo,omitzero"`
		Filled  []string `json:"filled"`
		Unknown []string `json:"unknown"`
		Refusal string   `json:"refusal,omitzero"` // of an account, which may be why
	}

	fillAll := func(c *config.Config) error {
		out.Filled, out.Unknown, out.Refusal = nil, nil, ""

		for i := range c.Models {
			m := &c.Models[i]

			l, isAsked := found[[2]string{m.Targets[0].Credential, m.Targets[0].Model}]
			if !isAsked || !slices.Contains(ids, m.ID) {
				continue
			}

			if isBlank(l) {
				out.Unknown = append(out.Unknown, m.ID)
				out.Refusal = cmp.Or(out.Refusal, refused[m.Targets[0].Credential])
			} else if fill(m, l) {
				out.Filled = append(out.Filled, m.ID)
			}
		}

		return nil
	}

	draft := *cfg
	draft.Models = slices.Clone(cfg.Models)
	fillAll(&draft)

	if len(out.Filled) == 0 {
		reply(w, http.StatusOK, out)
		return
	}

	out.Undo = config.NewID()
	s.change(w, &out, s.undoing(out.Undo, fillAll))
}

// askAll asks every credential at once for what it knows of its models, by credential and name.
// With it comes what went wrong, by credential.
func (s *Server) askAll(
	ctx context.Context, cfg *config.Config, names map[string][]string,
) (map[[2]string]upstream.Listed, map[string]string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		all     = map[[2]string]upstream.Listed{}
		refused = map[string]string{}
	)

	for id, own := range names {
		wg.Go(func() {
			cr := cfg.Credential(id)

			found, err := s.known(ctx, cr, own)

			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				refused[id] = fmt.Sprintf("%s: %v", cr.Name, err)
			}

			for _, l := range found {
				all[[2]string{id, l.ID}] = l
			}
		})
	}

	wg.Wait()

	return all, refused
}

// fill gives a model what it does not say itself, and answers whether that was anything.
func fill(m *config.Model, l upstream.Listed) bool {
	was := *m
	meta := &m.Meta

	meta.Name = cmp.Or(meta.Name, l.Name)
	meta.Kind = cmp.Or(meta.Kind, l.Kind)
	meta.Context = cmp.Or(meta.Context, l.Context)
	meta.MaxOutput = cmp.Or(meta.MaxOutput, l.MaxOutput)
	meta.Price = cmp.Or(meta.Price, l.Price)

	if len(meta.Input) == 0 {
		meta.Input = l.Input
	}

	// One that was described before has them off because somebody turned them off.
	if len(meta.Output) == 0 {
		meta.Output = l.Output
		meta.Reasoning = meta.Reasoning || l.Reasoning || len(l.Efforts) > 0
		meta.Tools = meta.Tools || l.Tools
	}

	if meta.Reasoning && len(m.Efforts) == 0 && len(l.Efforts) > 0 {
		m.Efforts = map[string]string{}
		for _, e := range l.Efforts {
			m.Efforts[e] = e
		}
	}

	return !reflect.DeepEqual(was, *m)
}
