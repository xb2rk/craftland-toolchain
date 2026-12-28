package emit

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v2.5/internal/alloc"
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/ir"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/toolchain"
	"craftland/compiler-v2.5/internal/wire"
)

// Result is emit output.
type Result struct {
	Graphs      []*wire.Msg
	Diagnostics []contract.Diagnostic
}

type builder struct {
	diags []contract.Diagnostic
	gen   *toolchain.Generation
	alloc *alloc.Allocator
	// Program-wide declaration tables built once from IR for
	// funcpoint slots and other structural facts. Name resolution
	// itself lives in sema (FACTS §0); these tables never resolve calls.
	graphFields  map[string]map[string]fieldInfo     // module -> field name -> info
	graphFuncs   map[string]map[string]graphFuncInfo // module -> func name -> info
	graphModules map[string][]string                 // graph name -> modules (may collide)
	anonFuncs    []anonFuncEntry                     // collected in encounter order
}

type graphFuncInfo struct {
	module string
	pos    string
	slot   int // index among the graph's named funcs (V1 funcpoint slot)
}

// anonFuncEntry is one collected anonymous function awaiting emission
// as an extra graph FuncCaller (V1 Anonymous table): slot allocation
// starts after the graph's named funcs, body slot numbering starts at
// startSlot (outer NextSlot at the definition site).
type anonFuncEntry struct {
	module    string
	graphName string
	fields    map[string]string
	fn        ir.FuncPointValue
	slot      int
	startSlot int
}

type fieldInfo struct {
	pos string
	typ ir.TypeRef
}

const (
	// Evidence: archived/compiler-v1/internal/bind/opcodes.go
	opSetLocalVarByIndex   = uint64(94)
	opGetLocalVarByIndex   = uint64(95)
	opBitwiseCommon        = uint64(117)
	opProcessCtlIf         = uint64(1001)
	opProcessCtlForIndex   = uint64(1002)
	opProcessCtlBreak      = uint64(1004)
	opProcessCtlContinue   = uint64(1005)
	opProcessCtlReturn     = uint64(1006)
	opProcessCtlWhile      = uint64(1007)
	opFuncDefCaller        = uint64(1011) // OpCodeBlock / func-def caller type
	opInvokeGraphFunc      = uint64(1012)
	opStartGraphFunc       = uint64(1013)
	opInvokeLocalFunc      = uint64(1014)
	opInvokeLocalFuncAsync = uint64(1015)
	opInvokeFunctionValue  = uint64(55)
	opStartFunctionValue   = uint64(56)
	opSetGraphField        = uint64(2002)
	opGetGraphField        = uint64(2003)
	opProcessCtlForRange   = uint64(1020)
	opCompare              = uint64(1060)
	opArithmetic           = uint64(1061)
	opNot                  = uint64(1065)
	opDefLocalVar          = uint64(2004)
	opSetSelfGraphProperty = uint64(2013)
	opGetSelfGraphProperty = uint64(2014)
	opThisEntity           = uint64(10000)
	opGlobalEntity         = uint64(10002)

	retVoid = uint64(18446744073709551615) // -1
	retSub  = uint64(18446744073709551614) // -2
)

func displayPath(file string) string {
	file = strings.ReplaceAll(file, "\\", "/")
	file = strings.TrimPrefix(file, "./")
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}

func posString(span contract.Span) string {
	if span.Path == "" || span.StartLine == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", displayPath(span.Path), span.StartLine, span.StartCol)
}

// graphID returns the graph registration ID via the generation
// (editor BlobID when a snapshot is loaded, own:// fallback otherwise).
func (b *builder) graphID(path string) string {
	if b.gen != nil {
		return b.gen.GraphID(path)
	}
	return "own://" + displayPath(path)
}

func graphDeclareValue(static, client bool) uint64 {
	// V1 evidence (bind/graph.go graphDeclareValue): base 12, +1 static,
	// +8 when platform != client. Stock uses server flags when the
	// [platform_client] decorator is omitted, so default is non-client.
	v := uint64(12)
	if static {
		v++
	}
	if !client {
		v += 8
	}
	return v
}

// typeNameOf reduces a TypeRef to its spelling for mirror lookups:
// generic family wins (List/Map/entity), then the recorded name, then
// the builtin carrier name.
func typeNameOf(t ir.TypeRef) string {
	if t.Family != ast.FamilyNone {
		return t.Family.String()
	}
	if t.Name != "" {
		return t.Name
	}
	switch t.Builtin {
	case dialect.BuiltinBool:
		return "bool"
	case dialect.BuiltinInt:
		return "int"
	case dialect.BuiltinInt64:
		return "int64"
	case dialect.BuiltinFloat:
		return "float"
	case dialect.BuiltinString:
		return "string"
	case dialect.BuiltinObject:
		return "object"
	case dialect.BuiltinColor:
		return "Color"
	case dialect.BuiltinVector2:
		return "Vector2"
	case dialect.BuiltinVector3:
		return "Vector3"
	case dialect.BuiltinQuaternion:
		return "Quaternion"
	case dialect.BuiltinLocString:
		return "LocString"
	case dialect.BuiltinTypeType:
		return "Type"
	}
	return ""
}

func typePresent(t ir.TypeRef) bool {
	return t.Name != "" || t.Builtin != 0 || t.Family != ast.FamilyNone
}

func (b *builder) typeIDOf(t ir.TypeRef) uint64 {
	id, _ := b.typeIDOfOK(t)
	return id
}

// typeIDOfOK resolves a named type ID; a mirror hit with ID 0 (the
// `object` carrier) counts as resolved — callers must not conflate it
// with unresolved.
func (b *builder) typeIDOfOK(t ir.TypeRef) (uint64, bool) {
	name := typeNameOf(t)
	if name == "" || b.gen == nil {
		return 0, false
	}
	if b.gen.Mirror != nil {
		if id, ok := b.gen.Mirror.TypeID(name); ok {
			return uint64(id), true
		}
		if id, ok := b.gen.Mirror.EnumID(name); ok && id != 0 {
			return uint64(id), true
		}
	}
	// Editor snapshot: component/enum IDs unique by construction.
	if snap := b.gen.Editor; snap != nil {
		if id, ok := snap.ComponentID(name); ok {
			return id, true
		}
		if id, ok := snap.EnumID(name); ok {
			return id, true
		}
	}
	if b.alloc != nil {
		if id, ok := b.alloc.TypeID(name); ok {
			return id, true
		}
	}
	return 0, false
}

func (b *builder) allocPropID(comp, member string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	if id, ok := b.alloc.PropID(comp, member); ok {
		return id, true
	}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		return b.alloc.PropID(comp[i+1:], member)
	}
	return 0, false
}

func (b *builder) allocEventID(name string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	return b.alloc.EventID("", name)
}

// storageTypeID implements the V1 storageTypeIDFor decision list
// (archived/compiler-v1/internal/bind/graphfile.go:108-163), minus the
// steps that need facts IR does not carry yet (alias->object needs a
// sema alias flag on the TypeRef; element-enum witnesses need the
// allocator). Those degrade to the named-ID fallback and are diagnosed
// by callers when the result is 0.
func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	id, _ := b.storageTypeIDOK(t)
	return id
}

// storageTypeIDOK is storageTypeID with resolution status: ok=false
// means no rule produced an ID (diagnose upstream); ok=true with id=0
// is the legitimate object carrier.
func (b *builder) storageTypeIDOK(t ir.TypeRef) (uint64, bool) {
	name := typeNameOf(t)
	if name == "nil" {
		return retSub, true
	}
	if t.Origin == ir.OriginAlias {
		return 0, true // alias -> object carrier (resolved zero)
	}
	if t.Origin == ir.OriginTuple {
		return b.mirrorTypeID("List<object>")
	}
	if t.Kind == ast.TypeFunc {
		if id, ok := b.mirrorTypeID("FuncPoint"); ok {
			return id, true
		}
	}
	if name == "Property" {
		if id, ok := b.mirrorTypeID("int64"); ok {
			return id, true
		}
	}
	if t.Family == ast.FamilyList || name == "List" {
		return b.mirrorTypeID("List<object>")
	}
	if t.Family == ast.FamilyMap || name == "Map" {
		return b.mirrorTypeID("Map<object, object>")
	}
	return b.typeIDOfOK(t)
}

// apiID resolves a builtin API wire ID by (module, name) from the pinned
// mirror: exact module, then module basename, then the cross-library
// unique name. Mirrors the V1 collectionAPIID/UniqueAPI resolution.
func (b *builder) apiID(module, name string) (uint64, bool) {
	if b.gen == nil || b.gen.Mirror == nil || name == "" {
		return 0, false
	}
	m := b.gen.Mirror
	for _, mod := range []string{module, path.Base(module)} {
		if mod == "" || mod == "." {
			continue
		}
		if byFile, ok := m.APIsByFile[mod]; ok {
			if id, ok2 := byFile[name]; ok2 && id != 0 {
				return uint64(id), true
			}
		}
	}
	if id, ok := m.UniqueAPI(name); ok {
		return uint64(id), true
	}
	return 0, false
}

type localSlot struct {
	Name  string
	Pos   string
	Type  ir.TypeRef
	Index int
}

type scope struct {
	parent *scope
	slots  map[string]localSlot
}

func newScope(parent *scope) *scope { return &scope{parent: parent, slots: map[string]localSlot{}} }

func (s *scope) lookup(name string) (localSlot, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if sl, ok := cur.slots[name]; ok {
			return sl, true
		}
	}
	return localSlot{}, false
}

type fnCtx struct {
	b         *builder
	graph     *ir.Graph
	module    string // source module path of the enclosing graph
	graphName string
	params    []localSlot
	paramBy   map[string]localSlot
	scope     *scope
	nextSlot  int
	baseSlot  int               // frame base of the innermost block ($modify ids)
	fields    map[string]string // name -> pos
}

func (f *fnCtx) declare(name, pos string, t ir.TypeRef) localSlot {
	sl := localSlot{Name: name, Pos: pos, Type: t, Index: f.nextSlot}
	f.scope.slots[name] = sl
	f.nextSlot++
	return sl
}

func (f *fnCtx) lookup(name string) (localSlot, bool) {
	if sl, ok := f.scope.lookup(name); ok {
		return sl, true
	}
	if sl, ok := f.paramBy[name]; ok {
		return sl, true
	}
	return localSlot{}, false
}

// Emit emits lowered IR modules into wire graph messages (P7 in progress).
func Emit(prog ir.Program, gen *toolchain.Generation) Result {
	return EmitWithAlloc(prog, gen, nil)
}

// EmitWithAlloc is Emit with the deterministic ID allocator (TP-D).
func EmitWithAlloc(prog ir.Program, gen *toolchain.Generation, a *alloc.Allocator) Result {
	b := &builder{
		gen:          gen,
		alloc:        a,
		graphFields:  map[string]map[string]fieldInfo{},
		graphFuncs:   map[string]map[string]graphFuncInfo{},
		graphModules: map[string][]string{},
	}
	for _, m := range prog.Modules {
		if m.Kind != ir.ModuleGraph || m.Graph == nil {
			continue
		}
		g := m.Graph
		b.graphModules[g.Name] = append(b.graphModules[g.Name], m.Path)
		fm := map[string]fieldInfo{}
		for _, v := range g.Vars {
			p := posString(v.NameSpan)
			if p == "" {
				p = posString(contract.Span{Path: m.Path})
			}
			fm[v.Name] = fieldInfo{pos: p, typ: v.Type}
		}
		b.graphFields[m.Path] = fm
		gf := map[string]graphFuncInfo{}
		for i, fn := range g.Funcs {
			p := posString(fn.NameSpan)
			if p == "" {
				p = posString(fn.Span)
			}
			gf[fn.Name] = graphFuncInfo{module: m.Path, pos: p, slot: i}
		}
		b.graphFuncs[m.Path] = gf
	}
	out := Result{}
	for _, m := range prog.Modules {
		if m.Kind != ir.ModuleGraph || m.Graph == nil {
			continue
		}
		out.Graphs = append(out.Graphs, b.emitGraph(m))
	}
	out.Diagnostics = b.diags
	return out
}

