package backend

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/syntax"
)

type typeOperandPlan struct {
	root   *wire.Msg
	schema string
	marks  map[*wire.Msg]uint64
}

// Replay the bound source through the same wire projection. Only files with
// generation-local typeof expressions need a witness. Stable builtin values
// and the unresolved sentinel compare directly as wire integers.
type witnessScan struct {
	graph     map[string]bool
	assembly  map[string]bool
	replayAll bool
}

// scanTypeOperandWitnesses finds files with generation-local typeof
// literals. It only reads index/editor/allocator views, so files scan
// in parallel into per-index slots and merge afterwards.
func scanTypeOperandWitnesses(idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, al *alloc.Allocator, workers int) witnessScan {
	nw := workers
	if nw < 1 {
		nw = 1
	}
	if nw > len(idx.Order) && len(idx.Order) > 0 {
		nw = len(idx.Order)
	}
	bidx := &bind.Index{Files: idx.Files, Order: idx.Order}
	binders := make([]bind.GraphCtx, nw)
	for i := range binders {
		binders[i] = bind.GraphCtx{Editor: editor, Idx: bidx, BS: bs, Alloc: al}
	}
	type scanResult struct{ graph, assembly, structural bool }
	scans := make([]scanResult, len(idx.Order))
	parallel.ForContext(context.Background(), nw, len(idx.Order), func(w, j int) {
		file := idx.Order[j]
		fi := idx.Files[file]
		binder := &binders[w]
		binder.File = file
		kind := localTypeLiteralKind(binder, fi.GraphTree)
		scans[j].graph = kind != noLocalTypeLiteral
		scans[j].structural = kind == structuralTypeLiteral
		for _, d := range fi.Decls {
			if d.Kind != "graph" && slices.ContainsFunc(d.Members, func(m syntax.Member) bool {
				return localTypeLiteralKind(binder, m.InitNode) != noLocalTypeLiteral
			}) {
				scans[j].assembly = true
				break
			}
		}
	})
	scan := witnessScan{graph: map[string]bool{}, assembly: map[string]bool{}}
	for j, file := range idx.Order {
		if scans[j].graph {
			scan.graph[file] = true
			scan.replayAll = scan.replayAll || scans[j].structural
		}
		if scans[j].assembly {
			scan.assembly[file] = true
		}
	}
	return scan
}

var errCapturedIncomplete = fmt.Errorf("captured type-operand plans incomplete")

// typeOperandPlansCaptured binds typeof witnesses from plans captured
// during the compile that produced src, without replaying emission.
// It returns errCapturedIncomplete when a witness file has no captured
// plan (e.g. its graph was served from the L2 cache), letting the
// caller fall back to the replay path.
func typeOperandPlansCaptured(src *ParitySourceIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, debug bool, workers int) (map[string]typeOperandPlan, bind.Bindings, error) {
	idx := src.index
	al := alloc.AllocateWithEditor(alloc.Index{Files: idx.Files, Order: idx.Order}, editor.Profile.Symbol.Seed, emit.EditorAllocInput(editor))
	al.Debug = debug
	scan := scanTypeOperandWitnesses(idx, bs, editor, al, workers)
	plans := map[string]typeOperandPlan{}
	for file := range scan.assembly {
		plan, ok := src.plans[file]
		if !ok || plan.schema != "Assembly" {
			return nil, nil, errCapturedIncomplete
		}
		plans[file] = plan
	}
	for file := range scan.graph {
		plan, ok := src.plans[file]
		if !ok || plan.schema != "Graph" {
			return nil, nil, errCapturedIncomplete
		}
		plans[file] = plan
	}
	refs, err := buildTypeOperandRefs(src.snapTypes, src.snapProps, src.snapDerived, editor, bs)
	if err != nil {
		return nil, nil, err
	}
	return plans, refs, nil
}

