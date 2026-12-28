package devalue

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUnflattenObjectsArraysAndPrimitives(t *testing.T) {
	data := `[{"a":1,"b":2,"c":3},"x",[3,4],42,true]`
	v, err := Unflatten(json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mustJSON(t, v), `{"a":"x","b":[42,true],"c":42}`; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestUnflattenSpecialIndexes(t *testing.T) {
	v, err := Unflatten(json.RawMessage(`[[-1,-2,-3,-4,-5,-6]]`))
	if err != nil {
		t.Fatal(err)
	}
	arr := v.([]any)
	for i, x := range arr {
		if x != nil {
			t.Fatalf("special %d: got %v, want nil", i, x)
		}
	}
}

func TestUnflattenTypedValues(t *testing.T) {
	data := `[{"d":1,"s":2,"m":3,"n":4,"o":5,"big":6,"re":7,"u":8},` +
		`["Date","2026-12-28T00:00:00.000Z"],["Set",9],["Map",9,10],["null","k",10],["Object",9],["BigInt","12"],["RegExp","a+","i"],["unknown"],"one",11,"two"]`
	v, err := Unflatten(json.RawMessage(data))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"big":"12","d":"2026-12-28T00:00:00.000Z","m":{"one":11},"n":{"k":11},"o":"one","re":"a+","s":["one"],"u":null}`
	if got := mustJSON(t, v); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestUnflattenSharedReferenceIsReused(t *testing.T) {
	v, err := Unflatten(json.RawMessage(`[{"a":1,"b":1},{"x":2},7]`))
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, v); got != `{"a":{"x":7},"b":{"x":7}}` {
		t.Fatal(got)
	}
}

func TestUnflattenErrors(t *testing.T) {
	cases := map[string]string{
		"not json":       `{`,
		"not an array":   `{"a":1}`,
		"empty":          `[]`,
		"out of range":   `[[5]]`,
		"bad index":      `[["Set","x"]]`,
		"cycle":          `[{"a":0}]`,
		"bad tag arg":    `[["Date",1]]`,
		"bad map key":    `[["Map",1,1],5]`,
		"bad object ref": `[{"a":"x"}]`,
		"bad array ref":  `[[1.5]]`,
		"short map":      `[["Map",1]]`,
		"null key":       `[["null",1,1]]`,
		"object no arg":  `[["Object"]]`,
		"object bad ref": `[["Object","x"]]`,
		"set bad target": `[["Set",9]]`,
		"map bad value":  `[["Map",1,"x"],"k"]`,
		"map value oor":  `[["Map",1,9],"k"]`,
		"map key ref":    `[["Map","x",1],"k"]`,
		"map key oor":    `[["Map",9,1],"k"]`,
		"null bad value": `[["null","k","x"]]`,
	}
	for name, data := range cases {
		if _, err := Unflatten(json.RawMessage(data)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestUnflattenTooDeep(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	n := maxDepth + 5
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("[")
		b.WriteString(itoa(i + 1))
		b.WriteString("]")
	}
	b.WriteString(",0]")
	if _, err := Unflatten(json.RawMessage(b.String())); err == nil || !strings.Contains(err.Error(), "deep") {
		t.Fatalf("expected depth error, got %v", err)
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestDecodePageNode(t *testing.T) {
	body := `{"type":"data","nodes":[{"type":"data","data":[{"x":1},1]},null,{"type":"skip"},{"type":"data","data":[{"listing":1},{"id":2},240980]}]}` + "\n" + `{"type":"chunk"}`
	var out struct {
		Listing struct {
			ID int `json:"id"`
		} `json:"listing"`
	}
	if err := DecodeLastNode([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if out.Listing.ID != 240980 {
		t.Fatalf("got %d", out.Listing.ID)
	}
}

func TestDecodeLastNodeErrors(t *testing.T) {
	var out map[string]any
	cases := map[string]string{
		"not json":     `nope`,
		"redirect":     `{"type":"redirect","location":"/nl"}`,
		"error":        `{"type":"error","error":{"message":"boom"}}`,
		"no data node": `{"type":"data","nodes":[null,{"type":"skip"}]}`,
		"bad node":     `{"type":"data","nodes":[{"type":"data","data":{}}]}`,
		"bad target":   `{"type":"data","nodes":[{"type":"data","data":["str"]}]}`,
	}
	for name, body := range cases {
		if err := DecodeLastNode([]byte(body), &out); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestDecodeLastNodeMarshalFailure(t *testing.T) {
	orig := marshal
	defer func() { marshal = orig }()
	marshal = func(any) ([]byte, error) { return nil, errTest }
	var out map[string]any
	if err := DecodeLastNode([]byte(`{"type":"data","nodes":[{"type":"data","data":[{}]}]}`), &out); err == nil {
		t.Fatal("expected error")
	}
}

var errTest = jsonErr("test")

type jsonErr string

func (e jsonErr) Error() string { return string(e) }

// Shared references expand when re-encoded; 40 levels of [i+1,i+1] would be
// 2^40 nodes. Decoding must refuse it quickly instead of running forever.
func TestUnflattenRefusesExponentialExpansion(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 40; i++ {
		b.WriteString("[" + itoa(i+1) + "," + itoa(i+1) + "],")
	}
	b.WriteString(`"leaf"]`)
	if _, err := Unflatten(json.RawMessage(b.String())); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}
}

// Few nodes can still be many bytes: a 1 MB string used 2^7 times would
// re-encode to 128 MB.
func TestUnflattenRefusesLargeExpandedBytes(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 7; i++ {
		b.WriteString("[" + itoa(i+1) + "," + itoa(i+1) + "],")
	}
	b.WriteString(`"` + strings.Repeat("x", 1<<20) + `"]`)
	if _, err := Unflatten(json.RawMessage(b.String())); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}
}
