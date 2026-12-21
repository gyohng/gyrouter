package effort

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// change is how a dialect changes the effort inside a conversation. A client that changes its
// mind says so there and leaves the top-level effort as it was, to keep the cached prefix.
type change struct {
	list       string // the field that holds the conversation, and names the spelling in an Intent
	key, value string // what tells an item that may carry a change
	holder     string // the object in the item, as at the top level, that has the effort
}

var changes = []change{
	{"input", "type", "configuration_update", "reasoning"},
	{"messages", "role", "system", "output_config"},
}

// changing is the change that an intent was read from, or nil.
func (in Intent) changing() *change {
	i := slices.IndexFunc(changes, func(c change) bool { return c.list == in.Field })
	if i < 0 {
		return nil
	}

	return &changes[i]
}

// items are the conversation's, each parsed where it changes the effort and nil elsewhere.
func (c *change) items(o *shallow.Object) ([]jsontext.Value, []*shallow.Object) {
	list := o.Get(c.list)
	if list.Kind() != '[' || !bytes.Contains(list, []byte(c.holder)) {
		return nil, nil
	}

	var items []jsontext.Value
	_ = json.Unmarshal(list, &items)

	made := make([]*shallow.Object, len(items))

	for i, item := range items {
		it, err := shallow.Parse(item)
		if err == nil && it.Text(c.key) == c.value && level(c.wrote(it)) != "" {
			made[i] = it
		}
	}

	return items, made
}

// wrote is the level an item names, in the client's word.
func (c *change) wrote(item *shallow.Object) string {
	holder, err := shallow.Parse(item.Get(c.holder))
	if err != nil {
		return ""
	}

	return holder.Text("effort")
}

// last is the level the conversation was changed to last, or "".
func (c *change) last(o *shallow.Object) string {
	_, made := c.items(o)

	for _, it := range slices.Backward(made) {
		if it != nil {
			return c.wrote(it)
		}
	}

	return ""
}

// fit puts the changes at levels the model takes: the last, which is the request's own, at
// literal, and those before it each at its own.
func (c *change) fit(o *shallow.Object, efforts map[string]string, literal string) {
	items, made := c.items(o)
	changed := false

	for i, it := range slices.Backward(made) {
		if it == nil {
			continue
		}

		wrote := c.wrote(it)
		if literal == "" {
			_, literal = Pick(efforts, level(wrote))
		}

		if literal != wrote {
			set(it, c.holder+".effort", literal)
			items[i], changed = it.Bytes(), true
		}

		literal = ""
	}

	if changed {
		o.SetValue(c.list, items)
	}
}

// drop takes the changes out, and the items that were nothing else.
func (c *change) drop(o *shallow.Object) {
	if c.last(o) == "" {
		return
	}

	items, made := c.items(o)

	var kept []jsontext.Value

	for i, it := range made {
		if it == nil {
			kept = append(kept, items[i])
			continue
		}

		without(it, c.holder, "effort")

		says := func(key string) bool {
			v := string(it.Get(key))
			return key != c.key && v != "[]" && v != `""`
		}
		if slices.ContainsFunc(it.Keys(), says) {
			kept = append(kept, it.Bytes())
		}
	}

	o.SetValue(c.list, kept)
}