func (b *builder) emitGraph(m ir.Module) *wire.Msg {
	g := m.Graph
	// Anonymous funcs register into this graph's func table (static
	// graphs only, V1 Anonymous); reset the collector per graph.
	b.anonFuncs = nil
	msg := wire.NewMsg(map[int][]any{
		wire.GraphFieldID:   wire.S1(b.graphID(m.Path)),
		wire.GraphFieldName: wire.S1(g.Name),
		6:                   wire.V64(graphDeclareValue(g.Static, g.PlatformClient)),
	})
	// Field positions for the whole graph first: initializers may
	// reference later-declared fields (forward references are legal).
	fieldPos := map[string]string{}
	for _, v := range g.Vars {
		if p := posString(v.NameSpan); p != "" {
			fieldPos[v.Name] = p
		}
	}
	if len(g.Vars) > 0 {
		vars := make([]*wire.Msg, 0, len(g.Vars))
		for _, v := range g.Vars {
			vm := b.emitVarDef(m.Path, g, v, fieldPos)
			vars = append(vars, vm)
		}
		msg.V[wire.GraphFieldVariables] = wire.MsgsToAny(vars)
	}
	var fns []*wire.Msg
	for _, fn := range g.Funcs {
		fns = append(fns, b.emitFunc(m.Path, g, fieldPos, fn))
	}
	if len(g.Events) > 0 {
		var rules []*wire.Msg
		for _, ev := range g.Events {
			if r := b.emitEventRule(m.Path, g, fieldPos, ev); r != nil {
				rules = append(rules, r)
			}
		}
		if len(rules) > 0 {
			msg.V[wire.GraphFieldRules] = wire.MsgsToAny(rules)
		}
	}
	// Emit collected anon funcs after named funcs (nested registrations
	// discovered while emitting them extend the queue).
	for i := 0; i < len(b.anonFuncs); i++ {
		fns = append(fns, b.emitAnonFunc(b.anonFuncs[i]))
	}
	if len(fns) > 0 {
		msg.V[wire.GraphFieldFunctions] = wire.MsgsToAny(fns)
	}
	return msg
}

// registerAnon assigns the next funcpoint slot for an anonymous func
// in a static graph (V1 anonymousTable: base = named func count).
func (b *builder) registerAnon(fc *fnCtx, fn ir.FuncPointValue) (int, bool) {
	if fc.graph == nil || !fc.graph.Static {
		b.diag(contract.RuleEmitUnsupported, fn.Span, "unsupported emit anon func (only static graphs register anonymous funcs)")
		return 0, false
	}
	slot := len(b.graphFuncs[fc.module]) + len(b.anonFuncs)
	b.anonFuncs = append(b.anonFuncs, anonFuncEntry{
		module: fc.module, graphName: fc.graphName, fields: fc.fields,
		fn: fn, slot: slot, startSlot: fc.nextSlot,
	})
	return slot, true
}

func (b *builder) emitAnonFunc(e anonFuncEntry) *wire.Msg {
	name := "AnonFunc"
	if e.fn.Span.StartLine != 0 {
		name = fmt.Sprintf("AnonFunc:%d:%d", e.fn.Span.StartLine, e.fn.Span.StartCol)
	}
	fn := ir.Func{
		Name: name, NameSpan: e.fn.Span, Async: e.fn.Async,
		Params: e.fn.Params, Result: e.fn.Result, Body: e.fn.Body, Span: e.fn.Span,
	}
	g := &ir.Graph{Name: e.graphName, Static: true}
	return b.emitFuncSlots(e.module, g, e.fields, fn, e.startSlot)
}

func (b *builder) emitVarDef(path string, g *ir.Graph, v ir.VarDecl, fieldPos map[string]string) *wire.Msg {
	// V1 evidence (bind/graphfile.go VarDef f1): "<displayPath>:<line>:<col>"
	// of the field-name token. No fabricated positions: missing span is a
	// diagnostic, never ":0:0".
	pos := posString(v.NameSpan)
	if pos == "" {
		b.diag(contract.RuleEmitUnsupported, v.NameSpan, "unsupported emit vardef %s (missing name span)", v.Name)
	}
	m := wire.NewMsg(map[int][]any{
		wire.VarDefFieldID:   wire.S1(pos),
		wire.VarDefFieldName: wire.S1(v.Name),
	})
	if id, ok := b.storageTypeIDOK(v.Type); ok {
		m.V[wire.VarDefFieldTypeID] = wire.V64(id)
	} else if typePresent(v.Type) {
		b.diag(contract.RuleEmitUnsupported, v.NameSpan, "unsupported emit vardef %s (unresolved storage type ID)", v.Name)
	}
	if v.Init != nil {
		m.V[wire.VarDefFieldValue] = wire.Sub(b.emitValueExpr(&fnCtx{b: b, graph: g, module: path, graphName: g.Name, scope: newScope(nil), fields: fieldPos}, *v.Init))
	}
	return m
}

func (b *builder) emitFunc(path string, g *ir.Graph, fields map[string]string, fn ir.Func) *wire.Msg {
	return b.emitFuncSlots(path, g, fields, fn, 0)
}

// emitFuncSlots emits a FuncCaller whose parameter slots start at
// paramStart (0 for named funcs; outer NextSlot at the definition
// site for anonymous funcs, V1 bindAnonymous firstSlot semantics).
func (b *builder) emitFuncSlots(path string, g *ir.Graph, fields map[string]string, fn ir.Func, paramStart int) *wire.Msg {
	fc := &fnCtx{b: b, graph: g, module: path, graphName: g.Name, params: nil, paramBy: map[string]localSlot{}, scope: newScope(nil), fields: fields, nextSlot: paramStart}
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1(fn.Name),
		wire.FuncCallerFieldType: wire.V64(opFuncDefCaller),
	})
	if p := posString(fn.NameSpan); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	} else if p := posString(fn.Span); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	keys := make([]*wire.Msg, 0, len(fn.Params))
	defs := make([]*wire.Msg, 0, len(fn.Params))
	anyOut := false
	for i, p := range fn.Params {
		// Param positions are name-token positions (V1 FuncCaller f4).
		// Fall back to the func span only for hand-built IR; never
		// fabricate a column from the parameter index.
		pPos := posString(p.NameSpan)
		if pPos == "" {
			pPos = posString(fn.Span)
		}
		if pPos == "" {
			b.diag(contract.RuleEmitUnsupported, p.NameSpan, "unsupported emit param %s of %s (missing name span)", p.Name, fn.Name)
		}
		keys = append(keys, wire.VarValueString(pPos))
		sl := localSlot{Name: p.Name, Pos: pPos, Type: p.Type, Index: paramStart + i}
		fc.params = append(fc.params, sl)
		fc.paramBy[p.Name] = sl
		fc.nextSlot = paramStart + i + 1
		def := wire.NewMsg(map[int][]any{})
		tid, tidOK := b.storageTypeIDOK(p.Type)
		if tidOK && tid != 0 {
			def.V[wire.FuncDefParamFieldType] = wire.V64(tid)
			def.V[wire.FuncDefParamFieldOutType] = wire.V64(tid)
		} else if !tidOK && typePresent(p.Type) {
			b.diag(contract.RuleEmitUnsupported, p.NameSpan, "unsupported emit param %s of %s (unresolved storage type ID)", p.Name, fn.Name)
		}
		if p.Out {
			anyOut = true
			def.V[wire.FuncDefParamFieldIsUpvalue] = wire.V64(1)
			if strID, ok := b.mirrorTypeID("string"); ok {
				def.V[wire.FuncDefParamFieldType] = wire.V64(strID)
			}
		}
		defs = append(defs, def)
	}
	m.V[wire.FuncCallerFieldParams] = wire.Sub(wire.ListVal(keys))
	if len(defs) > 0 {
		m.V[wire.FuncCallerFieldDefParamInfos] = wire.MsgsToAny(defs)
	}
	if anyOut {
		m.V[wire.FuncCallerFieldUseUpvalue] = wire.V64(1)
	}
	fc.baseSlot = fc.nextSlot
	body := b.emitStmts(fc, fn.Body)
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	retID := retVoid
	setRet := true
	if fn.Result != nil {
		if id, ok := b.storageTypeIDOK(*fn.Result); ok {
			retID = id
			if id == 0 {
				// Object result: V1 omits f9 entirely (lowerFunction
				// sets f9 only when ResultID != 0).
				setRet = false
			}
		} else {
			// Unresolved is a diagnostic, not a silent 0: f9=0 is not a
			// stock value (void is RetVoid). Keep 0 so field-diff sees it.
			b.diag(contract.RuleEmitUnsupported, fn.NameSpan, "unsupported emit result type of %s (unresolved storage type ID)", fn.Name)
			retID = 0
		}
	}
	if setRet {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(retID)
	}
	return m
}

func (b *builder) mirrorTypeID(name string) (uint64, bool) {
	if b.gen == nil || b.gen.Mirror == nil {
		return 0, false
	}
	id, ok := b.gen.Mirror.TypeID(name)
	if !ok || id == 0 {
		return 0, false
	}
	return uint64(id), true
}

func (b *builder) emitEventRule(path string, g *ir.Graph, fields map[string]string, ev ir.EventListener) *wire.Msg {
	id, ok := ev.EventID, ev.HasEventID
	if !ok {
		// Project-declared events are owned by the allocator.
		id, ok = b.allocEventID(strings.Join(ev.Segments, "."))
	}
	if !ok && len(ev.Segments) > 1 {
		id, ok = b.allocEventID(eventName(ev.Segments))
	}
	if !ok {
		// Without a resolved event ID, emit no fake rule.
		b.diag(contract.RuleEmitUnsupported, ev.NameSpan, "unsupported emit event rule %s (missing event ID mapping)", eventName(ev.Segments))
		return nil
	}
	fn := b.emitFunc(path, g, fields, ir.Func{
		Name:     eventName(ev.Segments),
		NameSpan: ev.NameSpan,
		Params:   ev.Params,
		Body:     ev.Body,
	})
	// V1 lowerFunction returns the Rule wrapper before setting f9:
	// event rule callers carry no return-type field.
	delete(fn.V, wire.FuncCallerFieldReturnType)
	return wire.NewMsg(map[int][]any{
		wire.RuleFieldEventType:  wire.V64(id),
		wire.RuleFieldCallerData: wire.Sub(fn),
	})
}

func eventName(segs []string) string {
	if len(segs) == 0 {
		return "event"
	}
	return segs[len(segs)-1]
}

func (b *builder) emitStmts(fc *fnCtx, stmts []ir.Stmt) []*wire.Msg {
	out := make([]*wire.Msg, 0, len(stmts))
	for _, s := range stmts {
		out = append(out, b.emitStmtList(fc, s)...)
	}
	return out
}

// emitScoped emits block statements in a child scope with slot
// restore (V1 bindBlockFrom: locals do not leak and slot indices are
// recycled for sibling blocks; baseSlot tracks the frame base).
func (b *builder) emitScoped(fc *fnCtx, stmts []ir.Stmt) []*wire.Msg {
	parent := fc.scope
	savedSlot, savedBase := fc.nextSlot, fc.baseSlot
	fc.scope = newScope(parent)
	fc.baseSlot = savedSlot
	out := b.emitStmts(fc, stmts)
	fc.scope = parent
	fc.nextSlot = savedSlot
	fc.baseSlot = savedBase
	return out
}

func one(m *wire.Msg) []*wire.Msg {
	if m == nil {
		return nil
	}
	return []*wire.Msg{m}
}

func stmtCaller(pos contract.Span, name string, op uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1(name),
		wire.FuncCallerFieldType: wire.V64(op),
	})
	if p := posString(pos); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	if len(params) > 0 {
		m.V[wire.FuncCallerFieldParams] = wire.MsgsToAny(params)
	}
	if len(subs) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(subs)
	}
	return m
}

func statementCaller(pos contract.Span, name string, op uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := stmtCaller(pos, name, op, params, subs)
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(retSub)
	return m
}

