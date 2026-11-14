// Package jsonobj has Obj, a JSON object that keeps the order of its keys, and the JSON/YAML scalar helpers built on it.
package jsonobj

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

// KV is one member of an Obj.
type KV struct {
	K string
	V any
}

// Obj is a JSON object that keeps the order of its keys. Generated files read better in the order a person would
// write them (type, tag, listen, ...), and hand-written fields in the graph file must come back in the order they
// were typed, which a Go map cannot do.
type Obj []KV

// O builds an Obj from alternating keys and values.
func O(kv ...any) Obj {
	o := make(Obj, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		o = append(o, KV{kv[i].(string), kv[i+1]})
	}
	return o
}

func (o Obj) index(key string) int {
	for i, kv := range o {
		if kv.K == key {
			return i
		}
	}
	return -1
}

// Get returns the value of key.
func (o Obj) Get(key string) (any, bool) {
	if i := o.index(key); i >= 0 {
		return o[i].V, true
	}
	return nil, false
}

// Set replaces the value in place, or appends the key: the semantics of `{...a, key: v}` in JavaScript.
func (o Obj) Set(key string, value any) Obj {
	if i := o.index(key); i >= 0 {
		o[i].V = value
		return o
	}
	return append(o, KV{key, value})
}

// Merge returns a copy of o with every member of over applied on top of it.
func (o Obj) Merge(over Obj) Obj {
	out := append(Obj(nil), o...)
	for _, kv := range over {
		out = out.Set(kv.K, kv.V)
	}
	return out
}

// Clone copies the top level.
func (o Obj) Clone() Obj { return append(Obj(nil), o...) }

func (o Obj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := Compact(kv.K)
		if err != nil {
			return nil, err
		}
		value, err := Compact(kv.V)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (o *Obj) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	v, err := decodeValue(dec)
	if err != nil {
		return err
	}
	switch v := v.(type) {
	case Obj:
		*o = v
	case nil:
		*o = nil
	default:
		return fmt.Errorf("expected an object")
	}
	return nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil // string, float64, bool or nil
	}
	if delim == '{' {
		obj := Obj{}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			obj = obj.Set(keyTok.(string), value)
		}
		if _, err := dec.Token(); err != nil && err != io.EOF {
			return nil, err
		}
		return obj, nil
	}
	list := []any{}
	for dec.More() {
		value, err := decodeValue(dec)
		if err != nil {
			return nil, err
		}
		list = append(list, value)
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, err
	}
	return list, nil
}

// Compact encodes without HTML escaping (a password containing "&" must stay readable in the file).
func Compact(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// MarshalIndent is JSON.stringify(v, null, 2) followed by a newline.
func MarshalIndent(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err) // only values this package builds are encoded
	}
	return b.String()
}

// Quote is a JSON string literal.
func Quote(s string) string {
	b, _ := Compact(s)
	return string(b)
}

// Number prints a number the way JavaScript's String(n) does for the values that occur here.
func Number(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