// buildTypeOperandRefs builds the ID-to-name tables typeof witness
// binding resolves expected IDs through: editor names, allocator
// type/prop names, derived-table names, then generic-shape naming.
func buildTypeOperandRefs(types, props map[string]uint64, derived map[string]alloc.DerivedType, editor *loader.EditorSnapshot, bs *loader.BuiltinSymbol) (bind.Bindings, error) {
	refs := bind.Bindings{bind.TypeSpace: map[uint64]string{}, bind.PropSpace: map[uint64]string{}}
	if err := bind.BindEditorIDs(refs, editor); err != nil {
		return nil, err
	}
	for name, id := range types {
		refs[bind.TypeSpace][id] = name
	}
	for name, id := range props {
		refs[bind.PropSpace][id] = name
	}
	var structuralTypes []*wire.Msg
	for _, typ := range derived {
		if family := bind.AssemblyGenericFamily[typ.Kind]; family != 0 {
			structuralTypes = append(structuralTypes, emit.AssemblyGeneric(typ.ID, family, typ.Parts))
		} else {
			refs[bind.TypeSpace][typ.ID] = bind.FuncDerivedBindingKey(typ.Key).Name
		}
	}
	// Use the assembly shape reader to name resolved child IDs.
	tree := wire.NewMsg(map[int][]any{wire.TypeTreeFieldTypeMap: wire.MsgsToAny(structuralTypes)})
	typesMsg := wire.NewMsg(map[int][]any{wire.AssemblyFieldCustomTypeMap: wire.Sub(tree)})
	if err := emit.BindAssemblyGenerics(map[string]*wire.Msg{"": typesMsg}, refs, bs); err != nil {
		return nil, err
	}
	return refs, nil
}

func typeOperandPlans(idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, debug bool, workers int) (map[string]typeOperandPlan, bind.Bindings, error) {
	alloc := alloc.AllocateWithEditor(alloc.Index{Files: idx.Files, Order: idx.Order}, editor.Profile.Symbol.Seed, emit.EditorAllocInput(editor))
	alloc.Debug = debug
	// The emit replay below stays sequential: it interns into the shared
	// allocator, which is not safe for concurrent use.
	scan := scanTypeOperandWitnesses(idx, bs, editor, alloc, workers)
	graphWitnesses := scan.graph
	assemblyWitnesses := scan.assembly
	replayAll := scan.replayAll
	if len(graphWitnesses) == 0 && len(assemblyWitnesses) == 0 {
		return nil, nil, nil
	}
	witnesses, err := bind.ResolveElementEnums(&bind.Index{Files: idx.Files, Order: idx.Order}, bs, editor, nil)
	if err != nil {
		return nil, nil, err
	}
	if err := alloc.SetElementWitnesses(witnesses); err != nil {
		return nil, nil, err
	}
	plans := map[string]typeOperandPlan{}
	ec := emit.EmitCtx{Editor: editor, Idx: &bind.Index{Files: idx.Files, Order: idx.Order}, BS: bs, Alloc: alloc}
	for _, file := range idx.Order {
		fi := idx.Files[file]
		if fi.ParseErrs == 0 {
			ec.File = file
			ec.TypeOperands = nil
			if assemblyWitnesses[file] {
				ec.TypeOperands = map[*wire.Msg]uint64{}
			}
			asm := emit.EmitAssemblyForFile(fi, &ec)
			if len(ec.TypeOperands) != 0 {
				plans[file] = typeOperandPlan{asm, "Assembly", ec.TypeOperands}
			}
		}
	}
	// Structural IDs can collide. Replay the complete allocation order
	// when a graph literal needs such an ID, even for graphs with no marks.
	var graphs []*bind.BoundGraph
	for _, file := range idx.Order {
		fi := idx.Files[file]
		if fi.GraphTree == nil || !replayAll && !graphWitnesses[file] {
			continue
		}
		bg := bind.BindGraphFile(fi, fi.GraphTree, alloc, editor, bs, &bind.Index{Files: idx.Files, Order: idx.Order})
		if bg == nil || bg.Invalid {
			return nil, nil, fmt.Errorf("%s: unable to bind graph for typeof witness", file)
		}
		if graphWitnesses[file] {
			bg.TypeOperands = map[*wire.Msg]uint64{}
		}
		graphs = append(graphs, bg)
	}
	for _, bg := range graphs {
		bind.ResolveBoundGraphTypes(bg, alloc, editor, bs, &bind.Index{Files: idx.Files, Order: idx.Order})
	}
	bind.PreInternAssemblyFieldTypes(&bind.Index{Files: idx.Files, Order: idx.Order}, alloc, editor, bs)
	alloc.FreezeTypes()
	refs, err := buildTypeOperandRefs(alloc.Types, alloc.Props, alloc.DerivedTable(), editor, bs)
	if err != nil {
		return nil, nil, err
	}
	for _, bg := range graphs {
		if bg.TypeOperands == nil {
			continue
		}
		g := bind.LowerGraphFile(bg, alloc, editor, bs, &bind.Index{Files: idx.Files, Order: idx.Order})
		if len(bg.TypeOperands) != 0 {
			plans[bg.File] = typeOperandPlan{g, "Graph", bg.TypeOperands}
		}
	}
	return plans, refs, nil
}

