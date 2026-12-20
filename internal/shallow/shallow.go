// Package shallow reads a JSON object one level deep: its keys in order, and each value as
// the bytes it arrived in. A request body is edited this way — a model name swapped, a field
// added — without re-encoding the messages inside it.
package shallow

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
)

type Object struct {
	keys []string
	vals map[string]jsontext.Value
}

// Parse reads the top level of a JSON object. The values are slices of data, not copies.
func Parse(data []byte) (*Object, error) {
	// Bodies are passed on, not judged: a repeated key or a stray byte is the upstream's to refuse.
	d := jsontext.NewDecoder(bytes.NewReader(data),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

	if tok, err := d.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil, errors.New("the body is not a JSON object")
	}

	o := &Object{vals: map[string]jsontext.Value{}}

	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return nil, err
		}
		key := name.String() // the token is the decoder's own buffer, gone at the next read

		v, err := d.ReadValue()
		if err != nil {
			return nil, err
		}

		end := d.InputOffset()
		o.Set(key, data[end-int64(len(v)):end])
	}

	if _, err := d.ReadToken(); err != nil {
		return nil, err
	}

	return o, nil
}

// Get returns the raw value of key, or nil when it is absent.
func (o *Object) Get(key string) jsontext.Value { return o.vals[key] }

func (o *Object) Has(key string) bool { return o.vals[key] != nil }

// Text returns the value of key when it is a string.
func (o *Object) Text(key string) string {
	var s string
	if v := o.vals[key]; v != nil && v.Kind() == '"' {
		_ = json.Unmarshal(v, &s)
	}

	return s
}

// True reports whether key is present and true.
func (o *Object) True(key string) bool { return o.vals[key].Kind() == 't' }

// Set puts a raw value under key, in place if the key exists and at the end otherwise.
func (o *Object) Set(key string, v jsontext.Value) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}

	o.vals[key] = v
}

// SetValue encodes v and puts it under key.
func (o *Object) SetValue(key string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // v is one of our own strings, numbers or small structs
	}

	o.Set(key, raw)
}

func (o *Object) Delete(key string) {
	if _, ok := o.vals[key]; !ok {
		return
	}

	delete(o.vals, key)
	o.keys = slices.DeleteFunc(o.keys, func(k string) bool { return k == key })
}

// Rename moves the value of from to the key to, keeping its place.
func (o *Object) Rename(from, to string) {
	v, ok := o.vals[from]
	if !ok || from == to {
		return
	}

	o.Delete(to)
	o.keys[slices.Index(o.keys, from)] = to
	delete(o.vals, from)
	o.vals[to] = v
}

// Merge lays patch over o: objects merge key by key, any other value replaces what is
// there, and null deletes.
func (o *Object) Merge(patch jsontext.Value) error {
	p, err := Parse(patch)
	if err != nil {
		return err
	}

	for _, key := range p.keys {
		v := p.vals[key]

		switch {
		case v.Kind() == 'n':
			o.Delete(key)

		case v.Kind() == '{' && o.vals[key].Kind() == '{':
			inner, err := Parse(o.vals[key])
			if err != nil {
				return err
			}

			if err := inner.Merge(v); err != nil {
				return err
			}

			o.Set(key, inner.Bytes())

		default:
			o.Set(key, v)
		}
	}

	return nil
}

// Clone returns a copy that can be edited apart from o. The values are shared: nothing
// ever writes into one.
func (o *Object) Clone() *Object {
	return &Object{keys: slices.Clone(o.keys), vals: maps.Clone(o.vals)}
}

// Bytes writes the object back, keys in order, every untouched value byte for byte.
func (o *Object) Bytes() []byte {
	size := 2
	for _, key := range o.keys {
		size += len(key) + len(o.vals[key]) + 4
	}

	out := append(make([]byte, 0, size), '{')

	for i, key := range o.keys {
		if i > 0 {
			out = append(out, ',')
		}

		out, _ = jsontext.AppendQuote(out, key)
		out = append(out, ':')
		out = append(out, o.vals[key]...)
	}

	return append(out, '}')
}

// Keys returns the keys in order. The slice is the object's own.
func (o *Object) Keys() []string { return o.keys }
