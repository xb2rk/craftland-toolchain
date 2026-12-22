package compiler

// Phase 3 slice 2: assembly (.fccb) emitter for .fcc files.
// Field layout mirrors internal/compwire Schemas (vendored in
// ./wire) and is verified against stock dumps (phase3dump_test.go):
//
//   - enum decl   -> UgcType{declare:1, base:[itemType], id, name}
//     + EnumType{tid, itemType, items(name, VarValue), name}
//   - component   -> UgcType{declare:2, base:[164], id, name}
//     + TypeProp{id, type, default?, attributes:4, name}
//     + TypeComp{id, props:[...]}
//   - type/alias  -> UgcType{declare:1, base:[resolvedTarget], id, name}
//   - header event-> CustomEvent{id, name} (args filled in later slice)
//
// Comparison against stock is canonical (name/owner level), never
// byte level: numeric IDs come from the deterministic allocator.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

type builtinSymbol struct {
	TypesByName      map[string]uint64
	EnumsByName      map[string]uint64
	EnumsByFile      map[string]map[string]uint64
	APIsByFile       map[string]map[string]uint64 // basename(.fcc) -> api name -> ID
	EventsByFile     map[string]map[string]uint64
	callables        map[string][]callable
	libraries        map[string]bool
	components       map[string]bool
	componentBases   map[string][]string
	listeners        map[string][]listenerSignature
	nominalBases     map[string]string
	componentMirror  map[string]map[string]builtinComponent
	properties       map[string][]builtinProperty
	propertyNames    map[uint64]string
	declarationFiles map[string]*syntax.FileIndex
}

type builtinComponent struct {
	Name  string
	ID    uint64
	Props []struct {
		Name string
		ID   int64
	}
}

type builtinFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []builtinComponent `json:"Components"`
		Enums      []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"Enums"`
		APIs []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"APIs"`
		Events []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"Events"`
	} `json:"Symbol"`
}

func loadBuiltinSymbol(path string) (*builtinSymbol, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		FileSpaces []builtinFile `json:"FileSpaces"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	bs := &builtinSymbol{
		TypesByName:     map[string]uint64{},
		EnumsByName:     map[string]uint64{},
		EnumsByFile:     map[string]map[string]uint64{},
		APIsByFile:      map[string]map[string]uint64{},
		EventsByFile:    map[string]map[string]uint64{},
		componentMirror: map[string]map[string]builtinComponent{},
	}
	for _, fs := range doc.FileSpaces {
		base := filepath.Base(fs.Path)
		components := bs.componentMirror[base]
		if components == nil {
			components = map[string]builtinComponent{}
			bs.componentMirror[base] = components
		}
		for _, c := range fs.Symbol.Components {
			if _, dup := bs.TypesByName[c.Name]; !dup {
				bs.TypesByName[c.Name] = c.ID
			}
			if _, duplicate := components[c.Name]; duplicate {
				return nil, fmt.Errorf("duplicate component %q in builtin library %s", c.Name, base)
			}
			components[c.Name] = c
		}
		for _, e := range fs.Symbol.Enums {
			if bs.EnumsByFile[base] == nil {
				bs.EnumsByFile[base] = map[string]uint64{}
			}
			if old, dup := bs.EnumsByFile[base][e.Name]; dup && old != e.ID {
				return nil, fmt.Errorf("ambiguous enum %q in builtin library %s", e.Name, base)
			}
			bs.EnumsByFile[base][e.Name] = e.ID
			if old, dup := bs.EnumsByName[e.Name]; !dup {
				bs.EnumsByName[e.Name] = e.ID
			} else if old != e.ID {
				bs.EnumsByName[e.Name] = 0
			}
		}
		if len(fs.Symbol.APIs) > 0 {
			m, exists := bs.APIsByFile[base]
			if exists {
				return nil, fmt.Errorf("duplicate builtin API library basename %q", base)
			}
			m = map[string]uint64{}
			ambiguous := map[string]bool{}
			for _, a := range fs.Symbol.APIs {
				if old, dup := m[a.Name]; dup && old != a.ID {
					ambiguous[a.Name] = true
				}
				if !ambiguous[a.Name] {
					m[a.Name] = a.ID
				} else {
					delete(m, a.Name)
				}
			}
			bs.APIsByFile[base] = m
		}
		if len(fs.Symbol.Events) > 0 {
			m := map[string]uint64{}
			for _, e := range fs.Symbol.Events {
				m[e.Name] = e.ID
			}
			bs.EventsByFile[base] = m
		}
	}
	if err := validateBuiltinScalars(bs); err != nil {
		return nil, err
	}
	if err := validateIntrinsics(bs); err != nil {
		return nil, err
	}
	return bs, nil
}