func (b *builder) emitStmtList(fc *fnCtx, s ir.Stmt) []*wire.Msg {
	switch s.Kind {
	case ir.StmtReturn:
		// V1 (body_ir.go:141, graphfile.go:661): Return always carries
		// exactly one param — the value, or an empty VarValue for void —
		// via a plain Caller (no RetSub f9).
		v := wire.NewMsg(map[int][]any{})
		if s.Return != nil && s.Return.Value != nil {
			v = b.emitValueExpr(fc, *s.Return.Value)
		}
		return one(stmtCaller(s.Span, "Invoke ProcessCtlReturn", opProcessCtlReturn, []*wire.Msg{v}, nil))

	case ir.StmtVar:
		if s.Var == nil {
			b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit var decl (missing IR VarDecl)")
			return nil
		}
		// Decl pos keys on the name token (same convention as params).
		pos := posString(s.Var.NameSpan)
		if pos == "" {
			pos = posString(s.Span)
		}
		slot := fc.declare(s.Var.Name, pos, s.Var.Type)
		init := b.zeroValue(slot.Type)
		if s.Var.Init != nil {
			init = b.emitValueExpr(fc, *s.Var.Init)
		}
		typeInfo := wire.NewMsg(map[int][]any{wire.VarValueFieldIsInt64: wire.V64(1)})
		if tid, ok := b.storageTypeIDOK(slot.Type); ok && tid != 0 {
			typeInfo.V[wire.VarValueFieldInt64Value] = wire.V64(tid)
		} else if !ok && typePresent(slot.Type) {
			b.diag(contract.RuleEmitUnsupported, s.Var.NameSpan, "unsupported emit local decl %s (unresolved storage type ID)", s.Var.Name)
		}
		params := []*wire.Msg{wire.VarValueString(pos), init, typeInfo}
		return one(statementCaller(s.Span, "Invoke DefLocalVar", opDefLocalVar, params, nil))

	case ir.StmtAssign:
		if s.Assign == nil {
			return nil
		}
		return b.emitAssignOp(fc, s.Span, s.Assign.Target, ast.AssignOpEq, s.Assign.Value)

	case ir.StmtCompoundAssign:
		if s.Compound == nil {
			b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt compound_assign (missing IR CompoundAssign)")
			return nil
		}
		return b.emitAssignOp(fc, s.Span, s.Compound.Target, s.Compound.Op, s.Compound.Value)

	case ir.StmtIncDec:
		if s.IncDec == nil {
			b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt incdec (missing IR IncDec)")
			return nil
		}
		// V1 (graphfile.go:639-641): ++/-- are compound +=1 / -=1.
		op := ast.AssignOpAdd
		if !s.IncDec.Inc {
			op = ast.AssignOpSub
		}
		oneLit := ir.Expr{Kind: ir.ExprLiteral, Span: s.Span, Literal: &ir.LiteralExpr{Kind: ir.LitInt, Text: "1"}}
		return b.emitAssignOp(fc, s.Span, s.IncDec.Target, op, oneLit)

	case ir.StmtIf:
		if s.If == nil {
			return nil
		}
		// V1 (control.go:163-184): one ProcessCtlIf with a condition param
		// per arm (else arm = literal true) and one CodeBlock subcaller
		// per arm. Else-if chains flatten into arms of the same If.
		type arm struct {
			cond *ir.Expr // nil = else arm
			body []ir.Stmt
		}
		var arms []arm
		cond0 := s.If.Cond
		arms = append(arms, arm{cond: &cond0, body: s.If.Then})
		els := s.If.Else
		for len(els) == 1 && els[0].Kind == ir.StmtIf && els[0].If != nil {
			nc := els[0].If.Cond
			arms = append(arms, arm{cond: &nc, body: els[0].If.Then})
			els = els[0].If.Else
		}
		if len(els) > 0 {
			arms = append(arms, arm{cond: nil, body: els})
		}
		var params, subs []*wire.Msg
		for _, a := range arms {
			if a.cond != nil {
				params = append(params, b.emitValueExpr(fc, *a.cond))
			} else {
				params = append(params, wire.VarValueBool(true))
			}
			subs = append(subs, b.emitCodeBlock(fc, a.body))
		}
		return one(statementCaller(s.Span, "Invoke ProcessCtlIf", opProcessCtlIf, params, subs))

	case ir.StmtWhile:
		if s.While == nil {
			return nil
		}
		params := []*wire.Msg{b.emitValueExpr(fc, s.While.Cond)}
		subs := b.emitScoped(fc, s.While.Body)
		return one(statementCaller(s.Span, "Invoke ProcessCtlWhile", opProcessCtlWhile, params, subs))

	case ir.StmtFor:
		if s.For == nil {
			return nil
		}
		return one(b.emitFor(fc, s))

	case ir.StmtBreak:
		return one(stmtCaller(s.Span, "Invoke ProcessCtlBreak", opProcessCtlBreak, nil, nil))

	case ir.StmtContinue:
		return one(stmtCaller(s.Span, "Invoke ProcessCtlContinue", opProcessCtlContinue, nil, nil))

	case ir.StmtBlock:
		// V1 bindBlockFrom flattens bare blocks into the parent block
		// (new scope, no CodeBlock caller).
		return b.emitScoped(fc, s.Block)

	case ir.StmtExpr:
		if s.Expr == nil {
			return nil
		}
		if s.Expr.Kind == ir.ExprCall && s.Expr.Call != nil {
			return one(b.emitCall(fc, s.Span, s.Expr.Call))
		}
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit expr-stmt %s", exprKindName(s.Expr.Kind))
		return nil

	case ir.StmtCall:
		if s.Call == nil {
			return nil
		}
		return one(b.emitCall(fc, s.Span, s.Call))

	case ir.StmtFuncPointAssign:
		// V1 (body_ir.go:111-123): the literal body registers at this
		// site with no assignment caller emitted.
		if s.FuncAssign != nil {
			b.registerAnon(fc, s.FuncAssign.Value)
		}
		return nil

	case ir.StmtSwitch:
		// V1 has no switch lowering either (unsupported-statement);
		// GRAMMAR §7.10 semantics still need a stock probe.
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt %s", stmtKindName(s.Kind))
		return nil
	default:
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt %s", stmtKindName(s.Kind))
		return nil
	}
}

// assignmentMode maps a compound-assign token to the stock setter mode
// (V1 propertyAssignmentMode, project_calls.go:203-210): "=" is 0; a
// compound is allowed only for arithmetic on numeric types or bitwise
// on int, and the mode is the operator selector.
func assignmentMode(typ, tok string) (int64, bool) {
	if tok == "=" {
		return 0, true
	}
	base := strings.TrimSuffix(tok, "=")
	arith := map[string]int64{"+": 1, "-": 2, "*": 3, "/": 4, "%": 5}
	bit := map[string]int64{"&": 6, "|": 7, "^": 8, "<<": 9, ">>": 10}
	if sel, ok := arith[base]; ok {
		switch typ {
		case "int", "int64", "float", "Number", "BigFloat":
			return sel, true
		}
		return 0, false
	}
	if sel, ok := bit[base]; ok && typ == "int" {
		return sel, true
	}
	return 0, false
}

func assignOpToken(op ast.AssignOp) string {
	switch op {
	case ast.AssignOpEq:
		return "="
	case ast.AssignOpAdd:
		return "+="
	case ast.AssignOpSub:
		return "-="
	case ast.AssignOpMul:
		return "*="
	case ast.AssignOpDiv:
		return "/="
	case ast.AssignOpMod:
		return "%="
	case ast.AssignOpBitAnd:
		return "&="
	case ast.AssignOpBitOr:
		return "|="
	case ast.AssignOpBitXor:
		return "^="
	case ast.AssignOpShl:
		return "<<="
	case ast.AssignOpShr:
		return ">>="
	}
	return "="
}

// stringConcatValue lowers `current + rhs` as the Connect intrinsic
// (V1 operators.go:165-173). Returns nil (and diagnoses) when the
// intrinsic ID is unavailable.
func (b *builder) stringConcatValue(span contract.Span, current, rhs *wire.Msg) *wire.Msg {
	id, ok := b.apiID("", "Connect")
	if !ok {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported emit string concat (Connect API unresolved)")
		return nil
	}
	m := stmtCaller(span, "Invoke Connect", id, []*wire.Msg{current, rhs}, nil)
	if sid, ok2 := b.mirrorTypeID("string"); ok2 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(sid)
	}
	return wire.FuncVal(m)
}

