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

// MaxWork caps, in estimated JSON bytes, how much of the document one patch
// may measure, copy, compare or shift. Each operation is charged only for the
// values it touches, so ordinary patches cost a few times their own size and
// stay far below it; without the cap ~1000 cheap operations against a 2 MiB
// document would each walk the whole tree (CPU DoS on the shared API).
const MaxWork = 16 * MaxOutputBytes

// MaxDepth caps how deeply the document may nest. Every walk over it is
// recursive, and patches could otherwise stack values until those walks need
// gigabytes of goroutine stack.
const MaxDepth = 100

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
	if tooDeep(root, MaxDepth) {
		return nil, &Error{Index: -1, Message: errTooDeep.Error()}
	}
	// size tracks estimateSize(root) incrementally: one full walk here, then
	// each operation adjusts it by the size of what it adds or removes.
	size, ok := estimateSize(root, MaxOutputBytes)
	if !ok {
		return nil, &Error{Index: -1, Message: fmt.Sprintf("document exceeds %d byte limit", MaxOutputBytes)}
	}
	w := &work{left: MaxWork}
	for i, op := range ops {
		root, size, err = applyOne(root, op, size, w)
		if err != nil {
			return nil, &Error{Index: i, Op: op.Op, Path: op.Path, Message: err.Error()}
		}
		if size > MaxOutputBytes {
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

// applyOne applies op to root, whose estimated size is size, and returns the
// new root and its estimated size. w is charged for every value it measures,
// compares or copies and every array element it shifts.
func applyOne(root any, op Operation, size int, w *work) (any, int, error) {
	path, err := parsePointer(op.Path)
	if err != nil {
		return nil, 0, err
	}
	value := func() (any, int, error) {
		if len(op.Value) == 0 {
			return nil, 0, fmt.Errorf("%q requires a value", op.Op)
		}
		v, err := decode(op.Value)
		if err != nil {
			return nil, 0, err
		}
		n, err := w.measure(v)
		if err != nil {
			return nil, 0, err
		}
		if tooDeep(v, MaxDepth-len(path)) {
			return nil, 0, errTooDeep
		}
		return v, n, nil
	}
	switch op.Op {
	case "add":
		v, vs, err := value()
		if err != nil {
			return nil, 0, err
		}
		d, err := addDelta(root, path, vs, size, w)
		if err != nil {
			return nil, 0, err
		}
		root, err = add(root, path, v)
		return root, size + d, err
	case "remove":
		if len(path) == 0 {
			return nil, 0, fmt.Errorf("cannot remove the whole document")
		}
		d, err := removeDelta(root, path, w)
		if err != nil {
			return nil, 0, err
		}
		root, err = update(root, path, removeIn)
		return root, size + d, err
	case "replace":
		v, vs, err := value()
		if err != nil {
			return nil, 0, err
		}
		if len(path) == 0 {
			return v, vs, nil
		}
		old, err := get(root, path)
		if err != nil {
			return nil, 0, err
		}
		os, err := w.measure(old)
		if err != nil {
			return nil, 0, err
		}
		root, err = update(root, path, func(c any, key string) (any, error) { return replaceIn(c, key, v) })
		return root, size + vs - os, err
	case "test":
		v, _, err := value()
		if err != nil {
			return nil, 0, err
		}
		cur, err := get(root, path)
		if err != nil {
			return nil, 0, err
		}
		if _, err := w.measure(cur); err != nil {
			return nil, 0, err
		}
		if !reflect.DeepEqual(normalize(cur), normalize(v)) {
			return nil, 0, fmt.Errorf("test failed: value differs")
		}
		return root, size, nil
	case "move", "copy":
		from, err := parsePointer(op.From)
		if err != nil {
			return nil, 0, fmt.Errorf("from: %w", err)
		}
		v, err := get(root, from)
		if err != nil {
			return nil, 0, fmt.Errorf("from: %w", err)
		}
		if op.Op == "move" && op.From == op.Path {
			return root, size, nil
		}
		vs, err := w.measure(v)
		if err != nil {
			return nil, 0, err
		}
		if tooDeep(v, MaxDepth-len(path)) {
			return nil, 0, errTooDeep
		}
		if op.Op == "move" {
			if len(from) == 0 || strings.HasPrefix(op.Path, op.From+"/") {
				return nil, 0, fmt.Errorf("cannot move a value into itself")
			}
			d, err := removeDelta(root, from, w)
			if err != nil {
				return nil, 0, err
			}
			if root, err = update(root, from, removeIn); err != nil {
				return nil, 0, fmt.Errorf("from: %w", err)
			}
			size += d
		} else {
			budget := MaxOutputBytes - size
			v, err = deepCopyBounded(v, &budget)
			if err != nil {
				return nil, 0, err
			}
			if err := w.charge(vs); err != nil {
				return nil, 0, err
			}
		}
		d, err := addDelta(root, path, vs, size, w)
		if err != nil {
			return nil, 0, err
		}
		root, err = add(root, path, v)
		return root, size + d, err
	case "":
		return nil, 0, fmt.Errorf("missing op")
	default:
		return nil, 0, fmt.Errorf("unknown op %q (want add, remove, replace, move, copy or test)", op.Op)
	}
}

var errTooDeep = fmt.Errorf("the document may nest at most %d levels deep", MaxDepth)

// tooDeep reports whether v nests more than max containers.
func tooDeep(v any, max int) bool {
	switch n := v.(type) {
	case map[string]any:
		if max <= 0 {
			return true
		}
		for _, x := range n {
			if tooDeep(x, max-1) {
				return true
			}
		}
	case []any:
		if max <= 0 {
			return true
		}
		for _, x := range n {
			if tooDeep(x, max-1) {
				return true
			}
		}
	}
	return false
}

// work is the remaining MaxWork budget of one Apply call.
type work struct{ left int }

func (w *work) charge(n int) error {
	w.left -= n
	if w.left < 0 {
		return fmt.Errorf("patch is too expensive: it touches more than %d bytes of the document in total", MaxWork)
	}
	return nil
}

// measure returns estimateSize(v), charging it to the budget.
func (w *work) measure(v any) (int, error) {
	if w.left < 0 {
		return 0, w.charge(0)
	}
	n, ok := estimateSize(v, w.left)
	if !ok {
		return 0, w.charge(w.left + 1)
	}
	return n, w.charge(n)
}

// addDelta is how much adding a value of estimated size vs at path changes the
// document's estimated size (cur). Errors other than the work budget are left
// for add to report.
func addDelta(root any, path []string, vs, cur int, w *work) (int, error) {
	if len(path) == 0 {
		return vs - cur, nil
	}
	parent, err := get(root, path[:len(path)-1])
	if err != nil {
		return 0, nil
	}
	key := path[len(path)-1]
	switch n := parent.(type) {
	case map[string]any:
		if old, ok := n[key]; ok {
			os, err := w.measure(old)
			return vs - os, err
		}
		return len(key) + 4 + vs, nil
	case []any:
		if key != "-" {
			if idx, err := index(key, len(n), true); err == nil {
				if err := w.charge(len(n) - idx); err != nil {
					return 0, err
				}
			}
		}
		return 1 + vs, nil
	}
	return 0, nil
}

// removeDelta is how much removing the value at path (non-empty) changes the
// document's estimated size. Errors other than the work budget are left for
// the removal to report.
func removeDelta(root any, path []string, w *work) (int, error) {
	parent, err := get(root, path[:len(path)-1])
	if err != nil {
		return 0, nil
	}
	key := path[len(path)-1]
	switch n := parent.(type) {
	case map[string]any:
		old, ok := n[key]
		if !ok {
			return 0, nil
		}
		os, err := w.measure(old)
		return -(len(key) + 4 + os), err
	case []any:
		idx, err := index(key, len(n), false)
		if err != nil {
			return 0, nil
		}
		os, err := w.measure(n[idx])
		if err != nil {
			return 0, err
		}
		return -(1 + os), w.charge(len(n) - idx)
	}
	return 0, nil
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