// Pinned builtin scalar IDs for OB56 1.14.0 (BuiltinSymbol Components
// in StdLibrary.fcc). These constants are the expected ABI values;
// validateBuiltinScalars derives the actual IDs from the pinned
// mirror on every load/decode and fails closed on drift instead of
// silently renumbering the wire format (audit B-01). Vector2, Color
// and Component are optional because the minimal hermetic fixture
// omits them; when present their IDs must still match.
const (
	scalarObject   = 0
	scalarBool     = 2
	scalarInt      = 3
	scalarFloat    = 4
	scalarString   = 5
	scalarVector3  = 6
	scalarVector2  = 159
	scalarColor    = 87 // StdLibrary component Color
	scalarInt64    = 108
	componentBase  = 164
	scalarTypeID   = 1027 // StdLibrary Type (identity type)
	scalarEventID  = 358  // StdLibrary EventID (identity type)
	scalarProperty = 180  // StdLibrary Property (identity type)
	enumBaseInt    = scalarInt
)

// pinnedScalars holds the mirror pins that are not carrier descriptors
// (carrier pins live on the descriptors, D-050, and are validated by
// carriers.validatePins). Component is optional for the minimal hermetic
// fixture; EventID/Property are identity types whose mirror IDs drive
// enum boxing, also optional there, pinned when present.
var pinnedScalars = []struct {
	name     string
	id       uint64
	required bool
}{
	{"Component", componentBase, false},
	{"EventID", scalarEventID, false},
	{"Property", scalarProperty, false},
}

func validateIntrinsics(bs *builtinSymbol) error {
	for family, spec := range collectionAPIs {
		lib, present := bs.APIsByFile[spec.library]
		if !present {
			continue
		}
		for _, name := range []string{spec.read, spec.write} {
			if lib[name] == 0 {
				return fmt.Errorf("builtin intrinsic %s.%s missing from pinned mirror (family %s)", spec.library, name, family)
			}
		}
		for _, cand := range bs.callables[spec.read] {
			if cand.file == spec.library && !callableMatchesSignature(cand, spec.readParams, spec.readReturn) {
				return fmt.Errorf("builtin intrinsic %s.%s signature drifted from stock native signature (family %s)", spec.library, spec.read, family)
			}
		}
		for _, cand := range bs.callables[spec.write] {
			if cand.file == spec.library && !callableMatchesSignature(cand, spec.writeParams, spec.writeReturn) {
				return fmt.Errorf("builtin intrinsic %s.%s signature drifted from stock native signature (family %s)", spec.library, spec.write, family)
			}
		}
	}
	if lib, present := bs.APIsByFile["Math.fcc"]; present {
		for typ, spec := range vectorExpressions {
			names := []string{spec.constructor}
			for _, axis := range spec.axes {
				names = append(names, axis.read, axis.write)
			}
			for _, name := range spec.binary {
				names = append(names, name)
			}
			for _, name := range names {
				if lib[name] == 0 {
					return fmt.Errorf("builtin intrinsic Math.fcc.%s missing from pinned mirror (type %s)", name, typ)
				}
			}
		}
	}
	return nil
}

func validateBuiltinScalars(bs *builtinSymbol) error {
	if bs == nil {
		return fmt.Errorf("builtin symbol is nil")
	}
	if err := carriers.validatePins(bs); err != nil {
		return err
	}
	for _, s := range pinnedScalars {
		id, ok := bs.TypesByName[s.name]
		if !ok {
			if s.required {
				return fmt.Errorf("builtin scalar %q missing from pinned mirror", s.name)
			}
			continue
		}
		if id != s.id {
			return fmt.Errorf("builtin scalar %q id=%d, want pinned OB56 id=%d", s.name, id, s.id)
		}
	}
	return nil
}

type emitCtx struct {
	alloc         *alloc.Allocator
	editor        *editorSnapshot
	idx           *ProjectIndex
	bs            *builtinSymbol
	unresolved    map[string]bool
	file          string
	assemblyTypes map[uint64]*wire.Msg
	usedDerived   map[string]alloc.DerivedType
	typeOperands  map[*wire.Msg]uint64
}

