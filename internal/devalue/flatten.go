package devalue

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Flatten encodes a JSON-like tree (maps, slices, strings, numbers, bools,
// nil) into the devalue array form. It is the inverse of Unflatten for such
// trees and is used to build test fixtures.
func Flatten(v any) (json.RawMessage, error) {
	var out []any
	var add func(v any) (int, error)
	add = func(v any) (int, error) {
		if v == nil {
			return -1, nil
		}
		i := len(out)
		out = append(out, nil)
		switch t := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			obj := map[string]int{}
			for _, k := range keys {
				n, err := add(t[k])
				if err != nil {
					return 0, err
				}
				obj[k] = n
			}
			out[i] = obj
		case []any:
			arr := make([]int, len(t))
			for n, x := range t {
				idx, err := add(x)
				if err != nil {
					return 0, err
				}
				arr[n] = idx
			}
			out[i] = arr
		case string, bool, float64, json.Number, int:
			out[i] = t
		default:
			return 0, fmt.Errorf("devalue: cannot flatten %T", v)
		}
		return i, nil
	}
	if _, err := add(v); err != nil {
		return nil, err
	}
	if len(out) == 0 { // a nil root
		out = append(out, nil)
	}
	return marshal(out)
}
