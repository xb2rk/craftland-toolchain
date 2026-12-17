package generation

import (
	"bytes"
	"encoding/json"
)

// SameCollection compares two StringCollection.json payloads: only
// the top-level Collection order may differ. Duplicates, exact
// positions and every other field are preserved; partial
// collections are never combined. Returns "exact", "reordered", or
// "different". (Moved from internal/merge/retry.go in refactor P3
// so isocompile can use it without importing merge.)
func SameCollection(prev, next []byte) string {
	if bytes.Equal(prev, next) {
		return "exact"
	}
	parse := func(data []byte) map[string]int {
		var obj map[string]json.RawMessage
		if json.Unmarshal(data, &obj) != nil || len(obj) != 1 {
			return nil
		}
		var rows []json.RawMessage
		if json.Unmarshal(obj["Collection"], &rows) != nil || rows == nil {
			return nil
		}
		counts := make(map[string]int, len(rows))
		for _, row := range rows {
			var entry map[string]json.RawMessage
			if json.Unmarshal(row, &entry) != nil || len(entry) != 2 || entry["Position"] == nil || entry["Input"] == nil {
				return nil
			}
			counts[string(row)]++
		}
		return counts
	}
	a, b := parse(prev), parse(next)
	if a == nil || b == nil || len(a) != len(b) {
		return "different"
	}
	for k, n := range a {
		if b[k] != n {
			return "different"
		}
	}
	return "reordered"
}
