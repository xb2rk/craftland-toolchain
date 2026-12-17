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
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

type builtinSymbol struct {
	TypesByName     map[string]uint64
	EnumsByName     map[string]uint64
	APIsByFile      map[string]map[string]uint64 // basename(.fcc) -> api name -> ID
	EventsByFile    map[string]map[string]uint64
	callables       map[string][]callable
	libraries       map[string]bool
	components      map[string]bool
	componentBases  map[string][]string
	listeners       map[string][]listenerSignature
	enumDecls       map[string][]builtinEnum
	aliases         map[string][][]string
	nominalBases    map[string]string
	componentMirror map[string]map[string]builtinComponent
	properties      map[string][]builtinProperty
	propertyNames   map[uint64]string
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
			if _, dup := bs.EnumsByName[e.Name]; !dup {
				bs.EnumsByName[e.Name] = e.ID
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
	return bs, nil
}

// Stable builtin scalar IDs (BuiltinSymbol Components section):
const (
	scalarObject  = 0
	scalarBool    = 2
	scalarInt     = 3
	scalarFloat   = 4
	scalarString  = 5
	scalarInt64   = 108
	componentBase = 164
	enumBaseInt   = scalarInt
)

type emitCtx struct {
	alloc         *allocResult
	idx           *ProjectIndex
	bs            *builtinSymbol
	unresolved    map[string]bool
	file          string
	assemblyTypes map[uint64]*wire.Msg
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
	if id, ok := c.derivedTypeOf(text, map[string]bool{}); ok {
		return id
	}
	return c.baseTypeIDOf(text)
}

func (c *emitCtx) baseTypeIDOf(text string) uint64 {
	text = strings.TrimSpace(text)
	if text == "" {
		c.unres("<empty-type>")
		return 0
	}
	if id, ok := c.bs.TypesByName[text]; ok {
		return id
	}
	if id, ok := c.bs.EnumsByName[text]; ok {
		return id
	}
	if id, ok := c.alloc.Types[text]; ok {
		return id
	}
	if c.alloc.editor != nil {
		if id, ok := c.alloc.editor.types[text]; ok {
			return id
		}
	}
	if strings.HasPrefix(text, "entity<") && strings.HasSuffix(text, ">") {
		return c.typeIDOf(strings.TrimSpace(text[len("entity<") : len(text)-1]))
	}
	if strings.HasPrefix(text, "List<") {
		if id, ok := c.bs.TypesByName[text]; ok {
			return id
		}
		return c.bs.TypesByName["List"]
	}
	if strings.HasPrefix(text, "Map<") {
		if id, ok := c.bs.TypesByName[text]; ok {
			return id
		}
		return c.bs.TypesByName["Map"]
	}
	// qualified name A.B: resolve final segment if unique in alloc/builtin
	if i := strings.LastIndex(text, "."); i > 0 {
		tail := text[i+1:]
		if id, ok := c.alloc.Types[tail]; ok {
			return id
		}
		if id, ok := c.bs.TypesByName[tail]; ok {
			return id
		}
	}
	c.unres("unresolved-type:" + text)
	return 0
}

type emitResult struct {
	Files      int      `json:"files"`
	Unresolved []string `json:"unresolved,omitempty"`
}

// emitAssemblyForFile builds the Assembly Msg for one indexed file, or
// nil when the file declares nothing assembly-shaped.
func emitAssemblyForFile(fi *FileIndex, ctx *emitCtx) *wire.Msg {
	var typeMap, cmpProps, compList, enums, events []*wire.Msg
	ctx.assemblyTypes = nil
	if ctx.alloc.editor != nil && ctx.alloc.editor.contract.TupleAssembly {
		ctx.assemblyTypes = map[uint64]*wire.Msg{}
	}
	for _, d := range fi.Decls {
		switch d.Kind {
		case "enum":
			tid := ctx.alloc.Types[d.Name]
			items, itemType, valid := enumItems(d)
			if !valid {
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
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{scalarObject}, ctx.alloc.Types[d.Name], d.Name))
		case "alias":
			// Stock encodes aliases as UgcType{declare:4, accept:[target], id, name}.
			typeMap = append(typeMap, &wire.Msg{V: map[int][]any{
				wire.UgcTypeFieldDeclare:       {uint64(4)},
				wire.UgcTypeFieldAcceptTypeIDs: {[]uint64{ctx.typeIDOf(d.TargetText)}},
				wire.UgcTypeFieldID:            {ctx.alloc.Types[d.Name]},
				wire.UgcTypeFieldName:          {d.Name},
			}})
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
			typeMap = append(typeMap, ugcTypeMsg(2, []uint64{componentBase}, cid, d.Name))
			propIDs := []uint64{}
			for _, m := range d.Members {
				if m.Kind != "field" {
					continue
				}
				pid := ctx.alloc.Props[d.Name+"."+m.Name]
				propIDs = append(propIDs, pid)
				pm := &wire.Msg{V: map[int][]any{
					wire.TypePropFieldID:   {pid},
					wire.TypePropFieldType: {ctx.assemblyPropertyType(m.TypeText)},
					4:                      {uint64(4)},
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
			ev := &wire.Msg{V: map[int][]any{
				wire.CustomEventFieldID:   {ctx.alloc.Events[d.Name]},
				wire.CustomEventFieldName: {d.Name},
			}}
			var types []uint64
			var names []any
			for _, p := range d.Params {
				types = append(types, ctx.typeIDOf(p.Type))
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
func enumItems(d Decl) ([]*wire.Msg, uint64, bool) {
	values, kind, valid := enumValues(d)
	var items []*wire.Msg
	for _, item := range values {
		val := intValue(item.integer)
		if item.isString {
			val = strValue(item.str)
		}
		items = append(items, msg(map[int][]any{wire.EnumItemFieldName: s1(item.name), wire.EnumItemFieldValue: sub(val)}))
	}
	return items, kind, valid
}
func intValue(n int64) *wire.Msg {
	return &wire.Msg{V: map[int][]any{wire.VarValueFieldIntValue: {uint64(n)}}}
}
func strValue(s string) *wire.Msg {
	return &wire.Msg{V: map[int][]any{wire.VarValueFieldStringValue: {s}}}
}

// defaultValueMsg: stock emits TypeProp field 3 only when an explicit
// default exists and it is non-nil (entity nil has none). Float defaults
// use KFixed (wire5) — covered by literal parsing below.
func defaultValueMsg(m Member, ctx *emitCtx) *wire.Msg {
	t := strings.TrimSpace(m.InitText)
	if t == "" {
		return nil
	}
	tt := strings.TrimSpace(m.TypeText)
	if tt == "bool" {
		if t == "true" {
			return &wire.Msg{V: map[int][]any{4: {uint64(1)}}}
		}
		return &wire.Msg{V: map[int][]any{4: {uint64(0)}}}
	}
	if strings.HasPrefix(tt, "entity<") {
		return nil // nil default: absent in stock
	}
	switch {
	case tt == "int" || tt == "int64":
		if n, err := strconv.ParseInt(t, 0, 64); err == nil {
			return intValue(n)
		}
		ctx.unres(m.Name + ":default:" + t)
		return nil
	case tt == "float":
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			bits := math.Float32bits(float32(f))
			b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
			return &wire.Msg{V: map[int][]any{6: {b}}}
		}
		ctx.unres(m.Name + ":default:" + t)
		return nil
	case tt == "string":
		return strValue(strings.Trim(t, "\"`"))
	default:
		// enum-typed / other defaults: emit int if numeric literal
		if n, err := strconv.ParseInt(t, 0, 64); err == nil {
			return intValue(n)
		}
		ctx.unres(m.Name + ":default:" + tt + "=" + t)
		return nil
	}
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

// emitAssemblies writes .fccb files for every assembly-shaped header
// file in idx into outDir. Blob filenames use the stock convention
// (base64 of display path seed is opaque; consumers key by manifest,
// which this slice does not generate yet — canonical comparison maps
// by OriginalScriptPath instead).
func emitAssemblies(idx *ProjectIndex, alloc *allocResult, bs *builtinSymbol, outDir string) (*emitResult, error) {
	ctx := &emitCtx{alloc: alloc, bs: bs, unresolved: map[string]bool{}}
	res := &emitResult{}
	for _, file := range idx.Order {
		fi := idx.Files[file]
		ctx.file = file
		asm := emitAssemblyForFile(fi, ctx)
		if asm == nil {
			continue
		}
		blob := wire.WrapBlob(wire.EncodeMsg(asm, "Assembly"))
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return res, err
		}
		name := strings.ReplaceAll(filepath.Base(file), filepath.Ext(file), "") + ".fccb"
		if err := os.WriteFile(filepath.Join(outDir, name), blob, 0o644); err != nil {
			return res, err
		}
		res.Files++
	}
	for u := range ctx.unresolved {
		res.Unresolved = append(res.Unresolved, u)
	}
	sort.Strings(res.Unresolved)
	return res, nil
}

func runEmit(projectRoot, builtinPath, outDir string, seed uint64) {
	idx, err := indexProject(projectRoot)
	if err != nil {
		panic(err)
	}
	bs, err := loadBuiltinSymbol(builtinPath)
	if err != nil {
		panic(err)
	}
	alloc := allocate(idx, seed)
	res, err := emitAssemblies(idx, alloc, bs, outDir)
	if err != nil {
		panic(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(res)
}
