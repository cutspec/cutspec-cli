// Package jsonpatch applies RFC 6902 JSON Patch documents (with RFC 6901 JSON
// Pointers) to JSON documents. It backs the render revise API, where an agent
// sends only the changes to an earlier job's timeline.
package jsonpatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// MaxOperations caps the size of one patch.
const MaxOperations = 1000

// MaxOutputBytes caps the patched document size so repeated "copy" operations
// cannot exponentially amplify memory (JSON Patch billion-laughs DoS).
const MaxOutputBytes = 2 << 20 // 2 MiB

// Operation is one RFC 6902 operation.
type Operation struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	From  string          `json:"from,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// Error reports the operation that could not be applied.
type Error struct {
	Index   int    `json:"index"` // position of the operation in the patch; -1 for the patch itself
	Op      string `json:"op,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Index < 0 {
		return "invalid patch: " + e.Message
	}
	return fmt.Sprintf("patch[%d] %s %q: %s", e.Index, e.Op, e.Path, e.Message)
}

// Parse decodes a patch document (a JSON array of operations).
func Parse(patch []byte) ([]Operation, error) {
	trimmed := bytes.TrimSpace(patch)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, &Error{Index: -1, Message: "patch must be a JSON array of operations"}
	}
	var ops []Operation
	if err := json.Unmarshal(trimmed, &ops); err != nil {
		return nil, &Error{Index: -1, Message: err.Error()}
	}
	if len(ops) > MaxOperations {
		return nil, &Error{Index: -1, Message: fmt.Sprintf("patch has %d operations; the limit is %d", len(ops), MaxOperations)}
	}
	return ops, nil
}

// Apply applies patch to doc and returns the patched document. Operations are
// applied in order; the first one that fails aborts the whole patch.
func Apply(doc, patch []byte) ([]byte, error) {
	ops, err := Parse(patch)
	if err != nil {
		return nil, err
	}
	root, err := decode(doc)
	if err != nil {
		return nil, &Error{Index: -1, Message: "document is not valid JSON: " + err.Error()}
	}
	for i, op := range ops {
		root, err = applyOne(root, op)
		if err != nil {
			return nil, &Error{Index: i, Op: op.Op, Path: op.Path, Message: err.Error()}
		}
		if _, ok := estimateSize(root, MaxOutputBytes); !ok {
			return nil, &Error{Index: i, Op: op.Op, Path: op.Path, Message: fmt.Sprintf("patched document exceeds %d byte limit", MaxOutputBytes)}
		}
	}
	out, err := json.Marshal(root)
	if err != nil {
		return nil, &Error{Index: -1, Message: err.Error()}
	}
	if len(out) > MaxOutputBytes {
		return nil, &Error{Index: -1, Message: fmt.Sprintf("patched document exceeds %d byte limit", MaxOutputBytes)}
	}
	return out, nil
}

func decode(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber() // keep numbers exactly as written
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected data after the JSON value")
	}
	return v, nil
}

func applyOne(root any, op Operation) (any, error) {
	path, err := parsePointer(op.Path)
	if err != nil {
		return nil, err
	}
	value := func() (any, error) {
		if len(op.Value) == 0 {
			return nil, fmt.Errorf("%q requires a value", op.Op)
		}
		return decode(op.Value)
	}
	switch op.Op {
	case "add":
		v, err := value()
		if err != nil {
			return nil, err
		}
		return add(root, path, v)
	case "remove":
		if len(path) == 0 {
			return nil, fmt.Errorf("cannot remove the whole document")
		}
		return update(root, path, removeIn)
	case "replace":
		v, err := value()
		if err != nil {
			return nil, err
		}
		if len(path) == 0 {
			return v, nil
		}
		return update(root, path, func(c any, key string) (any, error) { return replaceIn(c, key, v) })
	case "test":
		v, err := value()
		if err != nil {
			return nil, err
		}
		cur, err := get(root, path)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(normalize(cur), normalize(v)) {
			return nil, fmt.Errorf("test failed: value differs")
		}
		return root, nil
	case "move", "copy":
		from, err := parsePointer(op.From)
		if err != nil {
			return nil, fmt.Errorf("from: %w", err)
		}
		v, err := get(root, from)
		if err != nil {
			return nil, fmt.Errorf("from: %w", err)
		}
		if op.Op == "move" {
			if op.From == op.Path {
				return root, nil
			}
			if strings.HasPrefix(op.Path, op.From+"/") {
				return nil, fmt.Errorf("cannot move a value into itself")
			}
			if root, err = update(root, from, removeIn); err != nil {
				return nil, fmt.Errorf("from: %w", err)
			}
		} else {
			curSize, ok := estimateSize(root, MaxOutputBytes)
			if !ok {
				return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
			}
			budget := MaxOutputBytes - curSize
			v, err = deepCopyBounded(v, &budget)
			if err != nil {
				return nil, err
			}
		}
		return add(root, path, v)
	case "":
		return nil, fmt.Errorf("missing op")
	default:
		return nil, fmt.Errorf("unknown op %q (want add, remove, replace, move, copy or test)", op.Op)
	}
}