// emitAssignOp lowers plain, compound and ++/-- assignment for every
// target category the audit resolved (P7-AUDIT §2). `value` is the
// right-hand IR expression (synthetic literal 1 for ++/--).
func (b *builder) emitAssignOp(fc *fnCtx, span contract.Span, target ir.Expr, op ast.AssignOp, value ir.Expr) []*wire.Msg {
	tok := assignOpToken(op)
	compound := op != ast.AssignOpEq
	switch target.Kind {
	case ir.ExprIdent:
		if target.Ident == nil {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target ident (missing IR Ident)")
			return nil
		}
		name := target.Ident.Name
		if sl, ok := fc.lookup(name); ok {
			typName := typeNameOf(sl.Type)
			mode, allowed := assignmentMode(typName, tok)
			if !allowed {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on %s %s (setter mode not allowed)", tok, typName, name)
				return nil
			}
			rhs := b.emitValueExpr(fc, value)
			if compound && tok == "+=" && typName == "string" {
				concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
				if concat == nil {
					return nil
				}
				rhs, mode = concat, 0
			}
			return one(statementCaller(span, "Invoke SetLocalVarByIndex", opSetLocalVarByIndex, []*wire.Msg{wire.VarValueInt(int64(sl.Index)), rhs, wire.VarValueInt(mode), wire.VarValueString(sl.Pos)}, nil))
		}
		if fpos, ok := fc.fields[name]; ok {
			ftyp := ir.TypeRef{}
			if fi, ok2 := b.graphFields[fc.module][name]; ok2 {
				ftyp = fi.typ
			}
			typName := typeNameOf(ftyp)
			mode, allowed := assignmentMode(typName, tok)
			if !allowed {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on field %s %s (setter mode not allowed)", tok, typName, name)
				return nil
			}
			rhs := b.emitValueExpr(fc, value)
			if compound && tok == "+=" && typName == "string" {
				concat := b.stringConcatValue(span, b.emitValueExpr(fc, target), rhs)
				if concat == nil {
					return nil
				}
				rhs, mode = concat, 0
			}
			return one(statementCaller(span, "Invoke SetSelfGraphProperty", opSetSelfGraphProperty, []*wire.Msg{wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
		}
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target ident %s (unresolved slot/field)", name)
		return nil

	case ir.ExprMember:
		return b.emitMemberAssign(fc, span, target, op, tok, compound, value)

	case ir.ExprIndex:
		if target.Index == nil {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target index (missing IR Index)")
			return nil
		}
		if compound {
			return b.emitIndexCompound(fc, span, target, op, value)
		}
		lib, writeName := collectionABI(target.Index.Object.Type, true)
		id, ok := b.apiID(lib, writeName)
		if !ok {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target index (collection API %s unresolved)", writeName)
			return nil
		}
		base := b.emitValueExpr(fc, target.Index.Object)
		key := b.emitValueExpr(fc, target.Index.Index)
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(span, "Invoke "+writeName, id, []*wire.Msg{base, key, rhs}, nil))

	default:
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target %s", exprKindName(target.Kind))
		return nil
	}
}

func localSlotIndex(_ *fnCtx, sl localSlot) int64 {
	return int64(sl.Index)
}

// emitIndexCompound lowers `coll[key] op= rhs` via V1 $modify capture
// (collection_ir.go:125-159): non-literal base/key are captured into
// temp slots once (DefLocalVar stmts first), the current element is
// read, combined with the compound operator, and written back plain.
func (b *builder) emitIndexCompound(fc *fnCtx, span contract.Span, target ir.Expr, op ast.AssignOp, value ir.Expr) []*wire.Msg {
	if b.gen == nil || !b.gen.Features().IndexedUpdate {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target index compound (IndexedUpdate contract off)")
		return nil
	}
	idx := target.Index
	objType := idx.Object.Type
	lib, readName := collectionABI(objType, false)
	_, writeName := collectionABI(objType, true)
	readID, ok1 := b.apiID(lib, readName)
	writeID, ok2 := b.apiID(lib, writeName)
	if !ok1 || !ok2 {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target index compound (collection API unresolved)")
		return nil
	}
	elemType := ir.TypeRef{Builtin: dialect.BuiltinObject}
	keyType := ir.TypeRef{Builtin: dialect.BuiltinInt}
	if objType.Family == ast.FamilyMap || typeNameOf(objType) == "Map" {
		if len(objType.Args) > 0 {
			keyType = objType.Args[0]
		}
		if len(objType.Args) > 1 {
			elemType = objType.Args[1]
		}
	} else if len(objType.Args) > 0 {
		elemType = objType.Args[0]
	}
	var temps []*wire.Msg
	capture := func(e ir.Expr, typ ir.TypeRef) *wire.Msg {
		if isCaptureFree(e) {
			return b.emitValueExpr(fc, e)
		}
		init := b.emitValueExpr(fc, e)
		slot := fc.nextSlot
		pos := posString(span) + ":$modify:" + strconv.Itoa(slot-fc.baseSlot)
		sl := fc.declare("$modify", pos, typ)
		_ = sl
		typeInfo := wire.NewMsg(map[int][]any{wire.VarValueFieldIsInt64: wire.V64(1)})
		if tid, ok := b.storageTypeIDOK(typ); ok && tid != 0 {
			typeInfo.V[wire.VarValueFieldInt64Value] = wire.V64(tid)
		}
		temps = append(temps, statementCaller(span, "Invoke DefLocalVar", opDefLocalVar, []*wire.Msg{wire.VarValueString(pos), init, typeInfo}, nil))
		return wire.FuncVal(stmtCaller(span, "Invoke GetLocalVarByIndex", opGetLocalVarByIndex, []*wire.Msg{wire.VarValueInt(int64(slot)), wire.VarValueString(pos)}, nil))
	}
	base := capture(idx.Object, objType)
	key := capture(idx.Index, keyType)
	current := wire.FuncVal(stmtCaller(target.Span, "Invoke "+readName, readID, []*wire.Msg{base, key}, nil))
	rhs := b.emitValueExpr(fc, value)
	newVal := b.emitBinaryValues(fc, span, target.Span, assignBaseOp(op), current, rhs, elemType, value.Type, elemType)
	write := statementCaller(span, "Invoke "+writeName, writeID, []*wire.Msg{base, key, newVal}, nil)
	return append(temps, write)
}

func isCaptureFree(e ir.Expr) bool {
	switch e.Kind {
	case ir.ExprLiteral, ir.ExprIdentLiteral:
		if e.Kind == ir.ExprLiteral && e.Literal != nil && e.Literal.Kind == ir.LitNil {
			return true
		}
		return true
	}
	return false
}

// collectionABI maps a collection-typed object to its stock intrinsic
// names (V1 CollectionAPIs, collection_ir.go:25-32): List read/write
// ListGetElement/ListSetElement, Map read/write MapGetValue/SetElement.
func collectionABI(objType ir.TypeRef, write bool) (lib string, name string) {
	if objType.Family == ast.FamilyMap || typeNameOf(objType) == "Map" {
		if write {
			return "Map.fcc", "SetElement"
		}
		return "Map.fcc", "MapGetValue"
	}
	if write {
		return "List.fcc", "ListSetElement"
	}
	return "List.fcc", "ListGetElement"
}

type vectorSpec struct {
	ctor   string
	read   map[string]string
	write  map[string]string
	binary map[string]string
}

// Vector intrinsic ABI table (V1 vector_expr.go:11-16): constructor,
// axis getter/setter and binary op names in Math.fcc. Selection is by
// type identity name; IDs come from the mirror at emit time.
var vectorSpecs = map[string]vectorSpec{
	"Vector2": {ctor: "NewVector2",
		read:   map[string]string{"X": "Vector2GetX", "Y": "Vector2GetY"},
		write:  map[string]string{"X": "Vector2SetX", "Y": "Vector2SetY"},
		binary: map[string]string{"+": "Vector2Add", "-": "Vector2Sub", "*": "Vector2Scale"}},
	"Vector3": {ctor: "NewVector3",
		read:   map[string]string{"X": "GetX", "Y": "GetY", "Z": "GetZ"},
		write:  map[string]string{"X": "SetX", "Y": "SetY", "Z": "SetZ"},
		binary: map[string]string{"+": "Add", "-": "Sub", "*": "Mul"}},
}

func vectorSpecFor(t ir.TypeRef) (vectorSpec, bool) {
	s, ok := vectorSpecs[typeNameOf(t)]
	return s, ok
}

func isVectorAxis(name string) bool {
	return name == "X" || name == "Y" || name == "Z"
}

func isNumericTypeName(n string) bool {
	switch n {
	case "int", "int64", "float", "Number", "BigFloat":
		return true
	}
	return false
}

// graphFieldTarget resolves `recv<Type>.Field` targets: returns the
// receiver expression, the declaring module, and field info. The
// graph name may be declared by several modules; resolution succeeds
// only when exactly one candidate module declares the field.
func (b *builder) graphFieldTarget(target ir.Expr) (recv ir.Expr, module string, fi fieldInfo, ok bool) {
	if target.Kind != ir.ExprMember || target.Member == nil {
		return ir.Expr{}, "", fieldInfo{}, false
	}
	obj := target.Member.Object
	if obj.Kind != ir.ExprGenericPostfix || obj.Generic == nil || len(obj.Generic.Args) == 0 {
		return ir.Expr{}, "", fieldInfo{}, false
	}
	graphName := typeNameOf(obj.Generic.Args[0])
	if target.Member.Fact != nil && target.Member.Fact.Kind == ir.MemberFactGraphField {
		mod := target.Member.Fact.GraphModule
		if f, has := b.graphFields[mod][target.Member.Name]; has {
			return obj.Generic.Object, mod, f, true
		}
	}
	var found *fieldInfo
	foundMod := ""
	for _, mod := range b.graphModules[graphName] {
		if f, has := b.graphFields[mod][target.Member.Name]; has {
			if found != nil {
				return ir.Expr{}, "", fieldInfo{}, false // ambiguous
			}
			ff := f
			found, foundMod = &ff, mod
		}
	}
	if found == nil {
		return ir.Expr{}, "", fieldInfo{}, false
	}
	return obj.Generic.Object, foundMod, *found, true
}

func (b *builder) emitMemberAssign(fc *fnCtx, span contract.Span, target ir.Expr, op ast.AssignOp, tok string, compound bool, value ir.Expr) []*wire.Msg {
	m := target.Member
	if m == nil {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member (missing IR Member)")
		return nil
	}
	// Vector axis write: obj.X = v / obj.X += v via Math intrinsics.
	if spec, isVec := vectorSpecFor(m.Object.Type); isVec && isVectorAxis(m.Name) {
		setter, has := spec.write[m.Name]
		if !has {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s (no vector axis setter)", m.Name)
			return nil
		}
		id, ok := b.apiID("Math.fcc", setter)
		if !ok {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s (setter %s unresolved)", m.Name, setter)
			return nil
		}
		base := b.emitValueExpr(fc, m.Object)
		rhs := b.emitValueExpr(fc, value)
		if compound {
			if _, allowed := assignmentMode("float", tok); !allowed {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on vector axis %s", tok, m.Name)
				return nil
			}
			getter := spec.read[m.Name]
			gid, gok := b.apiID("Math.fcc", getter)
			if !gok {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on vector axis %s (getter %s unresolved)", tok, m.Name, getter)
				return nil
			}
			current := wire.FuncVal(stmtCaller(m.NameSpan, "Invoke "+getter, gid, []*wire.Msg{base}, nil))
			rhs = b.emitBinaryValues(fc, span, m.NameSpan, assignBaseOp(op), current, rhs, ir.TypeRef{Name: "float"}, value.Type, ir.TypeRef{Name: "float"})
		}
		return one(stmtCaller(span, "Invoke "+setter, id, []*wire.Msg{base, rhs}, nil))
	}
	// Tuple field write: List ABI by declaration slot (V1
	// bindCollectionRead tuple path + lowerCollectionWrite).
	if m.Fact != nil && m.Fact.Kind == ir.MemberFactTuple {
		lib, writeName := collectionABI(ir.TypeRef{Family: ast.FamilyList}, true)
		id, ok := b.apiID(lib, writeName)
		if !ok {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s (tuple write API unresolved)", m.Name)
			return nil
		}
		if compound {
			slotLit := ir.Expr{Kind: ir.ExprLiteral, Span: m.NameSpan, Literal: &ir.LiteralExpr{Kind: ir.LitInt, Text: strconv.Itoa(m.Fact.Slot)}}
			idxTarget := ir.Expr{
				Kind: ir.ExprIndex, Span: target.Span, Type: target.Type,
				Index: &ir.IndexExpr{Object: m.Object, Index: slotLit},
			}
			return b.emitIndexCompound(fc, span, idxTarget, op, value)
		}
		base := b.emitValueExpr(fc, m.Object)
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(span, "Invoke "+writeName, id, []*wire.Msg{base, wire.VarValueInt(int64(m.Fact.Slot)), rhs}, nil))
	}
	// Other-graph field write through an entity-generic receiver.
	if recvExpr, graphModule, fi, ok := b.graphFieldTarget(target); ok {
		typName := typeNameOf(fi.typ)
		mode, allowed := assignmentMode(typName, tok)
		if !allowed {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on graph field %s.%s (setter mode not allowed)", tok, graphModule, m.Name)
			return nil
		}
		rhs := b.emitValueExpr(fc, value)
		receiver := b.emitValueExpr(fc, recvExpr)
		if compound && tok == "+=" && typName == "string" {
			current := wire.FuncVal(stmtCaller(m.NameSpan, "Invoke GetGraphProperty", opGetGraphField, []*wire.Msg{receiver, wire.VarValueString(b.graphID(graphModule)), wire.VarValueString(fi.pos)}, nil))
			concat := b.stringConcatValue(span, current, rhs)
			if concat == nil {
				return nil
			}
			rhs, mode = concat, 0
		}
		return one(statementCaller(span, "Invoke SetGraphProperty", opSetGraphField, []*wire.Msg{receiver, wire.VarValueString(b.graphID(graphModule)), wire.VarValueString(fi.pos), rhs, wire.VarValueInt(mode)}, nil))
	}
	// Sema-resolved static graph field write: Graph.Field = v with the
	// GlobalEntity receiver (V1 graphReceiver nil path).
	if m.Fact != nil && m.Fact.Kind == ir.MemberFactGraphField {
		fpos := posString(m.Fact.FieldSpan)
		if fpos == "" {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s (graph field pos unresolved)", m.Name)
			return nil
		}
		typName := typeNameOf(target.Type)
		mode, allowed := assignmentMode(typName, tok)
		if !allowed {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on graph field %s.%s (setter mode not allowed)", tok, m.Fact.Graph, m.Name)
			return nil
		}
		recv := wire.FuncVal(stmtCaller(span, "Invoke GlobalEntity", opGlobalEntity, nil, nil))
		rhs := b.emitValueExpr(fc, value)
		return one(statementCaller(span, "Invoke SetGraphProperty", opSetGraphField, []*wire.Msg{recv, wire.VarValueString(b.graphID(m.Fact.GraphModule)), wire.VarValueString(fpos), rhs, wire.VarValueInt(mode)}, nil))
	}
	// Component property write: recv<Comp>.Prop = v, or a typed
	// entity variable's property (V1 write order tries graph field
	// before property, graphfile.go:516-537). Sema-baked facts take
	// precedence; the postfix selector form resolves the same way.
	var propRecv ir.Expr
	var comp string
	var pid uint64
	var pidOK, haveProp bool
	if m.Fact != nil && m.Fact.Kind == ir.MemberFactProperty {
		comp = m.Fact.Component
		pid, pidOK = m.Fact.ID, m.Fact.HasID
		if !pidOK {
			pid, pidOK = b.allocPropID(comp, m.Name)
		}
		if m.Object.Kind == ir.ExprGenericPostfix && m.Object.Generic != nil {
			propRecv = m.Object.Generic.Object
		} else {
			propRecv = m.Object
		}
		haveProp = true
	} else if recvExpr, c2, ok := b.propertyTarget(target); ok {
		propRecv, comp, haveProp = recvExpr, c2, true
		pid, pidOK = b.propertyID(comp, m.Name)
		if !pidOK {
			pid, pidOK = b.allocPropID(comp, m.Name)
		}
	}
	if haveProp {
		setID, ok3 := b.apiID("", "SetReplicationData")
		if !pidOK || !ok3 {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s.%s (property unresolved)", comp, m.Name)
			return nil
		}
		typName := typeNameOf(target.Type)
		mode, allowed := assignmentMode(typName, tok)
		if !allowed {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on property %s.%s (setter mode not allowed)", tok, comp, m.Name)
			return nil
		}
		host := b.emitValueExpr(fc, propRecv)
		rhs := b.emitValueExpr(fc, value)
		if compound && tok == "+=" && typName == "string" {
			getID, gok := b.apiID("", "GetReplicationData")
			if !gok {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported assign compound %s on property %s.%s (getter unresolved)", tok, comp, m.Name)
				return nil
			}
			pos := m.DotSpan
			if posString(pos) == "" {
				pos = m.NameSpan
			}
			current := wire.FuncVal(stmtCaller(pos, "Invoke GetReplicationData", getID, []*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
			concat := b.stringConcatValue(span, current, rhs)
			if concat == nil {
				return nil
			}
			rhs, mode = concat, 0
		}
		return one(statementCaller(span, "Invoke SetReplicationData", setID, []*wire.Msg{host, wire.VarValueInt64(pid), rhs, wire.VarValueInt(mode)}, nil))
	}
	b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target member %s", m.Name)
	return nil
}

// propertyTarget recognizes the `host<Comp>.Prop` selector form: it
// returns the host expression and the component name (V1 bindProperty
// gate, replication.go:62-71 — the selector is mandatory).
func (b *builder) propertyTarget(e ir.Expr) (recv ir.Expr, comp string, ok bool) {
	if e.Kind != ir.ExprMember || e.Member == nil {
		return ir.Expr{}, "", false
	}
	obj := e.Member.Object
	if obj.Kind != ir.ExprGenericPostfix || obj.Generic == nil || len(obj.Generic.Args) == 0 {
		return ir.Expr{}, "", false
	}
	return obj.Generic.Object, typeNameOf(obj.Generic.Args[0]), true
}

// propertyID resolves a component property wire ID from the editor and
// builtin mirror component tables. The ID must be unique across all
// declaring files; ambiguity fails closed.
func (b *builder) propertyID(comp, member string) (uint64, bool) {
	if b.gen == nil || comp == "" {
		return 0, false
	}
	names := []string{comp}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		names = append(names, comp[i+1:])
	}
	found := map[uint64]bool{}
	scan := func(byFile map[string]map[string]toolchain.MirrorComponent) {
		for _, file := range sortedKeysOf(byFile) {
			c, ok := byFile[file][names[0]]
			if !ok && len(names) > 1 {
				c, ok = byFile[file][names[1]]
			}
			if !ok {
				continue
			}
			for _, p := range c.Props {
				if p.Name == member && p.ID != 0 {
					found[uint64(p.ID)] = true
				}
			}
		}
	}
	if snap := b.gen.Editor; snap != nil {
		if id, ok := snap.PropID(names[0], member); ok {
			found[id] = true
		} else if len(names) > 1 {
			if id, ok := snap.PropID(names[1], member); ok {
				found[id] = true
			}
		}
	}
	if m := b.gen.Mirror; m != nil {
		scan(m.ComponentsByFile)
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

func sortedKeysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// assignBaseOp maps a compound assign op back to its binary operator.
func assignBaseOp(op ast.AssignOp) ast.BinaryOp {
	switch op {
	case ast.AssignOpAdd:
		return ast.OpAdd
	case ast.AssignOpSub:
		return ast.OpSub
	case ast.AssignOpMul:
		return ast.OpMul
	case ast.AssignOpDiv:
		return ast.OpDiv
	case ast.AssignOpMod:
		return ast.OpMod
	case ast.AssignOpBitAnd:
		return ast.OpBitAnd
	case ast.AssignOpBitOr:
		return ast.OpBitOr
	case ast.AssignOpBitXor:
		return ast.OpBitXor
	case ast.AssignOpShl:
		return ast.OpShl
	case ast.AssignOpShr:
		return ast.OpShr
	}
	return ast.OpAdd
}

func (b *builder) emitFor(fc *fnCtx, s ir.Stmt) *wire.Msg {
	fr := s.For
	if fr.Range != nil {
		// V1 (control.go:118-133, 213-214): iterable is bound first (its
		// out-vars take slots before the iterators), then key/value
		// iterator slots are declared; params are
		// [keyPos, valPos, iterable], body subs are flat.
		iter := b.emitValueExpr(fc, fr.Range.Expr)
		parent := fc.scope
		savedSlot, savedBase := fc.nextSlot, fc.baseSlot
		fc.scope = newScope(parent)
		fc.baseSlot = savedSlot
		defer func() { fc.scope = parent; fc.nextSlot = savedSlot; fc.baseSlot = savedBase }()
		keyTyp, valTyp := rangeVarTypes(fr.Range.Expr.Type)
		kPos := posString(fr.Range.KeySpan)
		if kPos == "" {
			kPos = posString(s.Span)
		}
		vPos := posString(fr.Range.ValSpan)
		if vPos == "" {
			vPos = posString(s.Span)
		}
		fc.declare(fr.Range.Key, kPos, keyTyp)
		fc.declare(fr.Range.Value, vPos, valTyp)
		body := b.emitStmts(fc, fr.Body)
		return statementCaller(s.Span, "Invoke ProcessCtlForLoopRange", opProcessCtlForRange, []*wire.Msg{wire.VarValueString(kPos), wire.VarValueString(vPos), iter}, body)
	}
	if fr.Clause == nil {
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit for (missing clause)")
		return nil
	}
	cl := fr.Clause
	// V1 IndexControl (control.go:96-117): iterator slot is declared
	// first; a missing step is inferred as ±1 from literal bounds.
	parent := fc.scope
	savedSlot, savedBase := fc.nextSlot, fc.baseSlot
	fc.scope = newScope(parent)
	fc.baseSlot = savedSlot
	defer func() { fc.scope = parent; fc.nextSlot = savedSlot; fc.baseSlot = savedBase }()
	iPos := posString(cl.VarSpan)
	if iPos == "" {
		iPos = posString(s.Span)
	}
	fc.declare(cl.Var, iPos, ir.TypeRef{Builtin: dialect.BuiltinInt})
	start := b.emitValueExpr(fc, cl.Start)
	end := b.emitValueExpr(fc, cl.End)
	var step *wire.Msg
	if cl.Step != nil {
		step = b.emitValueExpr(fc, *cl.Step)
	} else {
		sv, ok1 := literalIntValue(cl.Start)
		ev, ok2 := literalIntValue(cl.End)
		if !ok1 || !ok2 {
			b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit numeric-for (implicit step needs literal bounds)")
			return nil
		}
		st := int64(1)
		if sv > ev {
			st = -1
		}
		step = wire.VarValueInt(st)
	}
	body := b.emitStmts(fc, fr.Body)
	return statementCaller(s.Span, "Invoke ProcessCtlForIndex", opProcessCtlForIndex, []*wire.Msg{wire.VarValueString(iPos), start, end, step}, body)
}

// rangeVarTypes derives iterator types from the iterable's collection
// type: Map<K,V> -> (K,V); List<T> -> (int,T).
func rangeVarTypes(coll ir.TypeRef) (key, val ir.TypeRef) {
	key = ir.TypeRef{Builtin: dialect.BuiltinInt}
	if coll.Family == ast.FamilyMap || typeNameOf(coll) == "Map" {
		if len(coll.Args) > 0 {
			key = coll.Args[0]
		}
		if len(coll.Args) > 1 {
			val = coll.Args[1]
		}
		return key, val
	}
	if len(coll.Args) > 0 {
		val = coll.Args[0]
	}
	return key, val
}

func literalIntValue(e ir.Expr) (int64, bool) {
	if e.Kind == ir.ExprParen && e.Inner != nil {
		return literalIntValue(*e.Inner)
	}
	if e.Kind != ir.ExprLiteral || e.Literal == nil || e.Literal.Kind != ir.LitInt {
		return 0, false
	}
	return parseInt64(e.Literal.Text, e.Literal.Neg), true
}

func (b *builder) emitCodeBlock(fc *fnCtx, stmts []ir.Stmt) *wire.Msg {
	body := b.emitScoped(fc, stmts)
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName:   wire.S1("CodeBlock"),
		wire.FuncCallerFieldType:   wire.V64(opFuncDefCaller),
		wire.FuncCallerFieldParams: wire.Sub(wire.ListVal(nil)),
	})
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	return m
}

func (b *builder) codeBlockFromMsgs(span contract.Span, msgs []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName:   wire.S1("CodeBlock"),
		wire.FuncCallerFieldType:   wire.V64(opFuncDefCaller),
		wire.FuncCallerFieldParams: wire.Sub(wire.ListVal(nil)),
	})
	if p := posString(span); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	if len(msgs) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(msgs)
	}
	return m
}

