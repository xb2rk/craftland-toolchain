package generation

import "craftland/compiler/internal/compwire"

// Protobuf field numbers for the message shapes the generation
// walkers, validators, and manifest indexes read. Values mirror
// internal/wrapper/message.go (the wrapper's named constants for
// the same schemas); numbers the compwire package already exports
// are referenced from there instead of duplicated.
const (
	graphFieldRules     = 2
	graphFieldVariables = 3
	graphFieldFunctions = 4

	ruleFieldEventType  = 1
	ruleFieldCallerData = 2

	varDefFieldTypeID = 3
	varDefFieldValue  = 4

	funcCallerFieldName          = 2
	funcCallerFieldType          = 3
	funcCallerFieldParams        = 4
	funcCallerFieldSubCallerData = 5
	funcCallerFieldParamTypes    = 7
	funcCallerFieldDefParamInfos = 8
	funcCallerFieldReturnType    = 9

	funcDefParamFieldType    = 2
	funcDefParamFieldOutType = 3

	varValueFieldListValue  = 2
	varValueFieldFuncValue  = 3
	varValueFieldInt64Value = 17
	varValueFieldMapValue   = 14

	mapValueFieldKeys   = 1
	mapValueFieldValues = 2

	assemblyFieldCustomTypeMap   = compwire.AssemblyFieldCustomTypeMap
	assemblyFieldCustomEventData = 3

	typeTreeFieldTypeMap    = compwire.TypeTreeFieldTypeMap
	typeTreeFieldCmpProps   = 2
	typeTreeFieldComponents = 3

	ugcTypeFieldID   = compwire.UgcTypeFieldID
	ugcTypeFieldName = compwire.UgcTypeFieldName

	typePropFieldID   = 1
	typePropFieldName = 5

	typeCompFieldID    = 1
	typeCompFieldProps = 2

	customEventFieldID   = 1
	customEventFieldName = 2
)

// msgPacked returns the packed varint list stored as field f, or nil
// (same shape as the wrapper's message.go helper).
func msgPacked(m *compwire.Msg, f int) []uint64 {
	if m == nil {
		return nil
	}
	if vs := m.V[f]; len(vs) > 0 {
		if p, ok := vs[0].([]uint64); ok {
			return p
		}
	}
	return nil
}

// Shared single-tree traversal for the observation walkers.
//
// walkFuncTree/walkVVTree implement the one recursion shape shared by
// scanGraphIDs (mergeiso_scan.go, also driving replication and event
// validation through its visit hook) and validateGraphSignatures
// (generation_validate.go): pre-order over FuncCallers — a caller is
// reported before its params and subcallers — with VarValue children
// visited list-entries first, then FuncValue entries, then map keys
// and values. The callback may stop the walk by returning an error;
// a nil callback means pure descent.
//
// The declared flag is true only for roots taken from
// graphFieldFunctions: declared functions skip the call-site Type
// check in signature validation (anonymous func-point types have no
// name to resolve). Every nested caller (params, FuncValue entries,
// subcallers) is visited with declared=false.
//
// Deliberately not driven by this visitor: canon.go (bottom-up string
// rendering with enum/replication context), graphpair_transform.go
// (rebuilds a remapped copy of the tree), graphpair.go pairWalker
// (paired iso/prev descent with canonical list matching), and
// refindex.go (schema-driven walks over arbitrary Msg trees). Their
// recursion contracts differ structurally, not only in the per-node
// action, so forcing them through this visitor would be cosmetic.
// They do share the enumeration primitives below (mapMsgEntries,
// zipMsgPairs, vvMapParts) plus the transformer's ID-remap helpers in
// graphpair_transform.go, so child iteration lives in exactly one
// place per shape.

// walkFuncTree visits f (unless fn is nil), then walks every param
// value and subcaller in order. The first callback error stops the
// walk and is returned.
func WalkFuncTree(f *compwire.Msg, declared bool, fn func(f *compwire.Msg, declared bool) error) error {
	if f == nil {
		return nil
	}
	if fn != nil {
		if err := fn(f, declared); err != nil {
			return err
		}
	}
	for _, p := range compwire.MsgList(f, funcCallerFieldParams) {
		if err := WalkVVTree(p, fn); err != nil {
			return err
		}
	}
	for _, s := range compwire.MsgList(f, funcCallerFieldSubCallerData) {
		if err := WalkFuncTree(s, false, fn); err != nil {
			return err
		}
	}
	return nil
}

// walkVVTree walks a VarValue subtree: list entries, then every
// FuncValue entry, then map keys and values.
func WalkVVTree(v *compwire.Msg, fn func(f *compwire.Msg, declared bool) error) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, varValueFieldListValue) {
		if err := WalkVVTree(x, fn); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, varValueFieldFuncValue) {
		if err := WalkFuncTree(x, false, fn); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, varValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, mapValueFieldKeys) {
			if err := WalkVVTree(x, fn); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, mapValueFieldValues) {
			if err := WalkVVTree(x, fn); err != nil {
				return err
			}
		}
	}
	return nil
}

