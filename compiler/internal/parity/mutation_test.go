package parity_test

// Mutation harness (Phase 6.3, after V1
// TestParityMutationsWithStock shape): every mutation of a
// valid bundle must be caught by the canonical comparator
// (field-level diff), and wire-level corruptions must
// additionally be rejected by the independent validator.
// Accept-side mutations (consistent ID renaming) must stay
// equal. Source-level stock reject parity for the lab
// fixtures lives in session's env-gated
// TestStockRejectParity; the oracle side is pinned in
// lab/stock-oracle/expected/matrix.jsonl.

import (
	"encoding/json"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/parity"
	"craftland/compiler/internal/validate"
	"craftland/compiler/internal/wire"
)

func cloneBundle(in map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for k, v := range in {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

func TestMutationHarness(t *testing.T) {
	orig := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")

	t.Run("accept consistent ID renaming", func(t *testing.T) {
		renamed := bundleWithIDs(t, dialect.IDFloor.Uint64()*5, "")
		if rep := parity.Compare(orig, renamed, nil); !rep.Equal() {
			t.Fatalf("renamed bundle must compare equal: %s", rep.Summary())
		}
	})

	cases := []struct {
		name   string
		mutate func(files map[string][]byte)
		check  func(rep parity.Report) bool
	}{
		{
			name: "graph field flip",
			mutate: func(files map[string][]byte) {
				gid, _ := assembly.BlobID(nil, "Main.fcg")
				g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), wire.MsgGraph)
				vd := g.GetMessages(wire.Graph_Variables)[0]
				vd.Set(wire.VarDef_TypeID, wire.VarintValue((dialect.IDFloor + 999).Uint64()))
				files[gid] = wire.WrapBlob(wire.EncodeMsg(g))
			},
			check: func(rep parity.Report) bool { return len(rep.GraphDiffs()) > 0 },
		},
		{
			name: "unknown wire field",
			mutate: func(files map[string][]byte) {
				gid, _ := assembly.BlobID(nil, "Main.fcg")
				inner := wire.UnwrapBlob(files[gid])
				tampered := append(append([]byte(nil), inner...),
					wire.EncodeFields([]wire.RawField{{Num: 99, Wire: 0, Var: 1}})...)
				files[gid] = wire.WrapBlob(tampered)
			},
			check: func(rep parity.Report) bool { return len(rep.GraphDiffs()) > 0 },
		},
		{
			name: "assembly dropped",
			mutate: func(files map[string][]byte) {
				for name := range files {
					if strings.HasSuffix(name, ".fccb") {
						delete(files, name)
					}
				}
			},
			check: func(rep parity.Report) bool {
				return len(rep.MissingCandidate()) > 0 || len(rep.AssemblyDiffs()) > 0
			},
		},
		{
			name: "manifest row tamper",
			mutate: func(files map[string][]byte) {
				var doc map[string]any
				if err := json.Unmarshal(files[assembly.ScriptManifestFileName], &doc); err != nil {
					t.Fatal(err)
				}
				dep := doc["ScriptDepend"].(map[string]any)
				for _, row := range dep {
					row.(map[string]any)["EventItems"] = []any{float64(dialect.IDFloor + 424242)}
				}
				data, err := json.MarshalIndent(doc, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				files[assembly.ScriptManifestFileName] = data
			},
			check: func(rep parity.Report) bool { return len(rep.ManifestDiffs()) > 0 },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutated := cloneBundle(orig)
			tc.mutate(mutated)
			rep := parity.Compare(orig, mutated, nil)
			if rep.Equal() {
				t.Fatalf("mutation %q compared equal", tc.name)
			}
			if !tc.check(rep) {
				t.Fatalf("mutation %q diff landed in wrong category: %s", tc.name, rep.Summary())
			}
		})
	}

	// Caller-Type mutation: V1 validate rejects a FuncCaller
	// whose Type is neither a registry API ID, a caller-kind
	// tag, nor a declared type. The validator must reject
	// the same shape (comparator-only coverage above misses
	// it: a self-consistent rename stays "equal" per-side).
	t.Run("bogus caller Type rejected by validator", func(t *testing.T) {
		mutated := cloneBundle(orig)
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(mutated[gid]), wire.MsgGraph)
		fc := wire.NewMsg(wire.MsgFuncCaller)
		fc.Set(wire.FuncCaller_ID, wire.StringValue("bogus:1:1"))
		fc.Set(wire.FuncCaller_Name, wire.StringValue("Invoke Bogus"))
		fc.Set(wire.FuncCaller_Type, wire.VarintValue(dialect.IDFloor.Uint64()+424242))
		rule := wire.NewMsg(wire.MsgRule)
		rule.Set(wire.Rule_EventType, wire.VarintValue(dialect.IDFloor.Uint64()+301))
		rule.Add(wire.Rule_CallerData, wire.MessageValue{Msg: fc})
		g.Set(wire.Graph_Rules, wire.MessageValue{Msg: rule})
		mutated[gid] = wire.WrapBlob(wire.EncodeMsg(g))
		bag := validate.Validate(validate.Options{Files: mutated})
		found := false
		for _, d := range bag.Items() {
			if strings.Contains(d.Message, "unresolved caller type") {
				found = true
			}
		}
		if !found {
			t.Fatalf("validator did not reject bogus caller Type: %v", bag.Items())
		}
	})

	// Wire corruption must also be rejected by the
	// independent validator (defense in depth: comparator
	// says "different", validator says "invalid").
	t.Run("unknown wire field rejected by validator", func(t *testing.T) {
		mutated := cloneBundle(orig)
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		inner := wire.UnwrapBlob(mutated[gid])
		tampered := append(append([]byte(nil), inner...),
			wire.EncodeFields([]wire.RawField{{Num: 99, Wire: 0, Var: 1}})...)
		mutated[gid] = wire.WrapBlob(tampered)
		bag := validate.Validate(validate.Options{Files: mutated})
		found := false
		for _, d := range bag.Items() {
			if strings.Contains(d.Message, "unknown Graph field") {
				found = true
			}
		}
		if !found {
			t.Fatalf("validator did not reject unknown field: %v", bag.Items())
		}
	})
}