// emitCall lowers one call to its raw FuncCaller (unwrapped; value
// contexts wrap with FuncVal). Classification follows V1 lowerCall
// (emit_lower.go:193-243): builtin -> indirect -> graph -> local.
// `span` is the statement span (start/wait prefix overrides f1 for
// builtin/indirect statement calls) or the call expression span.
func (b *builder) emitCall(fc *fnCtx, span contract.Span, c *ir.CallExpr) *wire.Msg {
	if c == nil {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call (missing IR CallExpr)")
		return nil
	}
	// Lower args; out-var args become VarValueString(pos) and declare
	// their slot after all args (V1 commitOutputs timing).
	args := make([]*wire.Msg, len(c.Args))
	for i := range c.Args {
		a := c.Args[i]
		if a.Kind == ir.ExprOutVar && a.OutVar != nil {
			continue
		}
		args[i] = b.emitValueExpr(fc, a)
	}
	for i := range c.Args {
		a := c.Args[i]
		if a.Kind == ir.ExprOutVar && a.OutVar != nil {
			args[i] = b.declareOutVar(fc, a)
		}
	}

	callee := c.Callee
	name := calleeDisplayName(callee)
	callPos := callee.Span
	isMember := callee.Kind == ir.ExprMember && callee.Member != nil
	if isMember {
		callPos = callee.Member.Object.Span // qualifier pos (builtinPosition)
	}

	var op uint64
	var params []*wire.Msg
	isBuiltinOrIndirect := false

	switch {
	case c.HasTarget && c.Target.Kind == uint8(sema.KindFunc) && c.Target.Tier != uint8(sema.TierProject):
		id, ok := b.apiID(c.Target.Module, c.Target.Name)
		if !ok {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call %s (unresolved API ID)", name)
			return nil
		}
		op, params = id, args
		isBuiltinOrIndirect = true
		if !isMember {
			callPos = callee.Span
		}

	case c.HasTarget && c.Target.Kind == uint8(sema.KindFunc) && c.Target.Tier == uint8(sema.TierProject):
		declPos := posString(c.TargetSpan)
		if declPos == "" {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call %s (unresolved func decl pos)", name)
			return nil
		}
		if c.Target.Module == fc.module {
			op = opInvokeLocalFunc
			if c.Mode == ir.CallStart {
				op = opInvokeLocalFuncAsync
			}
			params = []*wire.Msg{wire.VarValueString(declPos), wire.ListVal(args)}
			callPos = callee.Span
		} else {
			op = opInvokeGraphFunc
			if c.Mode == ir.CallStart {
				op = opStartGraphFunc
			}
			recv := b.graphCallReceiver(fc, callee)
			params = []*wire.Msg{recv, wire.VarValueString(b.graphID(c.Target.Module)), wire.VarValueString(declPos), wire.ListVal(args)}
			callPos = calleeSpan(callee)
		}

	default:
		// Indirect func-value call: callee is a local slot or a
		// funcpoint-typed graph field (any such identifier call in
		// valid FC is a func-value invocation).
		if callee.Kind == ir.ExprIdent && callee.Ident != nil {
			_, isLocal := fc.lookup(callee.Ident.Name)
			_, isField := fc.fields[callee.Ident.Name]
			if isLocal || isField {
				op = opInvokeFunctionValue
				if c.Mode == ir.CallStart {
					op = opStartFunctionValue
				}
				recv := b.emitValueExpr(fc, callee)
				params = []*wire.Msg{recv, wire.ListVal(args)}
				isBuiltinOrIndirect = true
				callPos = callee.Span
			}
		}
		if op == 0 {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call %s (needs target/ID/role resolution)", name)
			return nil
		}
	}

	if isBuiltinOrIndirect && c.Mode != ir.CallPlain && span.StartLine != 0 {
		// start/wait statement prefix owns f1 (emit_lower.go:266-268).
		callPos = span
	}
	m := stmtCaller(callPos, "Invoke "+name, op, params, nil)
	if c.Result != nil {
		if id, ok := b.storageTypeIDOK(*c.Result); ok {
			if id != 0 {
				m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
			}
		} else {
			b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call %s result type (unresolved storage type ID)", name)
		}
	}
	return m
}

func calleeDisplayName(callee ir.Expr) string {
	if callee.Kind == ir.ExprIdent && callee.Ident != nil {
		return callee.Ident.Name
	}
	if callee.Kind == ir.ExprMember && callee.Member != nil {
		return callee.Member.Name
	}
	return "call"
}

func calleeSpan(callee ir.Expr) contract.Span {
	if callee.Kind == ir.ExprMember && callee.Member != nil {
		return callee.Member.NameSpan
	}
	return callee.Span
}

// declareOutVar declares an out-var slot and returns its operand
// (VarValueString of the name-token position).
func (b *builder) declareOutVar(fc *fnCtx, a ir.Expr) *wire.Msg {
	if a.Kind != ir.ExprOutVar || a.OutVar == nil {
		return b.emitValueExpr(fc, a)
	}
	pos := posString(a.OutVar.NameSpan)
	if pos == "" {
		pos = posString(a.Span)
	}
	fc.declare(a.OutVar.Name, pos, a.Type)
	return wire.VarValueString(pos)
}

// graphCallReceiver evaluates the receiver for a cross-graph call:
// entity-generic receivers evaluate their object; module-qualified
// and bare forms default to the GlobalEntity runtime caller
// (V1 graphReceiver, project_calls.go:196-201).
func (b *builder) graphCallReceiver(fc *fnCtx, callee ir.Expr) *wire.Msg {
	if callee.Kind == ir.ExprMember && callee.Member != nil {
		obj := callee.Member.Object
		if obj.Kind == ir.ExprGenericPostfix && obj.Generic != nil {
			return b.emitValueExpr(fc, obj.Generic.Object)
		}
		if obj.Kind != ir.ExprIdent {
			return b.emitValueExpr(fc, obj)
		}
	}
	return wire.FuncVal(stmtCaller(callee.Span, "Invoke GlobalEntity", opGlobalEntity, nil, nil))
}