func add(root any, path []string, v any) (any, error) {
	if len(path) == 0 {
		return v, nil
	}
	return update(root, path, func(c any, key string) (any, error) { return addIn(c, key, v) })
}

// parsePointer splits an RFC 6901 pointer into unescaped tokens.
func parsePointer(p string) ([]string, error) {
	if p == "" {
		return nil, nil
	}
	if !strings.HasPrefix(p, "/") {
		return nil, fmt.Errorf("path must be empty or start with '/'")
	}
	parts := strings.Split(p[1:], "/")
	for i, t := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

func get(node any, path []string) (any, error) {
	for i, tok := range path {
		next, err := child(node, tok)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", pointerOf(path[:i+1]), err)
		}
		node = next
	}
	return node, nil
}

// update rebuilds the containers along path, letting f change the container
// that holds the last token.
func update(node any, path []string, f func(container any, key string) (any, error)) (any, error) {
	if len(path) == 1 {
		return f(node, path[0])
	}
	c, err := child(node, path[0])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", "/"+escape(path[0]), err)
	}
	nc, err := update(c, path[1:], f)
	if err != nil {
		return nil, err
	}
	switch n := node.(type) {
	case map[string]any:
		n[path[0]] = nc
		return n, nil
	case []any:
		idx, _ := index(path[0], len(n), false)
		n[idx] = nc
		return n, nil
	}
	return nil, fmt.Errorf("not a container")
}

func child(node any, tok string) (any, error) {
	switch n := node.(type) {
	case map[string]any:
		v, ok := n[tok]
		if !ok {
			return nil, fmt.Errorf("no member %q", tok)
		}
		return v, nil
	case []any:
		idx, err := index(tok, len(n), false)
		if err != nil {
			return nil, err
		}
		return n[idx], nil
	}
	return nil, fmt.Errorf("cannot index into a %s", kind(node))
}

func addIn(c any, key string, v any) (any, error) {
	switch n := c.(type) {
	case map[string]any:
		n[key] = v
		return n, nil
	case []any:
		if key == "-" {
			return append(n, v), nil
		}
		idx, err := index(key, len(n), true)
		if err != nil {
			return nil, err
		}
		n = append(n, nil)
		copy(n[idx+1:], n[idx:])
		n[idx] = v
		return n, nil
	}
	return nil, fmt.Errorf("cannot add into a %s", kind(c))
}

func removeIn(c any, key string) (any, error) {
	switch n := c.(type) {
	case map[string]any:
		if _, ok := n[key]; !ok {
			return nil, fmt.Errorf("no member %q to remove", key)
		}
		delete(n, key)
		return n, nil
	case []any:
		idx, err := index(key, len(n), false)
		if err != nil {
			return nil, err
		}
		return append(n[:idx], n[idx+1:]...), nil
	}
	return nil, fmt.Errorf("cannot remove from a %s", kind(c))
}