func (c *emitCtx) recordDerived(key string) {
	if c.usedDerived == nil {
		return
	}
	if t, ok := c.alloc.DerivedTable()[key]; ok {
		c.usedDerived[key] = t
	}
}

func (c *emitCtx) unres(what string) {
	if c.unresolved == nil {
		c.unresolved = map[string]bool{}
	}
	c.unresolved[c.file+":"+what] = true
}

// typeIDOf resolves a type-expression text to an ID.
// Evidence-based rules (stock dumps):
//   - plain scalar/builtin names -> BuiltinSymbol component ID
//   - entity<T>                  -> ID of T (dump: _Owner entity<Player> -> 14=Player)
//   - List<T>/Map<K,V>           -> builtin generic instantiation ID if the
//     exact spelling exists in BuiltinSymbol, else bare List(19)/Map(217)
//   - project type names         -> allocator ID
//   - anything else              -> 0 + unresolved recorded (never guessed)
func (c *emitCtx) typeIDOf(text string) uint64 {
	return c.typeIDOfSource(sourceType{text: strings.TrimSpace(text), file: c.file})
}

// typeIDOfSource resolves a carried sourceType on the assembly path:
// derived shapes key by spelling, collections and entity<...> are
// recognized from the parsed node when present, and everything else
// goes through the scoped namedTypeID lookup in baseTypeIDOf.
func (c *emitCtx) typeIDOfSource(t sourceType) uint64 {
	text := strings.TrimSpace(t.text)
	if text == "" {
		c.unres("<empty-type>")
		return 0
	}
	if id, ok := c.derivedTypeOf(text, map[string]bool{}); ok {
		return id
	}
	if t.node != nil {
		g := graphCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, file: t.file}
		if _, isFunc := g.functionSignature(t); isFunc {
			// Stock interns a derived func shape ID for every
			// func-typed position (fields, params, locals); intern
			// on demand during the symbol phase, fall back to the
			// FuncPoint carrier only after freeze on a miss.
			if class := g.functionResultClass(t); class != "" {
				if old, ok := c.alloc.DerivedTable()[class]; ok {
					return old.ID
				}
				if id := c.alloc.InternType(class, "func", nil); id != 0 {
					return id
				}
			}
			return c.bs.TypesByName["FuncPoint"]
		}
		if family, _, _, isCollection := t.collection(); isCollection {
			if id, ok := c.bs.TypesByName[text]; ok {
				return id
			}
			return c.bs.TypesByName[family]
		}
		if inner := entityInnerSource(t); inner.text != "" {
			g := graphCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, file: t.file}
			for _, instance := range []bool{true, false} {
				if fi, decl, _, ok := g.graphImport(inner.text, instance); ok && decl != nil {
					return c.alloc.InternType("runtime:entity:"+fi.Path+"#"+decl.Name, "entity", nil)
				}
			}
			return c.typeIDOfSource(inner)
		}
	}
	// Node-less structural spellings (derived parts, erased intrinsic
	// forms, EditorGen carrier names) are data-derived, not source
	// text: handle their shape here so baseTypeIDOf stays scoped-only.
	if strings.HasPrefix(text, "entity<") && strings.HasSuffix(text, ">") {
		inner := sourceType{text: strings.TrimSpace(text[len("entity<") : len(text)-1]), file: t.file}
		g := graphCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, file: t.file}
		for _, instance := range []bool{true, false} {
			if fi, decl, _, ok := g.graphImport(inner.text, instance); ok && decl != nil {
				return c.alloc.InternType("runtime:entity:"+fi.Path+"#"+decl.Name, "entity", nil)
			}
		}
		return c.typeIDOfSource(inner)
	}
	if strings.HasPrefix(text, "List<") || strings.HasPrefix(text, "Map<") {
		if id, ok := c.bs.TypesByName[text]; ok {
			return id
		}
		family, _, _, _ := collectionTypes(text)
		return c.bs.TypesByName[family]
	}
	return c.baseTypeIDOf(text)
}

func entityInnerSource(t sourceType) sourceType {
	et := unwrapTo(t.node, syntax.KindEntityT)
	if et == nil {
		return sourceType{}
	}
	if dt := findChild(et, syntax.KindDomainType); dt != nil {
		return typeAt(dt, t.file)
	}
	return sourceType{}
}

