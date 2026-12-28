package devalue

import (
	"encoding/json"
	"testing"
)

func TestFlattenRoundTrip(t *testing.T) {
	src := `{"a":[1,"x",true,null,{"b":2.5}],"c":{},"d":[]}`
	var tree any
	if err := json.Unmarshal([]byte(src), &tree); err != nil {
		t.Fatal(err)
	}
	flat, err := Flatten(tree)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Unflatten(flat)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, back); got != src {
		t.Fatalf("got %s want %s", got, src)
	}
	if _, err := Flatten(map[string]any{"n": 3}); err != nil {
		t.Fatal(err)
	}
	if flat, err := Flatten(nil); err != nil || string(flat) != "[null]" {
		t.Fatalf("nil root: %s %v", flat, err)
	}
}

func TestFlattenRejectsUnknownTypes(t *testing.T) {
	for _, v := range []any{struct{}{}, map[string]any{"x": struct{}{}}, []any{struct{}{}}} {
		if _, err := Flatten(v); err == nil {
			t.Errorf("%T: expected error", v)
		}
	}
}