func replaceIn(c any, key string, v any) (any, error) {
	switch n := c.(type) {
	case map[string]any:
		if _, ok := n[key]; !ok {
			return nil, fmt.Errorf("no member %q to replace (use \"add\" to create it)", key)
		}
		n[key] = v
		return n, nil
	case []any:
		idx, err := index(key, len(n), false)
		if err != nil {
			return nil, err
		}
		n[idx] = v
		return n, nil
	}
	return nil, fmt.Errorf("cannot replace in a %s", kind(c))
}

// index parses an array index token. With forAdd, len(arr) is also allowed.
func index(tok string, length int, forAdd bool) (int, error) {
	if tok == "" || (len(tok) > 1 && tok[0] == '0') || strings.TrimLeft(tok, "0123456789") != "" {
		return 0, fmt.Errorf("invalid array index %q", tok)
	}
	idx, err := strconv.Atoi(tok)
	if err != nil {
		return 0, fmt.Errorf("invalid array index %q", tok)
	}
	limit := length - 1
	if forAdd {
		limit = length
	}
	if idx > limit {
		return 0, fmt.Errorf("array index %d out of range (length %d)", idx, length)
	}
	return idx, nil
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	default:
		return "number"
	}
}

func escape(tok string) string {
	return strings.ReplaceAll(strings.ReplaceAll(tok, "~", "~0"), "/", "~1")
}

func pointerOf(tokens []string) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteByte('/')
		b.WriteString(escape(t))
	}
	return b.String()
}

func deepCopyBounded(v any, budget *int) (any, error) {
	if *budget < 0 {
		return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
	}
	switch n := v.(type) {
	case nil:
		*budget -= 4
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		return nil, nil
	case bool:
		*budget -= 5
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		return n, nil
	case json.Number:
		*budget -= len(n) + 1
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		return n, nil
	case string:
		*budget -= len(n) + 3
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		return n, nil
	case map[string]any:
		*budget -= 2
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		out := make(map[string]any, len(n))
		for k, x := range n {
			*budget -= len(k) + 4
			if *budget < 0 {
				return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
			}
			cp, err := deepCopyBounded(x, budget)
			if err != nil {
				return nil, err
			}
			out[k] = cp
		}
		return out, nil
	case []any:
		*budget -= 2
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		out := make([]any, len(n))
		for i, x := range n {
			*budget -= 1
			if *budget < 0 {
				return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
			}
			cp, err := deepCopyBounded(x, budget)
			if err != nil {
				return nil, err
			}
			out[i] = cp
		}
		return out, nil
	default:
		*budget -= 8
		if *budget < 0 {
			return nil, fmt.Errorf("patched document exceeds %d byte limit", MaxOutputBytes)
		}
		return n, nil
	}
}

// estimateSize returns a tight lower-bound JSON byte size for v, stopping early
// and returning (_, false) as soon as it exceeds limit.
func estimateSize(v any, limit int) (int, bool) {
	rem := limit
	if !consumeSize(v, &rem) {
		return 0, false
	}
	return limit - rem, true
}

func consumeSize(v any, rem *int) bool {
	switch n := v.(type) {
	case nil:
		*rem -= 4
	case bool:
		*rem -= 5
	case json.Number:
		*rem -= len(n)
	case string:
		*rem -= len(n) + 2
	case map[string]any:
		*rem -= 2
		if *rem < 0 {
			return false
		}
		for k, x := range n {
			*rem -= len(k) + 4
			if *rem < 0 || !consumeSize(x, rem) {
				return false
			}
		}
		return true
	case []any:
		*rem -= 2
		if *rem < 0 {
			return false
		}
		for _, x := range n {
			*rem -= 1
			if *rem < 0 || !consumeSize(x, rem) {
				return false
			}
		}
		return true
	default:
		*rem -= 8
	}
	return *rem >= 0
}

// normalize turns json.Number into float64 so 1 and 1.0 compare equal in test.
func normalize(v any) any {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return n.String()
		}
		return f
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, x := range n {
			out[k] = normalize(x)
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, x := range n {
			out[i] = normalize(x)
		}
		return out
	}
	return v
}
