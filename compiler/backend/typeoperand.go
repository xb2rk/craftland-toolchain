package backend

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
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
func typeOperandPlans(idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, debug bool) (map[string]typeOperandPlan, bind.Bindings, error) {
	alloc := alloc.AllocateWithEditor(alloc.Index{Files: idx.Files, Order: idx.Order}, editor.Profile.Symbol.Seed, emit.EditorAllocInput(editor))
	alloc.Debug = debug
	graphWitnesses := map[string]bool{}
	assemblyWitnesses := map[string]bool{}
	replayAll := false
	for _, file := range idx.Order {
		fi := idx.Files[file]
		binder := bind.GraphCtx{Editor: editor, Idx: &bind.Index{Files: idx.Files, Order: idx.Order}, BS: bs, Alloc: alloc, File: file}
		if kind := localTypeLiteralKind(&binder, fi.GraphTree); kind != noLocalTypeLiteral {
			graphWitnesses[file] = true
			replayAll = replayAll || kind == structuralTypeLiteral
		}
		for _, d := range fi.Decls {
			if d.Kind != "graph" && slices.ContainsFunc(d.Members, func(m syntax.Member) bool {
				return localTypeLiteralKind(&binder, m.InitNode) != noLocalTypeLiteral
			}) {
				assemblyWitnesses[file] = true
				break
			}
		}
	}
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
	refs := bind.Bindings{bind.TypeSpace: map[uint64]string{}, bind.PropSpace: map[uint64]string{}}
	if err := bind.BindEditorIDs(refs, editor); err != nil {
		return nil, nil, err
	}
	for name, id := range alloc.Types {
		refs[bind.TypeSpace][id] = name
	}
	for name, id := range alloc.Props {
		refs[bind.PropSpace][id] = name
	}
	var structuralTypes []*wire.Msg
	for _, typ := range alloc.DerivedTable() {
		if family := bind.AssemblyGenericFamily[typ.Kind]; family != 0 {
			structuralTypes = append(structuralTypes, emit.AssemblyGeneric(typ.ID, family, typ.Parts))
		} else {
			refs[bind.TypeSpace][typ.ID] = "struct:" + typ.Key
		}
	}
	// Use the assembly shape reader to name resolved child IDs.
	tree := wire.NewMsg(map[int][]any{wire.TypeTreeFieldTypeMap: wire.MsgsToAny(structuralTypes)})
	types := wire.NewMsg(map[int][]any{wire.AssemblyFieldCustomTypeMap: wire.Sub(tree)})
	if err := emit.BindAssemblyGenerics(map[string]*wire.Msg{"": types}, refs, bs); err != nil {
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