// mapMsgEntries returns vals with each *compwire.Msg entry replaced by fn(entry);
// non-Msg entries are copied unchanged. This is the container-mapping
// shape shared by the graph transformer's list/func/map branches.
func MapMsgEntries(vals []any, fn func(*compwire.Msg) *compwire.Msg) []any {
	out := make([]any, len(vals))
	for i, x := range vals {
		if sub, ok := x.(*compwire.Msg); ok {
			out[i] = fn(sub)
		} else {
			out[i] = x
		}
	}
	return out
}

// zipMsgPairs pairs two Msg lists by index up to the shorter length:
// paired descent truncates at the shorter side.
func ZipMsgPairs(a, b []*compwire.Msg) [][2]*compwire.Msg {
	n := min(len(a), len(b))
	out := make([][2]*compwire.Msg, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, [2]*compwire.Msg{a[i], b[i]})
	}
	return out
}

// vvMapParts splits a MapValue container into its key and value
// VarValue lists. A nil container yields nil lists.
func VvMapParts(mv *compwire.Msg) (keys, values []*compwire.Msg) {
	if mv == nil {
		return nil, nil
	}
	return compwire.MsgList(mv, mapValueFieldKeys), compwire.MsgList(mv, mapValueFieldValues)
}

// ScanGraphIDs collects generation-local ID values used by a graph
// per position space, invoking visit (when non-nil) pre-order per
// caller before collecting that caller's IDs. Moved here from
// internal/wrapper/mergeiso_scan.go with the walkers it drives; the
// wrapper aliases it back as scanGraphIDs. collectGraphSpaceIDs and
// invokeIDs stay wrapper-side thin adapters over it.
func ScanGraphIDs(ctx *Context, g *compwire.Msg, sets map[string]map[uint64]bool, isoPropByID, isoEventByID map[uint64]string, visit func(*compwire.Msg)) {
	add := func(space string, id uint64) {
		if sets == nil {
			return
		}
		if sets[space] == nil {
			sets[space] = map[uint64]bool{}
		}
		sets[space][id] = true
	}
	addAll := func(space string, m *compwire.Msg, field int) {
		for _, x := range m.V[field] {
			if u, ok := x.(uint64); ok {
				add(space, u)
			}
			if lst, ok := x.([]uint64); ok {
				for _, u := range lst {
					add(space, u)
				}
			}
		}
	}
	// collect17 gathers scalar operands of one param position: it
	// recurses list/map children but deliberately not FuncValue —
	// nested callers collect their own params when the shared walker
	// reaches them.
	var collect17 func(v *compwire.Msg, space string, idx map[uint64]string)
	collect17 = func(v *compwire.Msg, space string, idx map[uint64]string) {
		if v == nil {
			return
		}
		for _, x := range v.V[varValueFieldInt64Value] {
			if u, ok := x.(uint64); ok {
				if _, known := idx[u]; known {
					add(space, u)
				}
			}
		}
		for _, x := range compwire.MsgList(v, varValueFieldListValue) {
			collect17(x, space, idx)
		}
		if mv := compwire.MsgFirst(v, varValueFieldMapValue); mv != nil {
			for _, x := range compwire.MsgList(mv, mapValueFieldKeys) {
				collect17(x, space, idx)
			}
			for _, x := range compwire.MsgList(mv, mapValueFieldValues) {
				collect17(x, space, idx)
			}
		}
	}
	// collect runs pre-order per caller (graphwalk.go): the optional
	// visit hook first, then signature-space IDs, then per-position
	// scalar operands. Descent into params/subcallers is the walker's.
	collect := func(f *compwire.Msg, _ bool) error {
		if visit != nil {
			visit(f)
		}
		addAll("sigtype", f, funcCallerFieldType)
		addAll("rtype", f, funcCallerFieldReturnType)
		for _, x := range msgPacked(f, funcCallerFieldParamTypes) {
			add("defparam", x)
		}
		for _, d := range compwire.MsgList(f, funcCallerFieldDefParamInfos) {
			addAll("defparam", d, funcDefParamFieldType)
			addAll("defparam", d, funcDefParamFieldOutType)
		}
		for i, p2 := range compwire.MsgList(f, funcCallerFieldParams) {
			switch ctx.OperandSpace(f, i) {
			case "prop":
				collect17(p2, "prop", isoPropByID)
			case "event":
				collect17(p2, "event", isoEventByID)
			}
		}
		return nil
	}
	for _, r := range compwire.MsgList(g, graphFieldRules) {
		addAll("event", r, ruleFieldEventType)
		if c := compwire.MsgFirst(r, ruleFieldCallerData); c != nil {
			_ = WalkFuncTree(c, false, collect)
		}
	}
	for _, v := range compwire.MsgList(g, graphFieldVariables) {
		addAll("vartype", v, varDefFieldTypeID)
		if fv := compwire.MsgFirst(v, varDefFieldValue); fv != nil {
			_ = WalkVVTree(fv, collect)
		}
	}
	for _, f := range compwire.MsgList(g, graphFieldFunctions) {
		_ = WalkFuncTree(f, false, collect)
	}
}
