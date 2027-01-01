package editorgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

// assetObj is a JSON object with insertion order preserved:
// the stock generator iterates settings maps in file order
// (JS Object.entries), so generation must too.
type assetObj struct {
	keys []string
	vals map[string]any
}

func (o *assetObj) get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[key]
	return v, ok
}

func (o *assetObj) str(key string) string {
	if v, ok := o.get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func (o *assetObj) num(key string) (int64, bool) {
	if v, ok := o.get(key); ok {
		if n, ok := v.(json.Number); ok {
			if i, err := n.Int64(); err == nil {
				return i, true
			}
		}
	}
	return 0, false
}

func (o *assetObj) obj(key string) *assetObj {
	if v, ok := o.get(key); ok {
		if sub, ok := v.(*assetObj); ok {
			return sub
		}
	}
	return nil
}

func (o *assetObj) arr(key string) []any {
	if v, ok := o.get(key); ok {
		if a, ok := v.([]any); ok {
			return a
		}
	}
	return nil
}

// entries returns key/value pairs in file order.
func (o *assetObj) entries() [][2]any {
	if o == nil {
		return nil
	}
	out := make([][2]any, 0, len(o.keys))
	for _, k := range o.keys {
		out = append(out, [2]any{k, o.vals[k]})
	}
	return out
}

func parseOrderedValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := &assetObj{vals: map[string]any{}}
			for dec.More() {
				ktok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := ktok.(string)
				val, err := parseOrderedValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := o.vals[key]; !dup {
					o.keys = append(o.keys, key)
				}
				o.vals[key] = val
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			var arr []any
			for dec.More() {
				val, err := parseOrderedValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("editorgen: unexpected delimiter %q", t)
	default:
		return tok, nil
	}
}

// loadAssetFile reads one editor settings asset: a JSON
// document followed by a trailing `//"{FE:{...}}` provenance
// line, which the first-value decode naturally stops before.
func loadAssetFile(path string) (*assetObj, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := loadAssetBytes(data)
	if err != nil {
		return nil, fmt.Errorf("editorgen: parse %s: %w", path, err)
	}
	return doc, nil
}

// loadAssetBytes decodes one ordered JSON document from
// bytes (package .eca entries read from library zips).
func loadAssetBytes(data []byte) (*assetObj, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseOrderedValue(dec)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*assetObj)
	if !ok {
		return nil, fmt.Errorf("editorgen: top level is not an object")
	}
	return o, nil
}

// numVal renders a decoded JSON scalar for enum values:
// integers plainly, floats via Go's shortest form (matching
// JS Number#toString for the ranges settings carry).
func numVal(v any) string {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return strconv.FormatInt(i, 10)
		}
		if f, err := n.Float64(); err == nil {
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
		return n.String()
	case string:
		return n
	case bool:
		if n {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", n)
	}
}