// typeLiteralID resolves a typeof type to its wire ID following V1
// ResolveTypeLiteral (resource.go:171-201): named types via
// mirror/editor/allocator tables, collections interned structurally
// (all-object args use the erased family IDs 1/216), entity types
// interned by owner, unresolved names yield the RetVoid sentinel.
func (b *builder) typeLiteralID(t ir.TypeRef) uint64 {
	fam := t.Family
	if fam == ast.FamilyList || fam == ast.FamilyMap {
		family := fam.String()
		var argTypes []ir.TypeRef
		if fam == ast.FamilyMap {
			argTypes = t.Args
		} else if len(t.Args) > 0 {
			argTypes = t.Args[:1]
		}
		var parts []uint64
		var names []string
		allObjects := true
		for _, at := range argTypes {
			pid, pname := b.boundTypeArgument(at)
			parts = append(parts, pid)
			names = append(names, pname)
			if pid != 0 {
				allObjects = false
			}
		}
		if fam == ast.FamilyMap && len(argTypes) == 0 {
			allObjects = true
		}
		if allObjects {
			if fam == ast.FamilyList {
				return 1
			}
			return 216
		}
		key := family + jsonStringList(names)
		if b.alloc != nil {
			return b.alloc.InternType(key, family, parts)
		}
		return 0
	}
	if fam == ast.FamilyEntity {
		owner := ""
		if len(t.Args) > 0 {
			owner = typeNameOf(t.Args[0])
		}
		key := "runtime:entity:Unresolved:" + owner
		if b.alloc != nil {
			return b.alloc.InternType(key, "entity", nil)
		}
		return 0
	}
	if id, ok := b.typeIDOfOK(t); ok {
		return id
	}
	return retVoid
}

// boundTypeArgument resolves one collection type argument: resolved
// IDs pass through; unresolved names intern as "Unresolved:<spelling>".
func (b *builder) boundTypeArgument(t ir.TypeRef) (uint64, string) {
	name := typeNameOf(t)
	if id, ok := b.typeIDOfOK(t); ok {
		return id, name
	}
	id := b.typeLiteralID(t)
	if id == retVoid && b.alloc != nil {
		id = b.alloc.InternType("Unresolved:"+name, "unresolved", nil)
	}
	return id, name
}

func jsonStringList(names []string) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i, n := range names {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.Quote(n))
	}
	sb.WriteByte(']')
	return sb.String()
}

