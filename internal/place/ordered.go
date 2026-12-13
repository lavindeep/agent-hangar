package place

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// Object is a JSON object that keeps its keys in the order they were read, so rewriting
// a tool's settings file moves nothing the owner didn't ask to change.
type Object struct {
	keys   []string
	values map[string]any
}

func NewObject() *Object {
	return &Object{values: map[string]any{}}
}

func (o *Object) Get(key string) (any, bool) {
	value, found := o.values[key]
	return value, found
}

func (o *Object) Set(key string, value any) {
	if _, found := o.values[key]; !found {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *Object) Delete(key string) {
	if i := slices.Index(o.keys, key); i >= 0 {
		o.keys = slices.Delete(o.keys, i, i+1)
		delete(o.values, key)
	}
}

func (o *Object) Keys() []string { return slices.Clone(o.keys) }

// field reads an optional field in a setting. A missing or differently typed
// value has the zero value of T.
func field[T any](obj any, key string) (value T) {
	if o, ok := obj.(*Object); ok && o != nil {
		value, _ = o.values[key].(T)
	}
	return value
}

func (o *Object) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for index, key := range o.keys {
		if index > 0 {
			out.WriteByte(',')
		}
		name, _ := marshal(key)
		out.Write(name)
		out.WriteByte(':')
		value, err := marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// marshal encodes without turning <, > and & into \u escapes, which json.Marshal does.
func marshal(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

// indent formats compact settings JSON with two spaces and a trailing newline.
func indent(compact []byte) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// Decode parses JSON, reading every object as an *Object and every array as []any.
// It accepts the byte order mark Windows editors put at the start of a file.
func Decode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	decoder.UseNumber()
	value, err := decodeValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected content after the first JSON value")
	}
	return value, nil
}

func decodeValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		object := NewObject()
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			value, err := decodeValue(decoder)
			if err != nil {
				return nil, err
			}
			object.Set(key.(string), value)
		}
		_, err := decoder.Token()
		return object, err
	case '[':
		list := []any{}
		for decoder.More() {
			value, err := decodeValue(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err := decoder.Token()
		return list, err
	}
	return nil, fmt.Errorf("unexpected %q", delim)
}

// Merge sets every key of wanted in current. Nested objects merge, and everything else
// in current is left alone.
func Merge(current, wanted *Object) {
	for _, key := range wanted.keys {
		value := wanted.values[key]
		nested, isObject := value.(*Object)
		if existing, found := current.values[key].(*Object); found && isObject {
			Merge(existing, nested)
			continue
		}
		current.Set(key, value)
	}
}