type typeLiteralKind uint8

const (
	noLocalTypeLiteral typeLiteralKind = iota
	namedTypeLiteral
	structuralTypeLiteral
)

func localTypeLiteralKind(c *bind.GraphCtx, n *syntax.Node) typeLiteralKind {
	if n == nil {
		return noLocalTypeLiteral
	}
	if n.Kind == syntax.KindTypeofExpr {
		x := c.ResolveTypeLiteral(syntax.TypeAt(n.FindChild(syntax.KindDomainType), c.File))
		if x.Kind != "" {
			return structuralTypeLiteral
		}
		if x.ID > c.Alloc.SeedEff && x.ID <= alloc.StableMaxID && !c.Alloc.IsReserved(x.ID) {
			return namedTypeLiteral
		}
		return noLocalTypeLiteral
	}
	var found typeLiteralKind
	for _, child := range n.Children {
		found = max(found, localTypeLiteralKind(c, child))
		if found == structuralTypeLiteral {
			break
		}
	}
	return found
}

type typeOperandStep struct {
	field, slot, arity int
	schema             string
	unordered          bool
	node               *wire.Msg
}

func walkTypeOperandPaths(plan typeOperandPlan, visit func([]typeOperandStep, uint64) error) error {
	var walk func(*wire.Msg, string, []typeOperandStep) error
	walk = func(m *wire.Msg, schema string, path []typeOperandStep) error {
		if id, found := plan.marks[m]; found {
			return visit(path, id)
		}
		for _, field := range slices.Sorted(maps.Keys(m.V)) {
			spec := wire.Schemas[schema][field]
			if spec.Kind != wire.KMsg {
				continue
			}
			values := m.V[field]
			for slot, value := range values {
				if child, ok := value.(*wire.Msg); ok {
					reorder := schema == "Graph" || schema == "TypeTree" && field == wire.TypeTreeFieldCmpProps
					step := typeOperandStep{field, slot, len(values), spec.Sub, reorder, child}
					if err := walk(child, spec.Sub, append(path, step)); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	return walk(plan.root, plan.schema, nil)
}

func sameTypeOperandAnchor(schema string, expected, actual *wire.Msg, refs, actualIDs bind.Bindings) bool {
	if expected == nil || actual == nil {
		return false
	}
	switch schema {
	case "FuncCaller":
		a, _ := wire.MsgVar(expected, wire.FuncCallerFieldType)
		b, _ := wire.MsgVar(actual, wire.FuncCallerFieldType)
		return a == b &&
			wire.MsgStr(expected, wire.FuncCallerFieldID) == wire.MsgStr(actual, wire.FuncCallerFieldID) &&
			wire.MsgStr(expected, wire.FuncCallerFieldName) == wire.MsgStr(actual, wire.FuncCallerFieldName)
	case "VarDef":
		return wire.MsgStr(expected, wire.VarDefFieldID) == wire.MsgStr(actual, wire.VarDefFieldID) &&
			wire.MsgStr(expected, wire.VarDefFieldName) == wire.MsgStr(actual, wire.VarDefFieldName)
	case "Rule":
		return sameTypeOperandAnchor("FuncCaller", wire.MsgFirst(expected, 2), wire.MsgFirst(actual, 2), refs, actualIDs)
	case "TypeProp":
		want, _ := wire.MsgVar(expected, wire.TypePropFieldID)
		got, _ := wire.MsgVar(actual, wire.TypePropFieldID)
		key := refs[bind.PropSpace][want]
		return key != "" && key == actualIDs[bind.PropSpace][got]
	default:
		return true
	}
}

func findTypeOperandAt(graph *wire.Msg, path []typeOperandStep, refs, actualIDs bind.Bindings) (*wire.Msg, error) {
	node := graph
	for depth, step := range path {
		values := node.V[step.field]
		var next *wire.Msg
		if step.unordered {
			// Stock can permute graph roots and assembly property rows.
			for _, value := range values {
				child, _ := value.(*wire.Msg)
				if !sameTypeOperandAnchor(step.schema, step.node, child, refs, actualIDs) {
					continue
				}
				if next != nil {
					return nil, fmt.Errorf("ambiguous %s anchor", step.schema)
				}
				next = child
			}
		} else if len(values) == step.arity {
			child, _ := values[step.slot].(*wire.Msg)
			if sameTypeOperandAnchor(step.schema, step.node, child, refs, actualIDs) {
				next = child
			}
		}
		if next == nil {
			return nil, fmt.Errorf("no matched %s at field %d operand %d (depth %d)", step.schema, step.field, step.slot, depth)
		}
		node = next
	}
	return node, nil
}

type typeOperandBindings struct {
	ids    bind.Bindings
	marks  map[*wire.Msg]bool
	shapes map[string]uint64
}

func newTypeOperandBindings(ids bind.Bindings) typeOperandBindings {
	shapes := map[string]uint64{}
	for id, name := range ids[bind.TypeSpace] {
		if prior := shapes[name]; prior != 0 && prior != id {
			shapes[name] = bind.RetVoid
		} else {
			shapes[name] = id
		}
	}
	return typeOperandBindings{ids: ids, marks: map[*wire.Msg]bool{}, shapes: shapes}
}

func (b typeOperandBindings) bind(root *wire.Msg, plan typeOperandPlan, refs bind.Bindings, editor *loader.EditorSnapshot, candidate bool) error {
	return walkTypeOperandPaths(plan, func(path []typeOperandStep, expected uint64) error {
		m, err := findTypeOperandAt(root, path, refs, b.ids)
		if err != nil {
			return err
		}
		tag, _ := wire.MsgVar(m, wire.VarValueFieldIsInt64)
		id, _ := wire.MsgVar(m, wire.VarValueFieldInt64Value)
		if tag != 1 || len(m.V) != 2 || len(m.U) != 0 ||
			len(m.V[wire.VarValueFieldIsInt64]) != 1 || len(m.V[wire.VarValueFieldInt64Value]) != 1 {
			return fmt.Errorf("invalid boxed typeof operand")
		}
		name := refs[bind.TypeSpace][expected]
		if name == "" || candidate && expected != id {
			return fmt.Errorf("typeof operand %d does not match bound type %q (%d)", id, name, expected)
		}
		if prior := b.shapes[name]; prior != 0 && prior != id {
			return fmt.Errorf("typeof shape %q has conflicting IDs %d and %d", name, prior, id)
		}
		if prior := b.ids[bind.TypeSpace][id]; prior != "" {
			if prior != name {
				return fmt.Errorf("typeof operand %d names %q, want %q", id, prior, name)
			}
		} else {
			if id <= max(editor.Profile.Symbol.Seed, editor.Profile.Profile.Floor) || id > alloc.StableMaxID ||
				editor.Reserved[id] || b.ids[bind.PropSpace][id] != "" || b.ids[bind.EventSpace][id] != "" || b.ids[bind.ApiSpace][id] != "" ||
				!strings.HasPrefix(name, "struct:") {
				return fmt.Errorf("typeof operand %d has no matching declaration for %q", id, name)
			}
			if err := b.ids.Bind(bind.TypeSpace, id, name); err != nil {
				return err
			}
			b.shapes[name] = id
		}
		b.marks[m] = true
		return nil
	})
}
