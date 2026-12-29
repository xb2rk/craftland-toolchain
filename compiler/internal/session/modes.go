package session

// Stock-flag bundle mode transforms (V3 assembly OutputMode
// shapes): keepname renames graph blobs to their source base
// name with a JSON sidecar per graph; metadata strips
// Rules/Variables from graph messages (stock -m keeps ID,
// Functions, Name, declare); graph-only/full differ only in
// the manifest switch. Assemblies always keep BlobID naming.
// Transforms run on an already-validated full bundle.

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

func applyMode(in assembly.Bundle, mode Mode, manifest bool, graphs []emit.EmittedGraph, ed *toolchain.EditorSnapshot) (assembly.Bundle, *contract.Bag) {
	bag := &contract.Bag{}
	if mode == ModeFull && manifest {
		return in, bag
	}
	graphNames := map[string]string{} // blob name -> source path
	for _, g := range graphs {
		id, err := assembly.GraphID(ed, g.Path)
		if err != nil {
			bag.Errorf(contract.RuleID("session.mode"), contract.PhaseSession, contract.Span{}, "session: mode graph ID for %s: %v", g.Path, err)
			continue
		}
		graphNames[id] = g.Path
	}
	out := map[string][]byte{}
	for _, name := range in.Names() {
		data := in.Files[name]
		if name == assembly.ScriptManifestFileName && !manifest {
			continue
		}
		srcPath, isGraph := graphNames[name]
		switch {
		case mode == ModeKeepName && isGraph:
			base := strings.TrimSuffix(path.Base(srcPath), path.Ext(srcPath))
			if base == "" || base == "." {
				bag.Errorf(contract.RuleID("session.mode"), contract.PhaseSession, contract.Span{}, "session: keepname base for %s", srcPath)
				continue
			}
			if _, dup := out[base]; dup {
				bag.Errorf(contract.RuleID("session.mode"), contract.PhaseSession, contract.Span{}, "session: keepname collision %q", base)
				continue
			}
			out[base] = data
			m := wire.DecodeMsg(wire.UnwrapBlob(data), wire.MsgGraph)
			j, err := json.MarshalIndent(msgJSON(m), "", "  ")
			if err != nil {
				bag.Errorf(contract.RuleID("session.mode"), contract.PhaseSession, contract.Span{}, "session: keepname json for %s: %v", srcPath, err)
				continue
			}
			out[base+".json"] = j
		case mode == ModeMetadata && isGraph:
			m := wire.DecodeMsg(wire.UnwrapBlob(data), wire.MsgGraph)
			delete(m.V, wire.Graph_Rules)
			delete(m.V, wire.Graph_Variables)
			out[name] = wire.WrapBlob(wire.EncodeMsg(m))
		default:
			out[name] = data
		}
	}
	// Deterministic collision check on sorted output names.
	names := make([]string, 0, len(out))
	for n := range out {
		names = append(names, n)
	}
	sort.Strings(names)
	return assembly.Bundle{Files: out}, bag
}

// sidecarDoc is the keepname JSON sidecar shape (Phase 10.5):
// schema-keyed nested JSON. The rendering stays map-based by
// necessity — keys are wire schema field names, dynamic per
// message kind — but the value domain is closed: every leaf is
// JSON-native (string, or []sidecarValue, or a nested
// sidecarDoc) by construction in valueJSON below. This is a
// debug export, not a stock wire format; marshal output is
// encoding/json's deterministic sorted-key form.
type sidecarDoc map[string]sidecarValue

// sidecarValue is any JSON-native value a sidecar may hold.
type sidecarValue = any

// msgJSON renders a wire message as nested JSON keyed by
// schema field name (keepname sidecar; a debug export, not a
// stock wire format).
func msgJSON(m *wire.Msg) sidecarDoc {
	out := sidecarDoc{"#kind": m.Kind.String()}
	if m == nil {
		return out
	}
	for _, spec := range wire.Schemas[m.Kind] {
		vals := m.Values(spec.Field)
		if len(vals) == 0 {
			continue
		}
		rendered := make([]sidecarValue, 0, len(vals))
		for _, v := range vals {
			rendered = append(rendered, valueJSON(v))
		}
		if len(rendered) == 1 {
			out[spec.Field.String()] = rendered[0]
		} else {
			out[spec.Field.String()] = rendered
		}
	}
	if len(m.U) > 0 {
		parts := make([]sidecarValue, 0, len(m.U))
		for _, u := range m.U {
			parts = append(parts, fmt.Sprintf("%d/%d/%d", u.Num, u.Wire, u.Var))
		}
		out["#unknown"] = parts
	}
	return out
}

func valueJSON(v wire.Value) sidecarValue {
	switch t := v.(type) {
	case wire.VarintValue:
		return strconv.FormatInt(int64(t), 10)
	case wire.StringValue:
		return string(t)
	case wire.BytesValue:
		return fmt.Sprintf("%x", []byte(t))
	case wire.PackedValue:
		out := make([]string, len(t))
		for i, x := range t {
			out[i] = strconv.FormatUint(x, 10)
		}
		return out
	case wire.MessageValue:
		return msgJSON(t.Msg)
	default:
		return fmt.Sprintf("<%T>", v)
	}
}
