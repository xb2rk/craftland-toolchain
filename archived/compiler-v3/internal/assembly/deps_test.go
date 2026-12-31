package assembly

import (
	"testing"

	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/wire"
)

func TestCollectGraphDeps_KnownIDsOnly_NoLiteralFalsePositive(t *testing.T) {
	gen := &toolchain.Generation{Editor: &toolchain.EditorSnapshot{
		Components: map[string]uint64{"C": 100100},
		Props:      map[uint64]toolchain.EditorProperty{200100: {OwnerID: 100100, Name: "P"}},
		Events:     map[string]toolchain.EditorEvent{"E": {ID: 100012}},
	}}
	own := NewOwnership(gen)
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldRules: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{wire.RuleFieldEventType: wire.V64(100012)}),
		}),
		wire.GraphFieldVariables: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{
				wire.VarDefFieldTypeID: wire.V64(100100), // known component type (>=floor)
				wire.VarDefFieldValue:  wire.MsgsToAny([]*wire.Msg{wire.NewMsg(map[int][]any{wire.VarValueFieldInt64Value: wire.V64(42)})}), // literal, unknown
			}),
		}),
	})
	comps, enums, events, partial := CollectGraphDeps(g, own)
	if len(enums) != 0 {
		t.Fatalf("enums=%v", enums)
	}
	if len(comps) != 1 || comps[0] != 100100 {
		t.Fatalf("comps=%v", comps)
	}
	if len(events) != 1 || events[0] != 100012 {
		t.Fatalf("events=%v", events)
	}
	_ = partial
}

func TestCollectGraphDeps_KnownPropBecomesPartial(t *testing.T) {
	gen := &toolchain.Generation{Editor: &toolchain.EditorSnapshot{
		Components: map[string]uint64{"C": 100100},
		Props:      map[uint64]toolchain.EditorProperty{200100: {OwnerID: 100100, Name: "P"}},
	}}
	own := NewOwnership(gen)
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{
				wire.FuncCallerFieldParams: wire.MsgsToAny([]*wire.Msg{
					wire.NewMsg(map[int][]any{wire.VarValueFieldInt64Value: wire.V64(200100)}),
				}),
			}),
		}),
	})
	comps, _, _, partial := CollectGraphDeps(g, own)
	if len(comps) != 1 || comps[0] != 100100 {
		t.Fatalf("comps=%v", comps)
	}
	if len(partial[100100]) != 1 || partial[100100][0] != 200100 {
		t.Fatalf("partial=%v", partial)
	}
}

func TestCollectGraphDeps_BelowFloorTypeIDIgnored(t *testing.T) {
	gen := &toolchain.Generation{Editor: &toolchain.EditorSnapshot{
		Components: map[string]uint64{"Builtin": 14},
	}}
	own := NewOwnership(gen)
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldVariables: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{wire.VarDefFieldTypeID: wire.V64(14)}),
		}),
	})
	comps, _, _, _ := CollectGraphDeps(g, own)
	if len(comps) != 0 {
		t.Fatalf("below-floor component should be ignored, got %v", comps)
	}
}

func TestCollectGraphDeps_Int64LiteralMatchingEventID_IsNotEventDep(t *testing.T) {
	gen := &toolchain.Generation{Editor: &toolchain.EditorSnapshot{
		Events: map[string]toolchain.EditorEvent{"E": {ID: 100005}},
	}}
	own := NewOwnership(gen)
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{
				wire.FuncCallerFieldParams: wire.MsgsToAny([]*wire.Msg{
					wire.NewMsg(map[int][]any{wire.VarValueFieldInt64Value: wire.V64(100005)}),
				}),
			}),
		}),
	})
	comps, enums, events, partial := CollectGraphDeps(g, own)
	if len(comps) != 0 || len(enums) != 0 || len(events) != 0 || len(partial) != 0 {
		t.Fatalf("literal collision must not create deps: comps=%v enums=%v events=%v partial=%v", comps, enums, events, partial)
	}
}

func TestCollectGraphDeps_Int64LiteralMatchingComponentOrEnumID_IsNotTypeDep(t *testing.T) {
	gen := &toolchain.Generation{Editor: &toolchain.EditorSnapshot{
		Components: map[string]uint64{"C": 100100},
	}, Mirror: &toolchain.Mirror{EnumsByName: map[string]int64{"E": 100200}}}
	own := NewOwnership(gen)
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{
			wire.NewMsg(map[int][]any{
				wire.FuncCallerFieldParams: wire.MsgsToAny([]*wire.Msg{
					wire.NewMsg(map[int][]any{wire.VarValueFieldInt64Value: wire.V64(100100)}),
					wire.NewMsg(map[int][]any{wire.VarValueFieldInt64Value: wire.V64(100200)}),
				}),
			}),
		}),
	})
	comps, enums, events, partial := CollectGraphDeps(g, own)
	if len(comps) != 0 || len(enums) != 0 || len(events) != 0 || len(partial) != 0 {
		t.Fatalf("literal collision must not create deps: comps=%v enums=%v events=%v partial=%v", comps, enums, events, partial)
	}
}
