package jsonpatch

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The running size Apply keeps must equal a full re-measure after every
// operation, or the output-size cap would drift.
func TestIncrementalSizeMatchesFullMeasure(t *testing.T) {
	root, err := decode([]byte(`{"a":[1,2,3],"m":{"x":"yy","z":null},"s":"str","t":true}`))
	if err != nil {
		t.Fatal(err)
	}
	size, _ := estimateSize(root, MaxOutputBytes)
	ops := []Operation{
		{Op: "add", Path: "/a/0", Value: []byte(`{"k":[10,20]}`)},
		{Op: "add", Path: "/a/-", Value: []byte(`"tail"`)},
		{Op: "add", Path: "/m/x", Value: []byte(`[1,2,3,4,5]`)},
		{Op: "add", Path: "/new", Value: []byte(`12.5`)},
		{Op: "remove", Path: "/a/1"},
		{Op: "remove", Path: "/m/z"},
		{Op: "replace", Path: "/s", Value: []byte(`{"deep":{"er":"value"}}`)},
		{Op: "replace", Path: "/a/0", Value: []byte(`false`)},
		{Op: "move", From: "/m/x", Path: "/moved"},
		{Op: "move", From: "/a/0", Path: "/a/-"},
		{Op: "move", From: "/s", Path: "/t"},
		{Op: "copy", From: "/moved", Path: "/copied"},
		{Op: "copy", From: "/a", Path: "/m/arr"},
		{Op: "test", Path: "/new", Value: []byte(`12.5`)},
		{Op: "move", From: "/new", Path: "/new"},
		{Op: "replace", Path: "", Value: []byte(`{"fresh":[1]}`)},
		{Op: "add", Path: "", Value: []byte(`["whole"]`)},
	}
	w := &work{left: MaxWork}
	for i, op := range ops {
		root, size, err = applyOne(root, op, size, w)
		if err != nil {
			t.Fatalf("op %d %+v: %v", i, op, err)
		}
		want, _ := estimateSize(root, MaxOutputBytes)
		if size != want {
			t.Fatalf("after op %d %s %s: running size %d, full measure %d", i, op.Op, op.Path, size, want)
		}
	}
}

// Audit lead: ~1000 cheap operations against a ~2 MiB document used to walk
// the whole tree each time (~1e9 node visits). Each pattern must now either
// cost O(touched) and succeed, or hit the work budget quickly.
func TestApplyBoundsWorkOnLargeDocuments(t *testing.T) {
	zeros := strings.TrimSuffix(strings.Repeat("0,", 900_000), ",")
	doc := []byte(`{"big":[` + zeros + `],"k":1}`)

	run := func(name string, cycle ...string) error {
		t.Helper()
		ops := make([]string, 999)
		for i := range ops {
			ops[i] = cycle[i%len(cycle)]
		}
		start := time.Now()
		_, err := Apply(doc, []byte("["+strings.Join(ops, ",")+"]"))
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		return err
	}

	if err := run("no-op moves", `{"op":"move","from":"/k","path":"/k"}`); err != nil {
		t.Errorf("no-op moves on a large document must succeed: %v", err)
	}
	if err := run("leaf tests", `{"op":"test","path":"/k","value":1}`); err != nil {
		t.Errorf("leaf tests on a large document must succeed: %v", err)
	}
	for name, cycle := range map[string][]string{
		"front inserts": {`{"op":"add","path":"/big/0","value":0}`},
		"front removes": {`{"op":"remove","path":"/big/0"}`},
		"large move ping-pong": {
			`{"op":"move","from":"/big","path":"/big2"}`,
			`{"op":"move","from":"/big2","path":"/big"}`,
		},
		"large replace ping-pong": {
			`{"op":"copy","from":"/k","path":"/small"}`,
			`{"op":"test","path":"/big/0","value":0}`,
			`{"op":"replace","path":"/k","value":1}`,
			`{"op":"move","from":"/big","path":"/big"}`,
			`{"op":"test","path":"/big","value":[]}`,
		},
	} {
		err := run(name, cycle...)
		var pe *Error
		if !errors.As(err, &pe) {
			t.Errorf("%s: want *Error, got %v", name, err)
			continue
		}
		if name == "large replace ping-pong" {
			// A whole-array test is measured once, then fails on the value.
			if pe.Index != 4 || !strings.Contains(pe.Message, "test failed") {
				t.Errorf("%s: want value mismatch at op 4, got %v", name, pe)
			}
			continue
		}
		if !strings.Contains(pe.Message, "too expensive") {
			t.Errorf("%s: want work-budget error, got %v", name, pe)
		}
	}
}

// Ordinary revise patches: many small edits to a realistic timeline.
func TestApplyAllowsManySmallEdits(t *testing.T) {
	clips := make([]string, 300)
	for i := range clips {
		clips[i] = fmt.Sprintf(`{"source":"s%d","start":%d,"end":%d,"captions":{"text":"%s"}}`, i, i, i+1, strings.Repeat("x", 200))
	}
	doc := []byte(`{"timeline":[` + strings.Join(clips, ",") + `]}`)
	ops := make([]string, 0, 1000)
	for i := 0; i < 1000; i++ {
		ops = append(ops, fmt.Sprintf(`{"op":"replace","path":"/timeline/%d/end","value":%d.5}`, i%300, i%300))
	}
	if _, err := Apply(doc, []byte("["+strings.Join(ops, ",")+"]")); err != nil {
		t.Fatalf("1000 small edits must apply: %v", err)
	}
}
