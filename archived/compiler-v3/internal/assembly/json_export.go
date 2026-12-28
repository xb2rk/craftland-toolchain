package assembly

import (
	"bytes"
	"encoding/json"
	"sort"

	"craftland/compiler-v3/internal/wire"
)

// ExportJSON renders a wire.Msg as JSON using schema field names.
// Best-effort exporter for -k mode (layout evidence exists; exact stock JSON
// shape may differ). Uses schema names and deterministic field-number order.
func ExportJSON(m *wire.Msg, schema string) ([]byte, error) {
	v := msgToJSON(m, schema)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "    ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func msgToJSON(m *wire.Msg, schema string) any {
	if m == nil {
		return nil
	}
	out := map[string]any{}
	sch := wire.Schemas[schema]
	nums := make([]int, 0, len(m.V))
	for n := range m.V {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	for _, n := range nums {
		spec, ok := sch[n]
		if !ok {
			continue
		}
		vals := m.V[n]
		if len(vals) == 0 {
			continue
		}
		name := spec.Name
		if spec.Kind == wire.KPacked {
			arr := make([]any, 0)
			for _, vv := range vals {
				switch x := vv.(type) {
				case []uint64:
					for _, u := range x {
						arr = append(arr, u)
					}
				default:
					arr = append(arr, vv)
				}
			}
			out[name] = arr
			continue
		}
		if len(vals) > 1 {
			arr := make([]any, 0, len(vals))
			for _, vv := range vals {
				arr = append(arr, valueToJSON(vv, spec))
			}
			out[name] = arr
			continue
		}
		out[name] = valueToJSON(vals[0], spec)
	}
	return out
}

func valueToJSON(v any, spec wire.FSpec) any {
	switch x := v.(type) {
	case *wire.Msg:
		return msgToJSON(x, spec.Sub)
	case uint64:
		return x
	case string:
		return x
	case []byte:
		return x
	default:
		return x
	}
}