func (b *builder) emitValueExpr(fc *fnCtx, e ir.Expr) *wire.Msg {
	switch e.Kind {
	case ir.ExprLiteral:
		return b.emitLiteral(e)
	case ir.ExprIdent:
		if e.Ident == nil {
			return wire.VarValueString("")
		}
		name := e.Ident.Name
		if sl, ok := fc.lookup(name); ok {
			params := []*wire.Msg{wire.VarValueInt(localSlotIndex(fc, sl)), wire.VarValueString(sl.Pos)}
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GetLocalVarByIndex", opGetLocalVarByIndex, params, nil))
		}
		if fpos, ok := fc.fields[name]; ok {
			params := []*wire.Msg{wire.VarValueString(fpos)}
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GetSelfGraphProperty", opGetSelfGraphProperty, params, nil))
		}
		// Sema-baked static ident facts (event / graph-ref values).
		if e.Ident.Fact != nil {
			switch e.Ident.Fact.Kind {
			case ir.MemberFactEvent:
				if e.Ident.Fact.HasID {
					return wire.VarValueInt64(e.Ident.Fact.ID)
				}
				if id, ok := b.allocEventID(name); ok {
					return wire.VarValueInt64(id)
				}
				b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported ident value %s (event ID unresolved)", name)
				return wire.VarValueInt64(0)
			case ir.MemberFactGraphRef:
				return wire.VarValueString(b.graphID(e.Ident.Fact.GraphModule))
			}
		}
		// Allocator-owned event IDs (project events) when sema could
		// not bake one.
		if id, ok := b.allocEventID(name); ok {
			return wire.VarValueInt64(id)
		}
		// Own-graph named func as a funcpoint value (V1
		// bindFunctionValue: only static graphs expose bare names).
		if fc.graph != nil && fc.graph.Static {
			if fi, ok := b.graphFuncs[fc.module][name]; ok {
				return b.funcPointValueMsg(nil, fi.module, fi.slot)
			}
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported ident value %s (unresolved)", name)
		return wire.VarValueString(name)
	case ir.ExprParen:
		if e.Inner != nil {
			return b.emitValueExpr(fc, *e.Inner)
		}
		return wire.VarValueInt(0)
	case ir.ExprEntityRef:
		if e.Entity != nil && e.Entity.Global {
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GlobalEntity", opGlobalEntity, nil, nil))
		}
		return wire.FuncVal(stmtCaller(e.Span, "Invoke ThisEntity", opThisEntity, nil, nil))
	case ir.ExprCall:
		if e.Call == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr call (missing IR CallExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		m := b.emitCall(fc, e.Span, e.Call)
		if m == nil {
			return wire.NewMsg(map[int][]any{})
		}
		return wire.FuncVal(m)
	case ir.ExprMember:
		return b.emitMemberValue(fc, e)
	case ir.ExprIndex:
		return b.emitIndexValue(fc, e)
	case ir.ExprList:
		if e.List == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr list (missing IR ListExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		items := make([]*wire.Msg, 0, len(e.List.Elems))
		for _, el := range e.List.Elems {
			items = append(items, b.emitValueExpr(fc, el))
		}
		return wire.ListVal(items)
	case ir.ExprMap:
		if e.Map == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr map (missing IR MapExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		var keys, vals []*wire.Msg
		for _, it := range e.Map.Items {
			keys = append(keys, b.emitValueExpr(fc, it.Key))
			vals = append(vals, b.emitValueExpr(fc, it.Value))
		}
		// V1 lowerMap (collection_ir.go:231-247): IsMap + MapValue{Keys,Values}.
		return wire.NewMsg(map[int][]any{
			wire.VarValueFieldIsMap: wire.V64(1),
			wire.VarValueFieldMapValue: wire.Sub(wire.NewMsg(map[int][]any{
				wire.MapValueFieldKeys:   wire.MsgsToAny(keys),
				wire.MapValueFieldValues: wire.MsgsToAny(vals),
			})),
		})
	case ir.ExprTuple:
		if e.Tuple == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr tuple (missing IR TupleExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		// Tuple values use the List ABI in declaration order (fields
		// already ordered/defaulted by lower); omitted fields take
		// their declared type's zero.
		items := make([]*wire.Msg, 0, len(e.Tuple.Fields))
		for _, f := range e.Tuple.Fields {
			if f.HasValue {
				items = append(items, b.emitValueExpr(fc, f.Value))
			} else {
				items = append(items, b.zeroValue(f.Type))
			}
		}
		return wire.ListVal(items)
	case ir.ExprVector:
		return b.emitVectorValue(fc, e)
	case ir.ExprLocString:
		if e.LocString == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr locstring (missing IR LocStringExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		text := b.emitValueExpr(fc, e.LocString.Text)
		argVals := make([]*wire.Msg, 0, len(e.LocString.Args))
		for _, a := range e.LocString.Args {
			argVals = append(argVals, b.emitValueExpr(fc, a))
		}
		// V1 (emit_lower.go:111-114): ListValue [text, args] + marker.
		return wire.NewMsg(map[int][]any{
			wire.VarValueFieldListValue:      wire.MsgsToAny([]*wire.Msg{text, wire.ListVal(argVals)}),
			wire.VarValueFieldLocStringValue: wire.S1("@LOC_STRING_V2"),
		})
	case ir.ExprCast:
		return b.emitCastValue(fc, e)
	case ir.ExprTypeof:
		if e.Typeof == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr typeof (missing IR TypeofExpr)")
			return wire.NewMsg(map[int][]any{})
		}
		return wire.BoxedInt64Value(b.typeLiteralID(e.Typeof.Type))
	case ir.ExprGenericPostfix:
		// `host<Comp>` as a value is a component view that retags the
		// host type (V1 bindComponentView, resource.go:110-133); the
		// wire value is the host operand itself.
		if e.Generic != nil {
			return b.emitValueExpr(fc, e.Generic.Object)
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr generic_postfix (missing IR GenericPostfixExpr)")
		return wire.NewMsg(map[int][]any{})
	case ir.ExprAnonFunc:
		if e.AnonFunc == nil {
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr anon_func (missing IR FuncPointValue)")
			return wire.NewMsg(map[int][]any{})
		}
		if slot, ok := b.registerAnon(fc, *e.AnonFunc); ok {
			return b.funcPointValueMsg(nil, fc.module, slot)
		}
		return wire.NewMsg(map[int][]any{})
	case ir.ExprOutVar:
		return b.declareOutVar(fc, e)
	case ir.ExprIdentLiteral:
		return b.emitIdentLiteralValue(fc, e)
	case ir.ExprUnary:
		if e.Unary == nil {
			return wire.NewMsg(map[int][]any{})
		}
		return b.emitUnary(fc, e.Span, e.Unary.Op, e.Unary.Expr)
	case ir.ExprBinary:
		if e.Binary == nil {
			return wire.NewMsg(map[int][]any{})
		}
		return b.emitBinary(fc, e.Span, e.Binary.Op, e.Binary.Left, e.Binary.Right, e.Type)
	default:
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr %s", exprKindName(e.Kind))
		return wire.NewMsg(map[int][]any{})
	}
}

// emitMemberValue lowers member reads: entity-generic graph fields and
// vector axes are resolved; everything else (component properties,
// tuple fields, module-qualified values) needs facts IR does not carry
// yet and stays an honest unsupported diagnostic.
func (b *builder) emitMemberValue(fc *fnCtx, e ir.Expr) *wire.Msg {
	if e.Member == nil {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member (missing IR MemberExpr)")
		return wire.NewMsg(map[int][]any{})
	}
	m := e.Member
	// Sema-resolved static member facts (Type.Member forms).
	if m.Fact != nil {
		switch m.Fact.Kind {
		case ir.MemberFactEnum:
			if m.Fact.EnumString {
				return wire.VarValueString(unquote(m.Fact.EnumText))
			}
			if n, ok := parseEnumInt(m.Fact.EnumText); ok {
				if m.Fact.EnumBoxed {
					return wire.VarValueInt64(uint64(n))
				}
				return wire.VarValueInt(n)
			}
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s.%s (undecodable enum value)", m.Fact.EnumType, m.Name)
			return wire.NewMsg(map[int][]any{})
		case ir.MemberFactPropertyValue:
			if m.Fact.HasID {
				return wire.VarValueInt64(m.Fact.ID)
			}
			if pid, ok := b.allocPropID(m.Fact.Component, m.Name); ok {
				return wire.VarValueInt64(pid)
			}
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s.%s (property value ID unresolved)", m.Fact.Component, m.Name)
			return wire.NewMsg(map[int][]any{})
		case ir.MemberFactProperty:
			// Receiver property read with baked ID: host<Comp>.Prop
			// or a typed entity variable's property.
			{
				if !m.Fact.HasID {
					if pid, ok := b.allocPropID(m.Fact.Component, m.Name); ok {
						m.Fact.ID, m.Fact.HasID = pid, true
					}
				}
				if !m.Fact.HasID {
					b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s.%s (property ID unresolved)", m.Fact.Component, m.Name)
					return wire.NewMsg(map[int][]any{})
				}
				if id, ok := b.apiID("", "GetReplicationData"); ok {
					hostExpr := m.Object
					if m.Object.Kind == ir.ExprGenericPostfix && m.Object.Generic != nil {
						hostExpr = m.Object.Generic.Object
					}
					host := b.emitValueExpr(fc, hostExpr)
					pos := m.DotSpan
					if posString(pos) == "" {
						pos = m.NameSpan
					}
					return wire.FuncVal(stmtCaller(pos, "Invoke GetReplicationData", id, []*wire.Msg{host, wire.VarValueInt64(m.Fact.ID)}, nil))
				}
				b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s.%s (property getter unresolved)", m.Fact.Component, m.Name)
				return wire.NewMsg(map[int][]any{})
			}
		case ir.MemberFactEvent:
			if m.Fact.HasID {
				return wire.VarValueInt64(m.Fact.ID)
			}
			if id, ok := b.allocEventID(m.Name); ok {
				return wire.VarValueInt64(id)
			}
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s (event ID unresolved)", m.Name)
			return wire.NewMsg(map[int][]any{})
		case ir.MemberFactTuple:
			lib, readName := collectionABI(ir.TypeRef{Name: "List"}, false)
			id, ok := b.apiID(lib, readName)
			if !ok {
				b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s (tuple read API unresolved)", m.Name)
				return wire.NewMsg(map[int][]any{})
			}
			base := b.emitValueExpr(fc, m.Object)
			pos := m.DotSpan
			if posString(pos) == "" {
				pos = m.NameSpan
			}
			return wire.FuncVal(stmtCaller(pos, "Invoke "+readName, id, []*wire.Msg{base, wire.VarValueInt(int64(m.Fact.Slot))}, nil))
		case ir.MemberFactGraphField:
			recv := wire.FuncVal(stmtCaller(e.Span, "Invoke GlobalEntity", opGlobalEntity, nil, nil))
			fpos := posString(m.Fact.FieldSpan)
			if fpos == "" {
				b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s (graph field pos unresolved)", m.Name)
				return wire.NewMsg(map[int][]any{})
			}
			return wire.FuncVal(stmtCaller(m.NameSpan, "Invoke GetGraphProperty", opGetGraphField, []*wire.Msg{recv, wire.VarValueString(b.graphID(m.Fact.GraphModule)), wire.VarValueString(fpos)}, nil))
		}
	}
	// Vector axis read: obj.X/Y/Z via Math intrinsic getter.
	if spec, isVec := vectorSpecFor(m.Object.Type); isVec && isVectorAxis(m.Name) {
		getter := spec.read[m.Name]
		if id, ok := b.apiID("Math.fcc", getter); ok {
			base := b.emitValueExpr(fc, m.Object)
			return wire.FuncVal(stmtCaller(m.NameSpan, "Invoke "+getter, id, []*wire.Msg{base}, nil))
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s (vector getter %s unresolved)", m.Name, getter)
		return wire.NewMsg(map[int][]any{})
	}
	// Component property read: recv<Comp>.Prop (V1 tries property
	// before graph field in read position, binding.go:183-188).
	if recvExpr, comp, ok := b.propertyTarget(e); ok {
		if pid, ok2 := b.propertyID(comp, m.Name); ok2 {
			if id, ok3 := b.apiID("", "GetReplicationData"); ok3 {
				host := b.emitValueExpr(fc, recvExpr)
				pos := m.DotSpan
				if posString(pos) == "" {
					pos = m.NameSpan
				}
				return wire.FuncVal(stmtCaller(pos, "Invoke GetReplicationData", id, []*wire.Msg{host, wire.VarValueInt64(pid)}, nil))
			}
			b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s.%s (property getter unresolved)", comp, m.Name)
			return wire.NewMsg(map[int][]any{})
		}
		// Not a component property: fall through to graph field (V1
		// tries property first only when the component decl binds).
	}
	// Graph field read through entity-generic receiver: recv<Type>.Field.
	if recvExpr, graphModule, fi, ok := b.graphFieldTarget(e); ok {
		receiver := b.emitValueExpr(fc, recvExpr)
		pos := m.DotSpan
		if posString(pos) == "" {
			pos = m.NameSpan
		}
		return wire.FuncVal(stmtCaller(pos, "Invoke GetGraphProperty", opGetGraphField, []*wire.Msg{receiver, wire.VarValueString(b.graphID(graphModule)), wire.VarValueString(fi.pos)}, nil))
	}
	// Funcpoint value through a graph qualifier:
	// recv<Type>.Func or Graph.Func (V1 bindFunctionValue).
	if v, ok := b.funcPointMemberValue(fc, e); ok {
		return v
	}
	b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr member %s", m.Name)
	return wire.NewMsg(map[int][]any{})
}

// funcPointValueMsg builds the funcpoint VarValue
// {ListValue:[receiver, graphID, slot], IsFuncPoint=1}
// (V1 lowerFunctionValue, emit_lower.go:177-191). A nil receiver is
// the empty VarValue.
func (b *builder) funcPointValueMsg(receiver *wire.Msg, module string, slot int) *wire.Msg {
	if receiver == nil {
		receiver = wire.NewMsg(map[int][]any{})
	}
	return wire.NewMsg(map[int][]any{
		wire.VarValueFieldListValue:   wire.MsgsToAny([]*wire.Msg{receiver, wire.VarValueString(b.graphID(module)), wire.VarValueInt(int64(slot))}),
		wire.VarValueFieldIsFuncPoint: wire.V64(1),
	})
}

func (b *builder) funcPointMemberValue(fc *fnCtx, e ir.Expr) (*wire.Msg, bool) {
	if e.Kind != ir.ExprMember || e.Member == nil {
		return nil, false
	}
	m := e.Member
	obj := m.Object
	if obj.Kind == ir.ExprGenericPostfix && obj.Generic != nil && len(obj.Generic.Args) > 0 {
		gname := typeNameOf(obj.Generic.Args[0])
		var found *graphFuncInfo
		for _, mod := range b.graphModules[gname] {
			if fi, ok := b.graphFuncs[mod][m.Name]; ok {
				if found != nil {
					return nil, false // ambiguous graph name
				}
				ff := fi
				found = &ff
			}
		}
		if found != nil {
			recv := b.emitValueExpr(fc, obj.Generic.Object)
			return b.funcPointValueMsg(recv, found.module, found.slot), true
		}
		return nil, false
	}
	if obj.Kind == ir.ExprIdent && obj.Ident != nil {
		head := obj.Ident.Name
		if _, isLocal := fc.lookup(head); isLocal {
			return nil, false
		}
		if _, isField := fc.fields[head]; isField {
			return nil, false
		}
		var found *graphFuncInfo
		for _, mod := range b.graphModules[head] {
			if fi, ok := b.graphFuncs[mod][m.Name]; ok {
				if found != nil {
					return nil, false
				}
				ff := fi
				found = &ff
			}
		}
		if found != nil {
			return b.funcPointValueMsg(nil, found.module, found.slot), true
		}
	}
	return nil, false
}

func (b *builder) emitIndexValue(fc *fnCtx, e ir.Expr) *wire.Msg {
	if e.Index == nil {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr index (missing IR IndexExpr)")
		return wire.NewMsg(map[int][]any{})
	}
	lib, readName := collectionABI(e.Index.Object.Type, false)
	id, ok := b.apiID(lib, readName)
	if !ok {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr index (collection API %s unresolved)", readName)
		return wire.NewMsg(map[int][]any{})
	}
	base := b.emitValueExpr(fc, e.Index.Object)
	key := b.emitValueExpr(fc, e.Index.Index)
	return wire.FuncVal(stmtCaller(e.Span, "Invoke "+readName, id, []*wire.Msg{base, key}, nil))
}

// emitVectorValue: all-numeric literals go through the vector carrier
// payload directly; otherwise the Math.fcc constructor intrinsic is
// used (V1 vector_expr.go:57-79). Quaternion has no constructor ABI in
// V1 either — non-literal elements stay unsupported there too.
func (b *builder) emitVectorValue(fc *fnCtx, e ir.Expr) *wire.Msg {
	if e.Vector == nil {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr vector (missing IR VectorExpr)")
		return wire.NewMsg(map[int][]any{})
	}
	head := e.Vector.Head
	vals := make([]float64, 0, len(e.Vector.Elems))
	allLiteral := true
	for _, el := range e.Vector.Elems {
		f, ok := literalNumber(el)
		if !ok {
			allLiteral = false
			break
		}
		vals = append(vals, f)
	}
	if allLiteral {
		switch head {
		case "Vector2":
			return wire.VarValueVector2(vals[0], vals[1])
		case "Vector3":
			return wire.VarValueVector3(vals[0], vals[1], vals[2])
		case "Quaternion":
			return wire.VarValueQuaternion(vals)
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr vector %s (unknown carrier)", head)
		return wire.NewMsg(map[int][]any{})
	}
	spec, ok := vectorSpecs[head]
	if !ok || spec.ctor == "" {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr vector %s (needs constructor intrinsic)", head)
		return wire.NewMsg(map[int][]any{})
	}
	id, ok2 := b.apiID("Math.fcc", spec.ctor)
	if !ok2 {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr vector %s (constructor %s unresolved)", head, spec.ctor)
		return wire.NewMsg(map[int][]any{})
	}
	args := make([]*wire.Msg, 0, len(e.Vector.Elems))
	for _, el := range e.Vector.Elems {
		args = append(args, b.emitValueExpr(fc, el))
	}
	m := stmtCaller(e.Span, "Invoke "+spec.ctor, id, args, nil)
	if tid := b.storageTypeID(ir.TypeRef{Name: head}); tid != 0 {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
	}
	return wire.FuncVal(m)
}

func literalNumber(e ir.Expr) (float64, bool) {
	if e.Kind == ir.ExprParen && e.Inner != nil {
		return literalNumber(*e.Inner)
	}
	if e.Kind != ir.ExprLiteral || e.Literal == nil {
		return 0, false
	}
	switch e.Literal.Kind {
	case ir.LitInt:
		f := float64(parseInt64(e.Literal.Text, e.Literal.Neg))
		return f, true
	case ir.LitFloat:
		return parseFloat(e.Literal.Text, e.Literal.Neg), true
	}
	return 0, false
}

// emitCastValue implements V1 bind-time cast semantics
// (binding_types.go:13-63): non-literal operands keep their wire shape
// (retag only); literal operands re-encode through the target carrier,
// reading the target zero when the source carrier differs.
func (b *builder) emitCastValue(fc *fnCtx, e ir.Expr) *wire.Msg {
	if e.Cast == nil {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr cast (missing IR CastExpr)")
		return wire.NewMsg(map[int][]any{})
	}
	target := e.Type
	if !typePresent(target) {
		target = e.Cast.Type
	}
	tn := typeNameOf(target)
	v := e.Cast.Value
	if v.Kind == ir.ExprLiteral && v.Literal != nil {
		lit := v.Literal
		switch lit.Kind {
		case ir.LitNil:
			return b.zeroValue(target)
		case ir.LitInt:
			n := parseInt64(lit.Text, lit.Neg)
			switch tn {
			case "int64":
				return wire.BoxedInt64Value(uint64(n))
			case "int":
				return wire.VarValueInt(n)
			case "float", "BigFloat":
				return b.zeroValue(target)
			}
		case ir.LitFloat:
			switch tn {
			case "int", "float":
				return b.zeroValue(target)
			}
		default:
			if carrierOfLiteralKind(lit.Kind) == tn {
				return b.emitLiteral(v)
			}
			if isScalarCarrierName(tn) {
				return b.zeroValue(target)
			}
		}
	}
	return b.emitValueExpr(fc, v)
}

func carrierOfLiteralKind(k ir.LiteralKind) string {
	switch k {
	case ir.LitInt:
		return "int"
	case ir.LitFloat:
		return "float"
	case ir.LitString:
		return "string"
	case ir.LitBool:
		return "bool"
	case ir.LitColor:
		return "Color"
	}
	return ""
}

func isScalarCarrierName(n string) bool {
	switch n {
	case "bool", "int", "int64", "float", "string", "Color", "BigFloat", "Vector2", "Vector3", "Quaternion":
		return true
	}
	return false
}

// qualifiedEnumValue encodes an enum member literal from the mirror
// or editor enum tables (quoted raw values are string carriers,
// numbers are int carriers).
func (b *builder) qualifiedEnumValue(typeName, member string) (*wire.Msg, bool) {
	if b.gen == nil || typeName == "" {
		return nil, false
	}
	if b.gen.Mirror != nil {
		if items, ok := b.gen.Mirror.EnumItems[typeName]; ok {
			if raw, ok2 := items[member]; ok2 {
				if strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") && len(raw) >= 2 {
					return wire.VarValueString(raw[1 : len(raw)-1]), true
				}
				if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
					return wire.VarValueInt(n), true
				}
				return nil, false
			}
		}
	}
	if snap := b.gen.Editor; snap != nil {
		if v, ok := snap.EnumMemberValue(typeName, member); ok {
			if v.IsString {
				return wire.VarValueString(v.Str), true
			}
			return wire.VarValueInt(v.Integer), true
		}
	}
	return nil, false
}

// emitIdentLiteralValue encodes enum member literals (TypeName.Member
// in field-default position). Project enums need element witnesses
// from the allocator (P7-D); unresolved stays an honest diagnostic.
func (b *builder) emitIdentLiteralValue(fc *fnCtx, e ir.Expr) *wire.Msg {
	if e.IdentLit == nil {
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit ident literal (missing IR IdentLiteralExpr)")
		return wire.NewMsg(map[int][]any{})
	}
	tn := typeNameOf(e.IdentLit.Type)
	if e.IdentLit.HasValue {
		if e.IdentLit.IsString {
			return wire.VarValueString(unquote(e.IdentLit.Value))
		}
		if n, ok := parseEnumInt(e.IdentLit.Value); ok {
			if e.IdentLit.Boxed {
				return wire.VarValueInt64(uint64(n))
			}
			return wire.VarValueInt(n)
		}
	}
	if v, ok := b.qualifiedEnumValue(tn, e.IdentLit.Name); ok {
		return v
	}
	b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported ident literal %s.%s (enum value unresolved)", tn, e.IdentLit.Name)
	return wire.NewMsg(map[int][]any{})
}

func parseEnumInt(text string) (int64, bool) {
	neg := strings.HasPrefix(text, "-")
	digits := strings.ReplaceAll(strings.TrimPrefix(text, "-"), "_", "")
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ast.UnaryOp, expr ir.Expr) *wire.Msg {
	v := b.emitValueExpr(fc, expr)
	switch op {
	case ast.OpNot:
		m := stmtCaller(span, "Invoke Not", opNot, []*wire.Msg{v}, nil)
		if id, ok := b.mirrorTypeID("bool"); ok {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
		}
		return wire.FuncVal(m)
	case ast.OpNeg:
		// V1 (operators.go:40-48): unary minus is Arithmetic (*, sel 3)
		// with literal -1 on the left; result type = operand type.
		m := stmtCaller(span, "Invoke Arithmetic", opArithmetic, []*wire.Msg{wire.VarValueInt(-1), wire.VarValueInt(3), v}, nil)
		retName := typeNameOf(expr.Type)
		if retName == "" {
			retName = "int"
		}
		if id, ok := b.mirrorTypeID(retName); ok {
			m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
		}
		return wire.FuncVal(m)
	default:
		b.diag(contract.RuleEmitUnsupported, span, "unsupported unary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
}

func (b *builder) emitBinary(fc *fnCtx, span contract.Span, op ast.BinaryOp, left, right ir.Expr, resultType ir.TypeRef) *wire.Msg {
	l := b.emitValueExpr(fc, left)
	r := b.emitValueExpr(fc, right)
	return b.emitBinaryValues(fc, span, left.Span, op, l, r, left.Type, right.Type, resultType)
}

// emitBinaryValues shapes one binary operator caller from pre-lowered
// operands (V1 lowerBinary, operators.go:178-200): compare/arithmetic
// params [l, sel, r], bitwise [l, r, sel] with f1 at the left operand,
// string + via the Connect intrinsic; f9 is the result carrier.
// posOverride-less spans: caller passes the operator span; bitwise
// repositions to the left operand via leftSpan.
func (b *builder) emitBinaryValues(fc *fnCtx, span, leftPos contract.Span, op ast.BinaryOp, l, r *wire.Msg, lTyp, rTyp ir.TypeRef, resultType ir.TypeRef) *wire.Msg {
	// Vector arithmetic goes through Math intrinsics (V1
	// bindVectorOperator): vec op vec (same type, * excluded), vec *
	// scalar, scalar * vec (args swapped to vec-first).
	if op == ast.OpAdd || op == ast.OpSub || op == ast.OpMul {
		tok := map[ast.BinaryOp]string{ast.OpAdd: "+", ast.OpSub: "-", ast.OpMul: "*"}[op]
		ln, rn := typeNameOf(lTyp), typeNameOf(rTyp)
		if spec, ok := vectorSpecs[ln]; ok && ln == rn {
			if tok == "*" {
				b.diag(contract.RuleEmitUnsupported, span, "unsupported binary op * on vectors %s", ln)
				return wire.NewMsg(map[int][]any{})
			}
			if iname, has := spec.binary[tok]; has {
				if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
					m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{l, r}, nil)
					if tid := b.storageTypeID(lTyp); tid != 0 {
						m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
					}
					return wire.FuncVal(m)
				}
			}
		}
		if op == ast.OpMul {
			if spec, ok := vectorSpecs[rn]; ok && isNumericTypeName(ln) {
				if iname, has := spec.binary["*"]; has {
					if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
						m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{r, l}, nil)
						if tid := b.storageTypeID(rTyp); tid != 0 {
							m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
						}
						return wire.FuncVal(m)
					}
				}
			}
			if spec, ok := vectorSpecs[ln]; ok && isNumericTypeName(rn) {
				if iname, has := spec.binary["*"]; has {
					if id, ok2 := b.apiID("Math.fcc", iname); ok2 {
						m := stmtCaller(span, "Invoke "+iname, id, []*wire.Msg{l, r}, nil)
						if tid := b.storageTypeID(lTyp); tid != 0 {
							m.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
						}
						return wire.FuncVal(m)
					}
				}
			}
		}
	}
	name, opcode, selector, retName, bitwise := binaryOpInfo(op)
	if opcode == 0 {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported binary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
	if op == ast.OpAdd && (typeNameOf(lTyp) == "string" || typeNameOf(rTyp) == "string") {
		return b.stringConcatValue(span, l, r)
	}
	var params []*wire.Msg
	pos := span
	if bitwise {
		params = []*wire.Msg{l, r, wire.VarValueInt(selector)}
		pos = leftPos // V1: bitwise f1 is the left operand position
	} else {
		params = []*wire.Msg{l, wire.VarValueInt(selector), r}
	}
	m := stmtCaller(pos, name, opcode, params, nil)
	if retName == "" {
		retName = arithmeticResultName(resultType, lTyp, rTyp)
	}
	if id, ok := b.mirrorTypeID(retName); ok {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(id)
	} else {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported binary result type %s", retName)
	}
	return wire.FuncVal(m)
}

// arithmeticResultName mirrors V1 promotion (operators.go:108-116)
// restricted to expression context (int64 only arises in compound
// rewrites): sema result type wins, then operand promotion.
func arithmeticResultName(resultType, lTyp, rTyp ir.TypeRef) string {
	if n := typeNameOf(resultType); n != "" {
		return n
	}
	ln, rn := typeNameOf(lTyp), typeNameOf(rTyp)
	switch {
	case ln == "BigFloat" || rn == "BigFloat":
		return "BigFloat"
	case ln == "float" || rn == "float":
		return "float"
	case ln == "Number" || rn == "Number":
		return "Number"
	}
	return "int"
}

func binaryOpInfo(op ast.BinaryOp) (name string, opcode uint64, selector int64, ret string, bitwise bool) {
	switch op {
	case ast.OpLt:
		return "Invoke Compare", opCompare, 1, "bool", false
	case ast.OpLte:
		return "Invoke Compare", opCompare, 2, "bool", false
	case ast.OpGte:
		return "Invoke Compare", opCompare, 3, "bool", false
	case ast.OpGt:
		return "Invoke Compare", opCompare, 4, "bool", false
	case ast.OpEq:
		return "Invoke Compare", opCompare, 5, "bool", false
	case ast.OpNeq:
		return "Invoke Compare", opCompare, 6, "bool", false
	case ast.OpAnd:
		return "Invoke Compare", opCompare, 7, "bool", false
	case ast.OpOr:
		return "Invoke Compare", opCompare, 8, "bool", false
	case ast.OpAdd:
		return "Invoke Arithmetic", opArithmetic, 1, "", false
	case ast.OpSub:
		return "Invoke Arithmetic", opArithmetic, 2, "", false
	case ast.OpMul:
		return "Invoke Arithmetic", opArithmetic, 3, "", false
	case ast.OpDiv:
		return "Invoke Arithmetic", opArithmetic, 4, "", false
	case ast.OpMod:
		return "Invoke Arithmetic", opArithmetic, 5, "", false
	case ast.OpBitAnd:
		return "Invoke BitwiseCommon", opBitwiseCommon, 6, "int", true
	case ast.OpBitOr:
		return "Invoke BitwiseCommon", opBitwiseCommon, 7, "int", true
	case ast.OpBitXor:
		return "Invoke BitwiseCommon", opBitwiseCommon, 8, "int", true
	case ast.OpShl:
		return "Invoke BitwiseCommon", opBitwiseCommon, 9, "int", true
	case ast.OpShr:
		return "Invoke BitwiseCommon", opBitwiseCommon, 10, "int", true
	default:
		return "", 0, 0, "", false
	}
}

func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	// Carrier zeros by resolved type name (V1 carrier.Table.ZeroWire);
	// names without a value carrier (object/Type/LocString/unknown
	// named types) default to the empty VarValue, matching localDefault.
	switch typeNameOf(t) {
	case "bool":
		return wire.VarValueBool(false)
	case "int", "int64", "Color", "Type":
		return wire.VarValueInt(0)
	case "float":
		return wire.VarValueFloat(0)
	case "string":
		return wire.VarValueString("")
	case "BigFloat":
		if v, ok := wire.VarValueBigFloat("0"); ok {
			return v
		}
	case "Vector2":
		return wire.VarValueVector2(0, 0)
	case "Vector3":
		return wire.VarValueVector3(0, 0, 0)
	case "Quaternion":
		return wire.VarValueQuaternion([]float64{0, 0, 0, 0})
	}
	return wire.NewMsg(map[int][]any{})
}

func (b *builder) emitLiteral(e ir.Expr) *wire.Msg {
	if e.Literal == nil {
		return wire.VarValueInt(0)
	}
	lit := e.Literal
	// Typed context (sema-resolved e.Type) drives carrier choice:
	// int64/BigFloat targets box/encode accordingly (V1 bindExpectedType
	// retypes literals before carrier encoding).
	tn := typeNameOf(e.Type)
	switch lit.Kind {
	case ir.LitInt:
		n := parseInt64(lit.Text, lit.Neg)
		if tn == "BigFloat" {
			if v, ok := wire.VarValueBigFloat(decimalText(lit)); ok {
				return v
			}
		}
		if tn == "int64" || n < -2147483648 || n > 2147483647 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	case ir.LitFloat:
		if tn == "BigFloat" {
			if v, ok := wire.VarValueBigFloat(decimalText(lit)); ok {
				return v
			}
		}
		return wire.VarValueFloat(parseFloat(lit.Text, lit.Neg))
	case ir.LitString:
		return wire.VarValueString(unquote(lit.Text))
	case ir.LitBool:
		return wire.VarValueBool(lit.Text == "true")
	case ir.LitNil:
		return wire.NewMsg(map[int][]any{})
	case ir.LitColor:
		if v, ok := parseColorLiteral(lit.Text); ok {
			return wire.VarValueInt(v)
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported color literal %q", lit.Text)
		return wire.VarValueInt(0)
	default:
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported literal kind %d", lit.Kind)
		return wire.VarValueInt(0)
	}
}

// decimalText renders a numeric literal back to signed decimal text
// (Neg is set by the parser for `-123` forms).
func decimalText(lit *ir.LiteralExpr) string {
	if lit.Neg && !strings.HasPrefix(lit.Text, "-") {
		return "-" + lit.Text
	}
	return lit.Text
}

func parseInt64(s string, neg bool) int64 {
	var v int64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		v = v*10 + int64(c-'0')
	}
	if neg {
		return -v
	}
	return v
}

func parseFloat(s string, neg bool) float64 {
	var ip, fp int64
	var fracDiv float64 = 1
	seenDot := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			seenDot = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		d := int64(c - '0')
		if !seenDot {
			ip = ip*10 + d
		} else {
			fp = fp*10 + d
			fracDiv *= 10
		}
	}
	v := float64(ip)
	if fracDiv > 1 {
		v += float64(fp) / fracDiv
	}
	if neg {
		v = -v
	}
	return v
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseColorLiteral(text string) (int64, bool) {
	hex, ok := strings.CutPrefix(text, "#")
	if !ok {
		return 0, false
	}
	switch len(hex) {
	case 3:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}) + "ff"
	case 4:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2], hex[3], hex[3]})
	case 6:
		hex += "ff"
	case 8:
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, false
	}
	return int64(int32(v)), true
}

