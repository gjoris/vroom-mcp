// Package devalue decodes the "devalue" format that SvelteKit uses for its
// __data.json endpoints into plain Go values.
//
// The input is treated as untrusted data: it is only parsed as JSON and
// re-assembled; nothing in it is evaluated. Cycles and very deep nesting are
// rejected instead of followed.
package devalue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

const (
	maxDepth = 200
	// maxExpanded caps the expanded size of a value in bytes of input JSON
	// (each element counts its own raw length once per use). Shared
	// references are written out once per use when re-encoded, so a small
	// input could otherwise expand exponentially. Real vroom.be pages, up to
	// about 1 MB, stay far below.
	maxExpanded = 64 << 20
)

// marshal is replaced in tests.
var marshal = json.Marshal

type decoder struct {
	raw   []json.RawMessage
	memo  map[int]any
	size  map[int]int  // expanded size per index (see maxExpanded)
	state map[int]bool // true while an index is being decoded (cycle guard)
}

// Unflatten turns a devalue array (root at index 0) into nested
// map[string]any / []any / json.Number / string / bool / nil values.
func Unflatten(data json.RawMessage) (any, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("devalue: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("devalue: empty value list")
	}
	d := &decoder{raw: raw, memo: map[int]any{}, size: map[int]int{}, state: map[int]bool{}}
	return d.value(0, 0)
}

// child decodes a referenced value and adds its expanded size to *total.
func (d *decoder) child(i, depth int, total *int) (any, error) {
	v, err := d.value(i, depth)
	if err != nil {
		return nil, err
	}
	if i >= 0 {
		*total += d.size[i]
	} else {
		*total++ // a sentinel such as undefined still takes a slot
	}
	if *total > maxExpanded {
		return nil, errors.New("devalue: value too large when expanded")
	}
	return v, nil
}

func (d *decoder) value(i, depth int) (any, error) {
	if i < 0 { // -1 undefined, -2 hole, -3 NaN, -4/-5 ±Inf, -6 -0
		return nil, nil
	}
	if i >= len(d.raw) {
		return nil, fmt.Errorf("devalue: index %d out of range", i)
	}
	if depth > maxDepth {
		return nil, errors.New("devalue: value nested too deep")
	}
	if v, ok := d.memo[i]; ok {
		return v, nil
	}
	if d.state[i] {
		return nil, fmt.Errorf("devalue: cycle at index %d", i)
	}
	d.state[i] = true
	defer delete(d.state, i)

	total := len(d.raw[i])
	v, err := d.decode(d.raw[i], depth, &total)
	if err != nil {
		return nil, err
	}
	d.memo[i] = v
	d.size[i] = total
	return v, nil
}

func (d *decoder) decode(raw json.RawMessage, depth int, total *int) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	switch {
	case len(trimmed) > 0 && trimmed[0] == '{':
		var obj map[string]json.RawMessage
		_ = json.Unmarshal(trimmed, &obj) // valid JSON: the outer array parsed
		out := make(map[string]any, len(obj))
		for k, r := range obj {
			idx, err := index(r)
			if err != nil {
				return nil, err
			}
			if out[k], err = d.child(idx, depth+1, total); err != nil {
				return nil, err
			}
		}
		return out, nil
	case len(trimmed) > 0 && trimmed[0] == '[':
		var arr []json.RawMessage
		_ = json.Unmarshal(trimmed, &arr)
		var tag string
		if len(arr) > 0 && json.Unmarshal(arr[0], &tag) == nil {
			return d.tagged(tag, arr[1:], depth, total)
		}
		out := make([]any, len(arr))
		for n, r := range arr {
			idx, err := index(r)
			if err != nil {
				return nil, err
			}
			if out[n], err = d.child(idx, depth+1, total); err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var v any
		_ = dec.Decode(&v)
		return v, nil
	}
}

// tagged decodes the typed forms ["Date", iso], ["Set", ...], ["Map", k, v, ...],
// ["null", key, v, ...], ["Object", v], ["BigInt", s] and ["RegExp", src, flags].
func (d *decoder) tagged(tag string, args []json.RawMessage, depth int, total *int) (any, error) {
	switch tag {
	case "Date", "BigInt", "RegExp":
		var s string
		if len(args) == 0 || json.Unmarshal(args[0], &s) != nil {
			return nil, fmt.Errorf("devalue: %s needs a string", tag)
		}
		return s, nil
	case "Object":
		idx, err := firstIndex(args)
		if err != nil {
			return nil, err
		}
		return d.child(idx, depth+1, total)
	case "Set":
		out := make([]any, 0, len(args))
		for _, r := range args {
			idx, err := index(r)
			if err != nil {
				return nil, err
			}
			v, err := d.child(idx, depth+1, total)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case "Map", "null":
		if len(args)%2 != 0 {
			return nil, fmt.Errorf("devalue: %s needs key/value pairs", tag)
		}
		out := map[string]any{}
		for n := 0; n < len(args); n += 2 {
			key, err := d.key(tag, args[n], depth, total)
			if err != nil {
				return nil, err
			}
			idx, err := index(args[n+1])
			if err != nil {
				return nil, err
			}
			if out[key], err = d.child(idx, depth+1, total); err != nil {
				return nil, err
			}
		}
		return out, nil
	default:
		return nil, nil // unknown custom type: drop it rather than guess
	}
}

// key reads a map key: a literal string for null-prototype objects, an index
// to a string value for Maps.
func (d *decoder) key(tag string, r json.RawMessage, depth int, total *int) (string, error) {
	if tag == "null" {
		var s string
		if json.Unmarshal(r, &s) != nil {
			return "", errors.New("devalue: object key must be a string")
		}
		return s, nil
	}
	idx, err := index(r)
	if err != nil {
		return "", err
	}
	v, err := d.child(idx, depth+1, total)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", errors.New("devalue: map key must be a string")
	}
	return s, nil
}

func firstIndex(args []json.RawMessage) (int, error) {
	if len(args) == 0 {
		return 0, errors.New("devalue: missing value")
	}
	return index(args[0])
}

func index(r json.RawMessage) (int, error) {
	i, err := strconv.Atoi(string(bytes.TrimSpace(r)))
	if err != nil {
		return 0, fmt.Errorf("devalue: bad reference %s", r)
	}
	return i, nil
}

// envelope is the outer shape of a SvelteKit __data.json response.
type envelope struct {
	Type  string `json:"type"`
	Nodes []*struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	} `json:"nodes"`
	Location string `json:"location"`
	Error    any    `json:"error"`
}

// DecodeLastNode decodes the data of the last "data" node of a SvelteKit
// __data.json response (the page's own load result) into out. Only the first
// line is read; streamed chunks after it are ignored.
func DecodeLastNode(body []byte, out any) error {
	if i := bytes.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("devalue: response is not SvelteKit data: %w", err)
	}
	if env.Type != "data" {
		return fmt.Errorf("devalue: unexpected response type %q", env.Type)
	}
	var node json.RawMessage
	for _, n := range env.Nodes {
		if n != nil && n.Type == "data" {
			node = n.Data
		}
	}
	if node == nil {
		return errors.New("devalue: response has no data node")
	}
	v, err := Unflatten(node)
	if err != nil {
		return err
	}
	b, err := marshal(v)
	if err != nil {
		return fmt.Errorf("devalue: %w", err)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("devalue: unexpected data shape: %w", err)
	}
	return nil
}
