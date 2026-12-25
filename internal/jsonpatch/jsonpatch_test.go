package jsonpatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func applyJSON(t *testing.T, doc, patch string) (any, error) {
	t.Helper()
	out, err := Apply([]byte(doc), []byte(patch))
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	return v, nil
}

func mustJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestApplyOperations(t *testing.T) {
	doc := `{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":3}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`
	cases := []struct {
		name, patch, want string
	}{
		{"replace member", `[{"op":"replace","path":"/captions/color","value":"#FFD400"}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":3}],"captions":{"color":"#FFD400"},"a/b":{"~k":1}}`},
		{"replace array item field", `[{"op":"replace","path":"/timeline/2/end","value":12.5}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":12.5}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"add new member", `[{"op":"add","path":"/output/cache","value":"refresh"}]`,
			`{"output":{"fps":30,"cache":"refresh"},"timeline":[{"end":1},{"end":2},{"end":3}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"insert and append", `[{"op":"add","path":"/timeline/0","value":{"end":0}},{"op":"add","path":"/timeline/-","value":{"end":9}}]`,
			`{"output":{"fps":30},"timeline":[{"end":0},{"end":1},{"end":2},{"end":3},{"end":9}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"remove array item", `[{"op":"remove","path":"/timeline/1"}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":3}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"move reorders clips", `[{"op":"move","from":"/timeline/0","path":"/timeline/2"}]`,
			`{"output":{"fps":30},"timeline":[{"end":2},{"end":3},{"end":1}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"copy is deep", `[{"op":"copy","from":"/timeline/0","path":"/timeline/-"},{"op":"replace","path":"/timeline/3/end","value":7}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":3},{"end":7}],"captions":{"color":"#fff"},"a/b":{"~k":1}}`},
		{"escaped pointer", `[{"op":"replace","path":"/a~1b/~0k","value":2}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":3}],"captions":{"color":"#fff"},"a/b":{"~k":2}}`},
		{"test passes", `[{"op":"test","path":"/output/fps","value":30.0},{"op":"remove","path":"/captions"}]`,
			`{"output":{"fps":30},"timeline":[{"end":1},{"end":2},{"end":3}],"a/b":{"~k":1}}`},
		{"empty patch", `[]`, doc},
	}
	for _, c := range cases {
		got, err := applyJSON(t, doc, c.patch)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if want := mustJSON(t, c.want); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s:\n got %v\nwant %v", c.name, got, want)
		}
	}
}

func TestApplyErrorsNameTheOperation(t *testing.T) {
	doc := `{"output":{"fps":30},"timeline":[{"end":1}]}`
	cases := []struct {
		name, patch string
		index       int
	}{
		{"not an array", `{"op":"add"}`, -1},
		{"replace missing member", `[{"op":"replace","path":"/output/cache","value":"refresh"}]`, 0},
		{"index out of range", `[{"op":"add","path":"/output/fps","value":60},{"op":"replace","path":"/timeline/5/end","value":2}]`, 1},
		{"leading zero index", `[{"op":"remove","path":"/timeline/01"}]`, 0},
		{"missing value", `[{"op":"add","path":"/output/x"}]`, 0},
		{"unknown op", `[{"op":"merge","path":"/output"}]`, 0},
		{"bad pointer", `[{"op":"remove","path":"output"}]`, 0},
		{"test fails", `[{"op":"test","path":"/output/fps","value":60}]`, 0},
		{"remove root", `[{"op":"remove","path":""}]`, 0},
		{"move into child", `[{"op":"move","from":"/output","path":"/output/x"}]`, 0},
		{"index into scalar", `[{"op":"add","path":"/output/fps/x","value":1}]`, 0},
	}
	for _, c := range cases {
		_, err := Apply([]byte(doc), []byte(c.patch))
		var pe *Error
		if !errors.As(err, &pe) {
			t.Fatalf("%s: expected *Error, got %v", c.name, err)
		}
		if pe.Index != c.index {
			t.Fatalf("%s: index = %d, want %d (%v)", c.name, pe.Index, c.index, pe)
		}
	}
}

func TestApplyKeepsNumbersAndInputIntact(t *testing.T) {
	doc := []byte(`{"seed":12345678901234567890,"timeline":[{"end":1}]}`)
	out, err := Apply(doc, []byte(`[{"op":"replace","path":"/timeline/0/end","value":2}]`))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"seed":12345678901234567890,"timeline":[{"end":2}]}`; string(out) != want {
		t.Fatalf("got %s, want %s", out, want)
	}
	if string(doc) != `{"seed":12345678901234567890,"timeline":[{"end":1}]}` {
		t.Fatal("input document must not change")
	}
}

func TestApplyRejectsCopyAmplification(t *testing.T) {
	doc := []byte(`{"seed":"` + strings.Repeat("a", 1024) + `"}`)
	ops := make([]string, 0, 30)
	for i := 0; i < 30; i++ {
		ops = append(ops, fmt.Sprintf(`{"op":"copy","from":"","path":"/k%d"}`, i))
	}
	patch := []byte("[" + strings.Join(ops, ",") + "]")

	_, err := Apply(doc, patch)
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("expected *Error for copy bomb, got %v", err)
	}
	if pe.Index < 0 || pe.Index >= 20 {
		t.Fatalf("expected copy bomb to abort early (index < 20), got index=%d err=%v", pe.Index, pe)
	}
}

func TestApplyBoundsDepth(t *testing.T) {
	nested := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	if _, err := Apply([]byte(`{"a":`+nested(MaxDepth-1)+`}`), []byte(`[]`)); err != nil {
		t.Fatalf("a document of the maximum depth: %v", err)
	}
	if _, err := Apply([]byte(`{"a":`+nested(MaxDepth)+`}`), []byte(`[]`)); err == nil {
		t.Fatal("a document that is too deep must be refused")
	}
	if _, err := Apply([]byte(`{}`), []byte(`[{"op":"add","path":"/a","value":`+nested(MaxDepth)+`}]`)); err == nil {
		t.Fatal("an added value that is too deep must be refused")
	}

	// Each step puts 60 more levels inside the last ones.
	inner := "/a" + strings.Repeat("/0", 59)
	doc := `{"a":` + strings.Repeat("[", 60) + "1" + strings.Repeat("]", 60) + `}`
	_, err := Apply([]byte(doc), []byte(`[{"op":"copy","from":"/a","path":"`+inner+`/0"}]`))
	var pe *Error
	if !errors.As(err, &pe) || pe.Index != 0 {
		t.Fatalf("err = %v, want the copy refused", err)
	}
}