func (b *builder) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	b.diags = append(b.diags, contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseEmit, Span: span, Message: fmt.Sprintf(format, args...)})
}

func stmtKindName(k ir.StmtKind) string {
	switch k {
	case ir.StmtVar:
		return "var"
	case ir.StmtAssign:
		return "assign"
	case ir.StmtCompoundAssign:
		return "compound_assign"
	case ir.StmtIncDec:
		return "incdec"
	case ir.StmtFuncPointAssign:
		return "funcpoint_assign"
	case ir.StmtReturn:
		return "return"
	case ir.StmtIf:
		return "if"
	case ir.StmtFor:
		return "for"
	case ir.StmtWhile:
		return "while"
	case ir.StmtSwitch:
		return "switch"
	case ir.StmtBlock:
		return "block"
	case ir.StmtExpr:
		return "expr"
	case ir.StmtCall:
		return "call"
	case ir.StmtBreak:
		return "break"
	case ir.StmtContinue:
		return "continue"
	default:
		return fmt.Sprintf("stmt(%d)", k)
	}
}

func exprKindName(k ir.ExprKind) string {
	switch k {
	case ir.ExprLiteral:
		return "literal"
	case ir.ExprIdent:
		return "ident"
	case ir.ExprEntityRef:
		return "entity_ref"
	case ir.ExprMember:
		return "member"
	case ir.ExprIndex:
		return "index"
	case ir.ExprCall:
		return "call"
	case ir.ExprUnary:
		return "unary"
	case ir.ExprBinary:
		return "binary"
	case ir.ExprCast:
		return "cast"
	case ir.ExprTypeof:
		return "typeof"
	case ir.ExprList:
		return "list"
	case ir.ExprMap:
		return "map"
	case ir.ExprTuple:
		return "tuple"
	case ir.ExprVector:
		return "vector"
	case ir.ExprParen:
		return "paren"
	case ir.ExprOutVar:
		return "outvar"
	case ir.ExprGenericPostfix:
		return "generic_postfix"
	case ir.ExprIdentLiteral:
		return "ident_literal"
	case ir.ExprAnonFunc:
		return "anon_func"
	case ir.ExprLocString:
		return "locstring"
	default:
		return fmt.Sprintf("expr(%d)", k)
	}
}