func (c *emitCtx) baseTypeIDOf(text string) uint64 {
	text = strings.TrimSpace(text)
	if text == "" {
		c.unres("<empty-type>")
		return 0
	}
	if c.idx != nil && c.file != "" {
		g := graphCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs}
		if id, ok := g.namedTypeID(c.file, text); ok {
			return id
		}
	}
	// No bare-name fallback: every emitCtx now carries a declaration
	// site (manifest/witness loops set file per iteration), so an
	// unscoped name fails closed instead of being rescued by a global
	// name index (audit A-06).
	c.unres("unresolved-type:" + text)
	return 0
}

// emitAssemblyForFile builds the Assembly Msg for one indexed file, or
// nil when the file declares nothing assembly-shaped.
func emitAssemblyForFile(fi *syntax.FileIndex, ctx *emitCtx) *wire.Msg {
	var typeMap, cmpProps, compList, enums, events []*wire.Msg
	ctx.assemblyTypes = nil
	if ctx.editor != nil && ctx.editor.contract.TupleAssembly {
		ctx.assemblyTypes = map[uint64]*wire.Msg{}
	}
	for _, d := range fi.Decls {
		switch d.Kind {
		case "enum":
			tid := ctx.alloc.Types[d.Name]
			items, itemType, valid := enumItems(d)
			if !valid || (d.ElementType != "" && ctx.bs.TypesByName[d.ElementType] != itemType) {
				ctx.unres("enum-value:" + d.Name)
			}
			enums = append(enums, &wire.Msg{V: map[int][]any{
				wire.EnumTypeFieldTypeID:   {tid},
				2:                          {itemType},
				wire.EnumTypeFieldItemData: msgsToAny(items),
				wire.EnumTypeFieldName:     {d.Name},
			}})
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{itemType}, tid, d.Name))
		case "type":
			ctx.unres("Error_IdentifierUndefined:" + d.Name)
		case "alias":
			typeMap = append(typeMap, ctx.emitAlias(d)...)
		case "funcpoint":
			// Function declaration types are bound from code sites. The stock
			// header blob carries no runtime type declaration for them.
		case "tuple":
			if ctx.assemblyTypes != nil {
				typ, props, layout := ctx.emitTupleDeclaration(d)
				typeMap = append(typeMap, typ)
				cmpProps = append(cmpProps, props...)
				compList = append(compList, layout)
			}
		case "component":
			cid := ctx.alloc.Types[d.Name]
			bases := []uint64{componentBase}
			g := graphCtx{editor: ctx.editor, idx: ctx.idx, alloc: ctx.alloc, bs: ctx.bs, file: fi.Path}
			for _, base := range d.ComponentBases {
				id := g.componentType(base)
				if id == 0 || id == cid {
					ctx.unres("unresolved component relation:" + d.Name + ":" + base)
					continue
				}
				bases = append(bases, id)
			}
			typeMap = append(typeMap, ugcTypeMsg(2, bases, cid, d.Name))
			propIDs := []uint64{}
			for _, m := range d.Members {
				if m.Kind != "field" {
					continue
				}
				pid := ctx.alloc.Props[d.Name+"."+m.Name]
				propIDs = append(propIDs, pid)
				attributes := uint64(4)
				if m.ReadOnly {
					attributes |= 32
				}
				pm := &wire.Msg{V: map[int][]any{
					wire.TypePropFieldID:   {pid},
					wire.TypePropFieldType: {ctx.assemblyPropertyTypeFor(sourceType{text: m.TypeText, file: fi.Path, node: m.TypeNode})},
					4:                      {attributes},
					wire.TypePropFieldName: {m.Name},
				}}
				if dv := defaultValueMsg(m, ctx); dv != nil {
					pm.V[3] = []any{dv}
				}
				cmpProps = append(cmpProps, pm)
			}
			compList = append(compList, &wire.Msg{V: map[int][]any{
				wire.TypeCompFieldID:    {cid},
				wire.TypeCompFieldProps: {propIDs},
			}})
		case "event":
			file := d.File
			if file == "" {
				file = fi.Path
			}
			ev := &wire.Msg{V: map[int][]any{
				wire.CustomEventFieldID:   {ctx.alloc.EventID(file, d.Name)},
				wire.CustomEventFieldName: {d.Name},
			}}
			var types []uint64
			var names []any
			for _, p := range d.Params {
				types = append(types, ctx.typeIDOfSource(sourceType{text: p.Type, file: file, node: p.TypeNode}))
				names = append(names, p.Name)
			}
			if len(types) != 0 {
				ev.V[wire.CustomEventFieldArgsType] = []any{types}
				ev.V[5] = names
			}
			events = append(events, ev)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ctx.assemblyTypes)) {
		typeMap = append(typeMap, ctx.assemblyTypes[id])
	}
	// Stock emits an (often empty) assembly for every header file,
	// including tuple-only files, but never for graph (.fcg) files.
	// Mirror that: header files always get an assembly; graph files
	// only when they declare assembly-shaped header decls (rare).
	isHeader := strings.HasSuffix(fi.Path, ".fcc") || strings.HasSuffix(fi.Path, ".fcgt")
	if len(typeMap) == 0 && len(enums) == 0 && len(events) == 0 {
		if !isHeader {
			return nil
		}
	}
	asm := &wire.Msg{V: map[int][]any{5: {displayPath(fi.Path)}}}
	tt := &wire.Msg{V: map[int][]any{}}
	if len(typeMap) > 0 {
		tt.V[wire.TypeTreeFieldTypeMap] = msgsToAny(typeMap)
	}
	if len(cmpProps) > 0 {
		tt.V[wire.TypeTreeFieldCmpProps] = msgsToAny(cmpProps)
	}
	if len(compList) > 0 {
		tt.V[wire.TypeTreeFieldComponents] = msgsToAny(compList)
	}
	if len(tt.V) > 0 {
		asm.V[wire.AssemblyFieldCustomTypeMap] = []any{tt}
	}
	if len(enums) > 0 {
		asm.V[wire.AssemblyFieldCustomEnumData] = msgsToAny(enums)
	}
	if len(events) > 0 {
		asm.V[wire.AssemblyFieldCustomEventData] = msgsToAny(events)
	}
	return asm
}

