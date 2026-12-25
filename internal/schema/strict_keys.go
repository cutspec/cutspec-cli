package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// checkExactKeys rejects object keys that encoding/json accepts but that do not
// have one certain meaning: a key given twice in one object, and a key that
// matches a field only when case is ignored ("End" for "end").
//
// encoding/json lets the last such key win, while the JSONB column that stores
// the payload re-orders keys. Without this check the timeline that was
// validated and priced can differ from the one the worker reads back.
//
// raw must already have been decoded into t without an error.
func checkExactKeys(raw []byte, t reflect.Type) error {
	c := &keyChecker{
		dec:    json.NewDecoder(bytes.NewReader(raw)),
		fields: map[reflect.Type]map[string]reflect.Type{},
	}
	return c.value(t)
}

// keyError is a rejected key. path is the object that holds it; it is built
// while the error is returned, so valid input pays nothing for it.
type keyError struct {
	problem, hint, path string
}

func (e *keyError) Error() string {
	msg := e.problem
	if e.path != "" {
		msg += " at " + strings.TrimPrefix(e.path, ".")
	}
	return msg + e.hint
}

// under adds the path step that led to the value err was found in.
func under(step string, err error) error {
	var ke *keyError
	if errors.As(err, &ke) {
		ke.path = step + ke.path
	}
	return err
}

type keyChecker struct {
	dec    *json.Decoder
	fields map[reflect.Type]map[string]reflect.Type
}

// value reads one JSON value that decodes into t. t is nil when the type is not
// known; then only repeated keys are rejected.
func (c *keyChecker) value(t reflect.Type) error {
	tok, err := c.dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if delim == '[' {
		err = c.array(t)
	} else {
		err = c.object(t)
	}
	if err != nil {
		return err
	}
	_, err = c.dec.Token() // closing delimiter
	return err
}

func (c *keyChecker) array(t reflect.Type) error {
	var elem reflect.Type
	if t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) {
		elem = t.Elem()
	}
	for i := 0; c.dec.More(); i++ {
		if err := c.value(elem); err != nil {
			return under(fmt.Sprintf("[%d]", i), err)
		}
	}
	return nil
}

func (c *keyChecker) object(t reflect.Type) error {
	var fields map[string]reflect.Type
	var elem reflect.Type
	if t != nil {
		switch t.Kind() {
		case reflect.Struct:
			fields = c.structFields(t)
		case reflect.Map:
			elem = t.Elem()
		}
	}
	seen := map[string]struct{}{}
	for c.dec.More() {
		tok, err := c.dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		if _, dup := seen[key]; dup {
			return &keyError{problem: fmt.Sprintf("duplicate field %.80q", key)}
		}
		seen[key] = struct{}{}

		valueType := elem
		if fields != nil {
			var known bool
			if valueType, known = fields[key]; !known {
				return unknownKey(key, fields)
			}
		}
		if err := c.value(valueType); err != nil {
			return under(fmt.Sprintf(".%.80s", key), err)
		}
	}
	return nil
}

func unknownKey(key string, fields map[string]reflect.Type) error {
	e := &keyError{problem: fmt.Sprintf("unknown field %.80q", key)}
	for name := range fields {
		if strings.EqualFold(name, key) {
			e.hint = fmt.Sprintf("; field names are case-sensitive, did you mean %q?", name)
		}
	}
	return e
}

// structFields maps the JSON name of each field of struct type t to its type.
// The timeline types have no embedded structs.
func (c *keyChecker) structFields(t reflect.Type) map[string]reflect.Type {
	if f, ok := c.fields[t]; ok {
		return f
	}
	f := make(map[string]reflect.Type, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		tag := field.Tag.Get("json")
		if !field.IsExported() || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = field.Name
		}
		f[name] = field.Type
	}
	c.fields[t] = f
	return f
}