func ugcTypeMsg(declare uint64, base []uint64, id uint64, name string) *wire.Msg {
	return &wire.Msg{V: map[int][]any{
		wire.UgcTypeFieldDeclare:     {declare},
		wire.UgcTypeFieldBaseTypeIDs: {base},
		wire.UgcTypeFieldID:          {id},
		wire.UgcTypeFieldName:        {name},
	}}
}

// enumItems builds EnumItem messages and decides the item type:
// string if any explicit item value is a quoted string, else int.
// Missing values auto-increment from the previous explicit value
// (stock behaviour verified on ResultCode: UnknownError=-1 explicit,
// following items continue from it).
func enumItems(d syntax.Decl) ([]*wire.Msg, uint64, bool) {
	values, kind, valid := enumValues(d)
	var items []*wire.Msg
	for _, item := range values {
		val := enumWireValue(item, "", false)
		if val == nil {
			valid = false
			continue
		}
		items = append(items, msg(map[int][]any{wire.EnumItemFieldName: s1(item.Name), wire.EnumItemFieldValue: sub(val)}))
	}
	return items, kind, valid
}

// Assembly int64 field defaults use an unboxed integer. Graph code boxes
// explicit int64 casts.
func defaultValueMsg(m syntax.Member, ctx *emitCtx) *wire.Msg {
	t := strings.TrimSpace(m.InitText)
	if t == "" {
		return nil
	}
	tt := strings.TrimSpace(m.TypeText)
	if strings.HasPrefix(tt, "entity<") {
		return nil
	}
	if tt == "Type" {
		g := graphCtx{editor: ctx.editor, alloc: ctx.alloc, idx: ctx.idx, bs: ctx.bs, file: ctx.file,
			unresolved: ctx.unresolved, typeOperands: ctx.typeOperands}
		if value, ok := g.bindTypeValue(m.InitNode); ok {
			return g.lowerOperand(value)
		}
	}
	switch tt {
	case "bool", "float", "string":
		if value := encodeLiteralValue(t, tt); value != nil {
			return value
		}
	default:
		if n, ok := parseIntegerLiteral(t); ok {
			return intVal(n)
		}
	}
	ctx.unres(m.Name + ":default:" + tt + "=" + t)
	return nil
}

func msgsToAny(msgs []*wire.Msg) []any {
	out := make([]any, len(msgs))
	for i, m := range msgs {
		out[i] = m
	}
	return out
}

func displayPath(file string) string {
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}
