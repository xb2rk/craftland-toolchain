package parity

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// ReturnClassOracle is parity's witness-query contract. The
// interface lives in sema (D7: sema owns the return class keys
// and tables; parity only consumes answers, and session
// carries the same-compile oracle on its Result without
// importing parity). A nil oracle leaves derived returns
// unbound in bindDerivedReturnIDs.
type ReturnClassOracle = sema.ReturnClassOracle

// Bindings maps one ID space to id -> canonical name.
type Bindings map[wire.IDSpace]map[uint64]string

// binder accumulates one side's bindings plus the witness
// conflicts that kept names unbound (D7): a binding table is
// only a valid alpha-renaming when it is consistent, so
// conflicts are surfaced on Report instead of silently
// rendering raw IDs. The sink is nil-safe (discard mode).
type binder struct {
	b         Bindings
	conflicts *[]string
}

func (bb *binder) bind(space wire.IDSpace, id uint64, name string) {
	if id == 0 || name == "" {
		return
	}
	m := bb.b[space]
	if m == nil {
		m = map[uint64]string{}
		bb.b[space] = m
	}
	if prev, exists := m[id]; exists {
		if prev != name {
			bb.conflict("%s id %d bound to both %q and %q", space, id, prev, name)
		}
		return
	}
	m[id] = name
}

func (bb *binder) conflict(format string, args ...any) {
	if bb.conflicts != nil {
		*bb.conflicts = append(*bb.conflicts, fmt.Sprintf(format, args...))
	}
}

func sortedKeysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedIDsOf(m map[uint64]bool) []uint64 {
	out := make([]uint64, 0, len(m))
	for id := range m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// name returns the canonical rendering of id in space: the
// bound name when present, else the raw number (opcodes and
// dialect pins stay numeric when unbound; sentinels render
// as signed).
func (b Bindings) name(space wire.IDSpace, id uint64) string {
	if n, ok := b[space][id]; ok {
		return string(space) + ":" + n
	}
	return "#" + strconv.FormatInt(int64(id), 10)
}

// BindingsOf derives the binding table for one bundle from
// its own assemblies (declared types/enums/events/apis/props),
// the dialect scalar pins, optionally the editor snapshot
// (component/enum/event registrations), and witness binding
// for correspondence the assemblies never declare (receiver
// singletons, derived returns, graph listeners). It also
// returns the witness conflicts that kept names unbound:
// bindings are a valid alpha-renaming only when consistent,
// and Report.Equal (D7) requires zero conflicts. This is each
// side's half of alpha-renaming: IDs mean whatever that side's
// own evidence binds them to.
func BindingsOf(files map[string][]byte, ed *toolchain.EditorSnapshot, oracle ...ReturnClassOracle) (Bindings, []string) {
	var conflicts []string
	bb := &binder{b: Bindings{}, conflicts: &conflicts}
	for _, pin := range dialect.Pins() {
		bb.bind(wire.IDSpaceType, pin.ID, pin.Name)
	}
	generics := map[uint64]genericEnt{}
	names := []string{}
	for name := range files {
		if strings.HasSuffix(name, ".fccb") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		m := decodeBlob(files[name], wire.MsgAssembly)
		if m == nil {
			continue
		}
		types := map[uint64]string{}
		tree := m.GetMessage(wire.Assembly_CustomTypeMap)
		for _, ty := range tree.GetMessages(wire.TypeTree_TypeMap) {
			id, _ := ty.GetVar(wire.UgcType_ID)
			tname := ty.GetString(wire.UgcType_Name)
			declareKind, _ := ty.GetVar(wire.UgcType_Declare)
			if tname == "" && declareKind == 16 {
				tname = genericDeclarationName(ty)
				tag, _ := ty.GetVar(wire.UgcType_GenericsID)
				t0, _ := ty.GetVar(wire.UgcType_T0ID)
				t1, _ := ty.GetVar(wire.UgcType_T1ID)
				generics[id] = genericEnt{tag: tag, t0: t0, t1: t1}
			}
			if tname == "" && declareKind == 4 {
				tname = fmt.Sprintf("anonymous alias %d", id)
			}
			types[id] = tname
			bb.bind(wire.IDSpaceType, id, tname)
		}
		for _, prop := range tree.GetMessages(wire.TypeTree_CmpProps) {
			id, _ := prop.GetVar(wire.TypeProp_ID)
			pname := prop.GetString(wire.TypeProp_Name)
			bb.bind(wire.IDSpaceProp, id, pname)
		}
		for _, comp := range tree.GetMessages(wire.TypeTree_Components) {
			owner, _ := comp.GetVar(wire.TypeComp_ID)
			ownerName := types[owner]
			for _, pid := range comp.GetPacked(wire.TypeComp_Props) {
				if pname := bb.b[wire.IDSpaceProp][pid]; pname != "" && ownerName != "" && !strings.Contains(pname, ".") {
					// Owner-qualified form wins over the bare
					// prop name (bind() never overwrites).
					bb.b[wire.IDSpaceProp][pid] = ownerName + "." + pname
				}
			}
		}
		for _, en := range m.GetMessages(wire.Assembly_CustomEnumData) {
			id, _ := en.GetVar(wire.EnumType_TypeID)
			bb.bind(wire.IDSpaceType, id, en.GetString(wire.EnumType_Name))
		}
		for _, ev := range m.GetMessages(wire.Assembly_CustomEventData) {
			id, _ := ev.GetVar(wire.CustomEvent_ID)
			bb.bind(wire.IDSpaceEvent, id, ev.GetString(wire.CustomEvent_Name))
		}
		for _, api := range m.GetMessages(wire.Assembly_CustomAPIData) {
			id, _ := api.GetVar(wire.CustomAPI_ID)
			bb.bind(wire.IDSpaceAPI, id, api.GetString(wire.CustomAPI_Name))
		}
	}
	if ed != nil {
		for name, id := range ed.Components {
			bb.bind(wire.IDSpaceType, id.Uint64(), name)
		}
		for name, id := range ed.Types {
			bb.bind(wire.IDSpaceType, id.Uint64(), name)
		}
		for name, id := range ed.EnumIDs {
			bb.bind(wire.IDSpaceType, id.Uint64(), name)
		}
		for site, ev := range ed.Events {
			_, name, _ := strings.Cut(site, "\x00")
			bb.bind(wire.IDSpaceEvent, ev.ID.Uint64(), name)
		}
		for id, p := range ed.Props {
			name := p.Name
			if p.Component != "" && !strings.Contains(name, ".") {
				name = p.Component + "." + name
			}
			bb.bind(wire.IDSpaceProp, id.Uint64(), name)
		}
	}
	bindGenericShapes(generics, bb)
	bindReceiverWitness(files, bb)
	var oc ReturnClassOracle
	if len(oracle) > 0 {
		oc = oracle[0]
	}
	bindDerivedReturnIDs(files, bb, oc)
	bindEventWitness(files, bb)
	return bb.b, conflicts
}

// bindEventWitness binds graph-listener event IDs by their
// listener name (Phase 8 C8, after V1 BindStockReceiverTypes'
// witness shape): stock and candidate allocate listener
// event IDs independently (sequential from disjoint bases),
// and no assembly declares graph-local listeners, so only
// the Rule caller name identifies the event across sides.
// A name binds only when every Rule with that name in the
// bundle agrees on one ID and that ID names nothing else;
// conflicts stay unbound and diff loudly.
func bindEventWitness(files map[string][]byte, bb *binder) {
	man := loadManifest(files)
	if man == nil {
		return
	}
	nameToID := map[string]uint64{}
	idToName := map[uint64]string{}
	badName := map[string]bool{}
	badID := map[uint64]bool{}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if man.GraphID2Path[name] == "" {
			continue
		}
		g := decodeBlob(files[name], wire.MsgGraph)
		if g == nil {
			continue
		}
		for _, r := range g.GetMessages(wire.Graph_Rules) {
			id, ok := r.GetVar(wire.Rule_EventType)
			if !ok || id == 0 {
				continue
			}
			cd := r.GetMessage(wire.Rule_CallerData)
			if cd == nil {
				continue
			}
			listener := cd.GetString(wire.FuncCaller_Name)
			if listener == "" {
				continue
			}
			if prev, exists := nameToID[listener]; exists && prev != id {
				badName[listener] = true
				delete(nameToID, listener)
				if idToName[prev] == listener {
					delete(idToName, prev)
				}
				continue
			}
			if prevName, exists := idToName[id]; exists && prevName != listener {
				badID[id] = true
				delete(idToName, id)
				if nameToID[prevName] == id {
					delete(nameToID, prevName)
				}
				continue
			}
			nameToID[listener] = id
			idToName[id] = listener
		}
	}
	for listener, id := range nameToID {
		if badName[listener] || badID[id] {
			continue
		}
		bb.bind(wire.IDSpaceEvent, id, listener)
	}
	for _, listener := range sortedKeysOf(badName) {
		bb.conflict("event witness %s disagrees on listener ID", listener)
	}
	for _, id := range sortedIDsOf(badID) {
		bb.conflict("event witness id %d names multiple listeners", id)
	}
}

// bindReceiverWitness binds the entity-receiver return type
// singletons (Phase 8 C3, after V1 BindStockReceiverTypes in
// archived bind/witnessbind.go): stock interns one return ID
// per receiver kind per generation and declares it in no
// assembly, so assembly-derived bindings can never name it.
// Witnesses are the callers NAMED Invoke ThisEntity / Invoke
// GetGlobalEntity (any opcode: entity-typed ordinary callers
// reuse the same receiver IDs, Phase 8 C5). A kind binds only
// when every witness caller agrees on a single ID in the
// allocated range; disagreement (or a sentinel) stays unbound
// and diffs loudly.
func bindReceiverWitness(files map[string][]byte, bb *binder) {
	man := loadManifest(files)
	if man == nil {
		return
	}
	seen := map[string]uint64{} // receiver caller name -> sole return ID
	bad := map[string]bool{}
	var walk func(m *wire.Msg)
	walk = func(m *wire.Msg) {
		if m == nil {
			return
		}
		if m.Kind == wire.MsgFuncCaller {
			name := m.GetString(wire.FuncCaller_Name)
			if name == "Invoke ThisEntity" || name == "Invoke GetGlobalEntity" {
				if len(m.GetMessages(wire.FuncCaller_Params)) == 0 {
					if id, ok := m.GetVar(wire.FuncCaller_ReturnType); ok && dialect.IDFromUint64(id).IsAllocated() && id != dialect.RetVoid.Uint64() && id != dialect.RetSub.Uint64() {
						if prev, exists := seen[name]; exists && prev != id {
							bad[name] = true
						} else {
							seen[name] = id
						}
					}
				}
			}
		}
		for _, vals := range m.V {
			for _, v := range vals {
				if mv, ok := v.(wire.MessageValue); ok {
					walk(mv.Msg)
				}
			}
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if man.GraphID2Path[name] == "" {
			continue
		}
		walk(decodeBlob(files[name], wire.MsgGraph))
	}
	for name, id := range seen {
		if bad[name] {
			continue
		}
		bindName := "struct:runtime:thisEntity"
		if name == "Invoke GetGlobalEntity" {
			bindName = "struct:runtime:globalEntity"
		}
		bb.bind(wire.IDSpaceType, id, bindName)
	}
	for _, name := range sortedKeysOf(bad) {
		bb.conflict("receiver witness %s disagrees on return ID", name)
	}
}

// bindDerivedReturnIDs names otherwise-unbound derived
// return IDs (Phase 8 C5/D2, the comparator half of V1
// BindStockReturnTypes). With an oracle, binding is by
// semantic class: declared funcs contribute their class by
// (file, name), builtin call sites by opcode, and a class
// binds only when every witness in the bundle agrees on one
// ID — conflict stays unbound and diffs loudly, exactly as
// V1 refuses to authorize comparison on a conflicting
// witness. Without an oracle, derived return IDs stay
// unbound and render raw (Phase 8 C8: the C5 ordinal
// fallback is retired — positional naming masked shape
// swaps; hermetic tests pass a fake oracle instead).
func bindDerivedReturnIDs(files map[string][]byte, bb *binder, oracle ReturnClassOracle) {
	man := loadManifest(files)
	if man == nil {
		return
	}
	type graphEnt struct{ key, blob string }
	ents := make([]graphEnt, 0, len(man.GraphID2Path))
	for blob, p := range man.GraphID2Path {
		ents = append(ents, graphEnt{normalizePath(p), blob})
	}
	sort.Slice(ents, func(i, j int) bool {
		if ents[i].key != ents[j].key {
			return ents[i].key < ents[j].key
		}
		return ents[i].blob < ents[j].blob
	})
	if oracle == nil {
		return
	}
	classToID := map[string]uint64{}
	idToClass := map[uint64]string{}
	badClass := map[string]bool{}
	badID := map[uint64]bool{}
	record := func(class string, id uint64) {
		if class == "" || id == 0 || !dialect.IDFromUint64(id).IsAllocated() || id == dialect.RetVoid.Uint64() || id == dialect.RetSub.Uint64() {
			return
		}
		if badClass[class] || badID[id] {
			return
		}
		if prev, ok := classToID[class]; ok && prev != id {
			badClass[class] = true
			delete(classToID, class)
			if idToClass[prev] == class {
				delete(idToClass, prev)
			}
			return
		}
		if prevClass, ok := idToClass[id]; ok && prevClass != class {
			badID[id] = true
			delete(idToClass, id)
			if classToID[prevClass] == id {
				delete(classToID, prevClass)
			}
			return
		}
		classToID[class] = id
		idToClass[id] = class
	}
	declPos := map[string]bool{}
	for _, e := range ents {
		g := decodeBlob(files[e.blob], wire.MsgGraph)
		if g == nil {
			continue
		}
		for _, fm := range g.GetMessages(wire.Graph_Functions) {
			if fm.Kind != wire.MsgFuncCaller {
				continue
			}
			pos := fm.GetString(wire.FuncCaller_ID)
			declPos[pos] = true
			id, ok := fm.GetVar(wire.FuncCaller_ReturnType)
			if !ok {
				continue
			}
			if class, ok := oracle.DeclaredReturnClass(stripPos(pos), fm.GetString(wire.FuncCaller_Name)); ok {
				record(class, id)
			}
		}
	}
	var walk func(m *wire.Msg)
	walk = func(m *wire.Msg) {
		if m == nil {
			return
		}
		if m.Kind == wire.MsgFuncCaller && !declPos[m.GetString(wire.FuncCaller_ID)] {
			if op, ok := m.GetVar(wire.FuncCaller_Type); ok && op != 0 {
				if id, ok := m.GetVar(wire.FuncCaller_ReturnType); ok {
					if class, ok := oracle.BuiltinReturnClass(op); ok {
						record(class, id)
					}
				}
			}
		}
		for _, spec := range wire.Schemas[m.Kind] {
			for _, v := range m.Values(spec.Field) {
				if mv, ok := v.(wire.MessageValue); ok {
					walk(mv.Msg)
				}
			}
		}
	}
	for _, e := range ents {
		walk(decodeBlob(files[e.blob], wire.MsgGraph))
	}
	for class, id := range classToID {
		if badClass[class] || badID[id] {
			continue
		}
		// Receiver singleton classes (entity<Entity>/entity<Global>
		// returns) are the same identities the receiver witness
		// binds as struct:runtime:* — one canonical name per ID,
		// or the two witnesses conflict on every bundle (D7).
		name := "struct:class:" + class
		if class == "runtime:thisEntity" || class == "runtime:globalEntity" {
			name = "struct:" + class
		}
		bb.bind(wire.IDSpaceType, id, name)
	}
	for _, class := range sortedKeysOf(badClass) {
		bb.conflict("derived return class %s disagrees on ID", class)
	}
	for _, id := range sortedIDsOf(badID) {
		bb.conflict("derived return id %d names multiple classes", id)
	}
}

// stripPos drops the trailing :line:col from a position
// string, leaving the display file path used as the
// declared-class oracle key.
func stripPos(pos string) string {
	for i := 0; i < 2; i++ {
		j := strings.LastIndex(pos, ":")
		if j < 0 {
			return pos
		}
		pos = pos[:j]
	}
	return pos
}

// genericEnt is one Declare=16 generic type entry collected
// from assemblies for structural naming.
type genericEnt struct{ tag, t0, t1 uint64 }

// bindGenericShapes names declared generic types by their
// structure (Phase 8 C8): family tag plus argument names
// resolved through the bindings themselves, iterated to a
// fixpoint so nested generics (List<List<int>>) name
// identically on both sides regardless of allocator IDs.
// This replaces raw-number rendering (struct:List<3> becomes
// struct:List<int>) and the old ordinal derived naming.
func bindGenericShapes(generics map[uint64]genericEnt, bb *binder) {
	if len(generics) == 0 {
		return
	}
	b := bb.b
	if b[wire.IDSpaceType] == nil {
		b[wire.IDSpaceType] = map[uint64]string{}
	}
	for iter := 0; iter <= len(generics); iter++ {
		changed := false
		for id, g := range generics {
			name := genericStructName(g, b)
			if b[wire.IDSpaceType][id] != name {
				b[wire.IDSpaceType][id] = name
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

func genericStructName(g genericEnt, b Bindings) string {
	fam := ""
	switch g.tag {
	case 1:
		fam = "List"
	case 216:
		fam = "Map"
	default:
		fam = fmt.Sprintf("generic:%d", g.tag)
	}
	arg := func(id uint64) string {
		if n := b[wire.IDSpaceType][id]; n != "" {
			return n
		}
		return "#" + strconv.FormatInt(int64(id), 10)
	}
	if g.tag == 216 {
		return "struct:" + fam + "<" + arg(g.t0) + "," + arg(g.t1) + ">"
	}
	return "struct:" + fam + "<" + arg(g.t0) + ">"
}

func genericDeclarationName(m *wire.Msg) string {
	tag, _ := m.GetVar(wire.UgcType_GenericsID)
	t0, _ := m.GetVar(wire.UgcType_T0ID)
	t1, _ := m.GetVar(wire.UgcType_T1ID)
	switch {
	case tag == 1 && t1 == 0:
		return fmt.Sprintf("struct:List<%d>", t0)
	case tag == 216:
		return fmt.Sprintf("struct:Map<%d,%d>", t0, t1)
	default:
		return fmt.Sprintf("struct:generic:%d<%d,%d>", tag, t0, t1)
	}
}

// UnknownFields reports every decoded message field the wire
// schemas do not claim, per bundle file (Phase 8R Inc10
// schema gate): stock outputs are the schema truth, so a
// non-empty result means wire/schema.go is missing a field
// stock emits — schema drift to fix in wire, not a semantic
// diff to log. Files are classified by manifest inventory
// (graphs) and the .fccb suffix (assemblies); anything else
// (the manifest itself) is skipped.
func UnknownFields(files map[string][]byte) []string {
	man := loadManifest(files)
	var gaps []string
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var walk func(file string, m *wire.Msg)
	walk = func(file string, m *wire.Msg) {
		if m == nil {
			return
		}
		for _, u := range m.U {
			gaps = append(gaps, fmt.Sprintf("%s: %s unknown field %d wire %d (%d bytes)", file, m.Kind, u.Num, u.Wire, len(u.Data)))
		}
		for _, vals := range m.V {
			for _, v := range vals {
				if mv, ok := v.(wire.MessageValue); ok {
					walk(file, mv.Msg)
				}
			}
		}
	}
	for _, name := range names {
		if name == manifestName {
			continue
		}
		kind := wire.MsgGraph
		if strings.HasSuffix(name, ".fccb") {
			kind = wire.MsgAssembly
		} else if man == nil || man.GraphID2Path[name] == "" {
			continue
		}
		m := decodeBlob(files[name], kind)
		if m == nil {
			gaps = append(gaps, fmt.Sprintf("%s: undecodable %s blob", name, kind))
			continue
		}
		walk(name, m)
	}
	sort.Strings(gaps)
	return gaps
}

func decodeBlob(data []byte, kind wire.MessageKind) *wire.Msg {
	var wrapped bool
	for _, f := range wire.ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		return nil
	}
	inner := wire.UnwrapBlob(data)
	if len(inner) == 0 {
		return nil
	}
	return wire.DecodeMsg(inner, kind)
}

// CanonicalMsg renders a decoded message tree canonically:
// schema-order fields, ID-space values renamed through b,
// unknown fields preserved raw. Two bundles agree on a file
// iff their canonical renderings are equal.
func CanonicalMsg(m *wire.Msg, b Bindings) string {
	var sb strings.Builder
	writeMsg(&sb, m, b)
	return sb.String()
}

// varDefKey extracts the canonical sort key of one
// Graph.Variables entry: (name, folded position ID).
// Non-message values key as empty, keeping stable order.
func varDefKey(v wire.Value) (string, string) {
	mv, ok := v.(wire.MessageValue)
	if !ok || mv.Msg == nil {
		return "", ""
	}
	return mv.Msg.GetString(wire.VarDef_Name), canonicalPathString(wire.VarDef_ID, mv.Msg.GetString(wire.VarDef_ID))
}

func writeMsg(sb *strings.Builder, m *wire.Msg, b Bindings) {
	if m == nil {
		sb.WriteString("<nil>")
		return
	}
	sb.WriteString(m.Kind.String())
	sb.WriteString("{")
	for _, spec := range wire.Schemas[m.Kind] {
		vals := m.Values(spec.Field)
		if len(vals) == 0 {
			continue
		}
		if spec.Field == wire.Graph_Variables && len(vals) > 1 {
			// [stock-nondet] Stock emits Graph.Variables in Go-map
			// iteration order, nondeterministic run-to-run
			// (Phase 8 C2: two stock runs on one tree gave
			// rotated orders of the same declaration
			// sequence). Variables are a name-keyed set, so
			// canonical rendering sorts by (name, folded ID)
			// and both sides compare alike. Copy first:
			// never mutate the decoded message in place.
			vals = append([]wire.Value(nil), vals...)
			sort.SliceStable(vals, func(i, j int) bool {
				ni, idi := varDefKey(vals[i])
				nj, idj := varDefKey(vals[j])
				if ni != nj {
					return ni < nj
				}
				return idi < idj
			})
		}
		space, hasSpace := wire.IDSpaceOf(spec.Field)
		sb.WriteString(spec.Field.String())
		sb.WriteString("=")
		for i, v := range vals {
			if i > 0 {
				sb.WriteString(",")
			}
			writeValue(sb, v, spec, space, hasSpace, b)
		}
		sb.WriteString(";")
	}
	if len(m.U) > 0 {
		sb.WriteString("U=")
		for _, u := range m.U {
			fmt.Fprintf(sb, "%d/%d/%d/%q;", u.Num, u.Wire, u.Var, u.Data)
		}
	}
	sb.WriteString("}")
}

func writeValue(sb *strings.Builder, v wire.Value, spec wire.FieldSpec, space wire.IDSpace, hasSpace bool, b Bindings) {
	switch t := v.(type) {
	case wire.VarintValue:
		id := uint64(t)
		if hasSpace {
			sb.WriteString(b.name(space, id))
		} else {
			fmt.Fprintf(sb, "%d", id)
		}
	case wire.StringValue:
		fmt.Fprintf(sb, "%q", canonicalPathString(spec.Field, string(t)))
	case wire.BytesValue:
		sb.WriteString(base64.StdEncoding.EncodeToString(t))
	case wire.PackedValue:
		sb.WriteString("[")
		for i, id := range t {
			if i > 0 {
				sb.WriteString(",")
			}
			if hasSpace {
				sb.WriteString(b.name(space, id))
			} else {
				fmt.Fprintf(sb, "%d", id)
			}
		}
		sb.WriteString("]")
	case wire.MessageValue:
		writeMsg(sb, t.Msg, b)
	default:
		fmt.Fprintf(sb, "<%T>", v)
	}
}

// Report is the canonical parity verdict across file
// inventory, assemblies, graphs and manifest rows.
type Report struct {
	StockFiles       int
	CandidateFiles   int
	MissingStock     []string
	MissingCandidate []string
	AssemblyDiffs    []string
	GraphDiffs       []string
	ManifestDiffs    []string
	// Conflicts lists witness/bind disagreements that kept a
	// name unbound on either side (D7): canonical equality is
	// only an isomorphism verdict when bindings are consistent
	// bijections, so Equal requires zero conflicts. Entries are
	// prefixed with the side ("stock:" / "candidate:").
	Conflicts []string
}

func (r Report) TotalDiff() int {
	return len(r.MissingStock) + len(r.MissingCandidate) + len(r.AssemblyDiffs) + len(r.GraphDiffs) + len(r.ManifestDiffs)
}

// Equal is the isomorphism verdict (D7): canonical renderings
// match AND both sides' binding conflicts agree (symmetric
// conflicts leave both sides equally unbound, so the raw
// renderings still compare meaningfully; a one-sided conflict
// means the sides bound evidence differently and no
// isomorphism is claimed). Raw diff counts alone never pass.
func (r Report) Equal() bool {
	if r.TotalDiff() != 0 {
		return false
	}
	var stock, cand []string
	for _, c := range r.Conflicts {
		switch {
		case strings.HasPrefix(c, "stock: "):
			stock = append(stock, strings.TrimPrefix(c, "stock: "))
		case strings.HasPrefix(c, "candidate: "):
			cand = append(cand, strings.TrimPrefix(c, "candidate: "))
		default:
			return false
		}
	}
	sort.Strings(stock)
	sort.Strings(cand)
	if len(stock) != len(cand) {
		return false
	}
	for i := range stock {
		if stock[i] != cand[i] {
			return false
		}
	}
	return true
}

func (r Report) Summary() string {
	if r.Equal() {
		return fmt.Sprintf("equal (stock=%d candidate=%d files)", r.StockFiles, r.CandidateFiles)
	}
	var parts []string
	for _, kv := range [][2]any{
		{"missingStock", r.MissingStock}, {"missingCandidate", r.MissingCandidate},
		{"assemblies", r.AssemblyDiffs}, {"graphs", r.GraphDiffs}, {"manifest", r.ManifestDiffs},
		{"conflicts", r.Conflicts},
	} {
		items := kv[1].([]string)
		if len(items) > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d %v", kv[0], len(items), items))
		}
	}
	return fmt.Sprintf("diff (stock=%d candidate=%d files): %s", r.StockFiles, r.CandidateFiles, strings.Join(parts, "; "))
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}

type manifestDoc struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

const manifestName = "ScriptManifest.json"

// inventoryKey pairs files across sides: graphs by manifest
// display path, assemblies by OriginalScriptPath, the rest
// by name. Blob names themselves embed absolute paths (stock
// temp dirs) and must never be compared directly.
func inventoryKey(name string, files map[string][]byte, man *manifestDoc) string {
	if name == manifestName {
		return name
	}
	if strings.HasSuffix(name, ".fccb") {
		if m := decodeBlob(files[name], wire.MsgAssembly); m != nil {
			if p := m.GetString(wire.Assembly_OriginalScriptPath); p != "" {
				return "asm:" + normalizePath(p)
			}
		}
		// Library assemblies absent from the graph inventory
		// keep their file name (stable across sides when the
		// editor prefix matches; reported, not hidden).
		return "asmfile:" + name
	}
	if man != nil {
		if p, ok := man.GraphID2Path[name]; ok {
			return "graph:" + normalizePath(p)
		}
	}
	return "file:" + name
}

func loadManifest(files map[string][]byte) *manifestDoc {
	data, ok := files[manifestName]
	if !ok {
		return nil
	}
	var man manifestDoc
	if err := json.Unmarshal(data, &man); err != nil {
		return nil
	}
	return &man
}

// Compare canonically compares a stock bundle against a
// candidate bundle. ed, when non-nil, extends both binding
// tables with editor registrations. oracle, when given,
// drives class-based derived return witness binding on both
// sides (Phase 8 D2); without it, derived return IDs fall
// back to ordinal naming.
func Compare(stock, candidate map[string][]byte, ed *toolchain.EditorSnapshot, oracle ...ReturnClassOracle) Report {
	rep := Report{StockFiles: len(stock), CandidateFiles: len(candidate)}
	stockMan, candMan := loadManifest(stock), loadManifest(candidate)
	stockB, stockConf := BindingsOf(stock, ed, oracle...)
	candB, candConf := BindingsOf(candidate, ed, oracle...)
	for _, c := range stockConf {
		rep.Conflicts = append(rep.Conflicts, "stock: "+c)
	}
	for _, c := range candConf {
		rep.Conflicts = append(rep.Conflicts, "candidate: "+c)
	}

	stockInv := map[string]string{}
	for name := range stock {
		stockInv[inventoryKey(name, stock, stockMan)] = name
	}
	candInv := map[string]string{}
	for name := range candidate {
		candInv[inventoryKey(name, candidate, candMan)] = name
	}
	for key, name := range stockInv {
		if _, ok := candInv[key]; !ok {
			rep.MissingCandidate = append(rep.MissingCandidate, name)
		}
	}
	for key, name := range candInv {
		if _, ok := stockInv[key]; !ok {
			rep.MissingStock = append(rep.MissingStock, name)
		}
	}
	sort.Strings(rep.MissingStock)
	sort.Strings(rep.MissingCandidate)

	for key, sName := range stockInv {
		cName, ok := candInv[key]
		if !ok || key == manifestName {
			continue
		}
		isAsm := strings.HasSuffix(sName, ".fccb")
		kind := wire.MsgGraph
		diffs := &rep.GraphDiffs
		if isAsm {
			kind = wire.MsgAssembly
			diffs = &rep.AssemblyDiffs
		} else if key == manifestName || !strings.HasPrefix(key, "graph:") {
			continue
		}
		sm := decodeBlob(stock[sName], kind)
		cm := decodeBlob(candidate[cName], kind)
		if sm == nil || cm == nil {
			*diffs = append(*diffs, fmt.Sprintf("%s: undecodable blob (stock=%v candidate=%v)", key, sm != nil, cm != nil))
			continue
		}
		sText, cText := CanonicalMsg(sm, stockB), CanonicalMsg(cm, candB)
		if sText != cText {
			*diffs = append(*diffs, fmt.Sprintf("%s: %s", key, firstDiff(sText, cText)))
		}
	}
	sort.Strings(rep.AssemblyDiffs)
	sort.Strings(rep.GraphDiffs)

	rep.ManifestDiffs = compareManifests(stockMan, candMan, stockB, candB)
	return rep
}

func firstDiff(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	win := func(s string) string {
		lo := max(0, i-40)
		hi := min(len(s), i+40)
		return s[lo:hi]
	}
	return fmt.Sprintf("stock %q vs candidate %q (at %d)", win(a), win(b), i)
}

// Fold classes in this comparator (D7 audit): [A2 spelling]
// the path/position folding in canonicalPathString below;
// [stock-nondet] Graph.Variables order in writeMsg;
// [binding] witness renaming in BindingsOf — the isomorphism
// itself, not a fold. No fold compensates for unstamped IDs
// anymore: D3/D4 stamps removed that need.
//
// canonicalPathString folds the path-bearing string fields
// onto their normalizePath keys: OriginalScriptPath carries
// the path verbatim, Graph.ID carries it base64 encoded
// (stock absolute vs candidate display spelling), and
// FuncCaller.ID / VarDef.ID carry position strings whose
// path prefix folds the same way. VarValue.StringValue
// carries declPos position strings in caller params and
// folds identically when it looks like a path position.
// Non-path IDs (fuzz/hermetic spellings) render unchanged.
func canonicalPathString(f wire.Field, s string) string {
	switch f {
	case wire.Assembly_OriginalScriptPath, wire.FuncCaller_ID, wire.VarDef_ID, wire.VarValue_StringValue:
		// Position strings ("<path>:line:col") fold the same
		// way: normalizePath keeps the Assets/ segment onward,
		// line:col suffix included.
		if strings.Contains(s, "Assets/") || strings.Contains(s, `Assets\`) {
			return normalizePath(s)
		}
		// Blob IDs travel as base64 of the absolute path
		// (stock temp workdir vs candidate display root);
		// decode-fold them like Graph.ID (Phase 8 C4).
		if f == wire.VarValue_StringValue {
			if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
				d := string(raw)
				if strings.Contains(d, "Assets/") || strings.Contains(d, `Assets\`) {
					return normalizePath(d)
				}
			}
		}
		return s
	case wire.Graph_ID:
		if raw, err := base64.StdEncoding.DecodeString(s); err == nil {
			d := string(raw)
			if strings.Contains(d, "Assets/") || strings.Contains(d, `Assets\`) {
				return "path:" + normalizePath(d)
			}
		}
	}
	return s
}

// normalizePath folds stock's absolute -i spellings
// ("C:/.../Assets/Graph.fcg") and the candidate's display
// spellings ("./Assets/Graph.fcg") onto one key: the segment
// from the last "Assets/" onward, else the trimmed path.
func normalizePath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/Assets/"); i >= 0 {
		return p[i+1:]
	}
	p = strings.TrimPrefix(p, "./")
	return p
}

// canonicalManifest renders a manifest keyed by display path
// with every ID renamed through the side's bindings.
func canonicalManifest(man *manifestDoc, b Bindings) map[string]string {
	out := map[string]string{}
	if man == nil {
		return out
	}
	pathOf := func(id string) string {
		if p, ok := man.GraphID2Path[id]; ok {
			return normalizePath(p)
		}
		// ScriptDepend entries absent from the inventory
		// still carry blob IDs (base64 paths): fold stock's
		// absolute spelling onto the same key candidate-side.
		if raw, err := base64.StdEncoding.DecodeString(id); err == nil {
			d := string(raw)
			if strings.Contains(d, "Assets/") || strings.Contains(d, `Assets\`) {
				return normalizePath(d)
			}
		}
		return id
	}
	names := func(ids []uint64, space wire.IDSpace) []string {
		s := []string{}
		for _, id := range ids {
			s = append(s, b.name(space, id))
		}
		sort.Strings(s)
		return s
	}
	for gid, p := range man.GraphID2Path {
		p = normalizePath(p)
		row := man.ScriptDepend[gid]
		scripts := []string{}
		for _, s := range row.Scripts {
			scripts = append(scripts, pathOf(s))
		}
		sort.Strings(scripts)
		var sb strings.Builder
		fmt.Fprintf(&sb, "scripts=%v comp=%v enum=%v event=%v partial={", scripts,
			names(row.ComponentItems, wire.IDSpaceType), names(row.EnumItems, wire.IDSpaceType), names(row.EventItems, wire.IDSpaceEvent))
		for _, ownerKey := range contract.SortedKeys(row.PartialPropItems) {
			ownerID, _ := strconv.ParseUint(ownerKey, 10, 64)
			fmt.Fprintf(&sb, "%s=%v;", b.name(wire.IDSpaceType, ownerID), names(row.PartialPropItems[ownerKey], wire.IDSpaceProp))
		}
		sb.WriteString("}")
		out[p] = sb.String()
	}
	// Graph rows for ScriptDepend keys absent from the
	// inventory (assembly-only rows) key by their file stem.
	for gid, row := range man.ScriptDepend {
		if _, ok := man.GraphID2Path[gid]; ok {
			continue
		}
		out["row:"+gid] = fmt.Sprintf("comp=%v enum=%v event=%v", names(row.ComponentItems, wire.IDSpaceType), names(row.EnumItems, wire.IDSpaceType), names(row.EventItems, wire.IDSpaceEvent))
	}
	fe := []string{}
	for gid, list := range man.ForceExportScripts {
		mapped := []string{}
		for _, item := range list {
			mapped = append(mapped, pathOf(item))
		}
		sort.Strings(mapped)
		fe = append(fe, pathOf(gid)+"="+strings.Join(mapped, ","))
	}
	sort.Strings(fe)
	out["$forceExport"] = strings.Join(fe, ";")
	md := append([]string(nil), man.ModuleDepend...)
	sort.Strings(md)
	out["$moduleDepend"] = strings.Join(md, ",")
	ee := []string{}
	for k, v := range man.ElementEnumValueIDs {
		key := k
		if id, err := strconv.ParseUint(k, 10, 64); err == nil {
			key = b.name(wire.IDSpaceType, id)
		}
		ee = append(ee, key+"="+string(v))
	}
	sort.Strings(ee)
	out["$elementEnum"] = strings.Join(ee, ";")
	return out
}

func compareManifests(stock, cand *manifestDoc, stockB, candB Bindings) []string {
	sMap, cMap := canonicalManifest(stock, stockB), canonicalManifest(cand, candB)
	keys := map[string]bool{}
	for k := range sMap {
		keys[k] = true
	}
	for k := range cMap {
		keys[k] = true
	}
	diffs := []string{}
	for k := range keys {
		if sMap[k] != cMap[k] {
			diffs = append(diffs, fmt.Sprintf("%s: stock %q vs candidate %q", k, sMap[k], cMap[k]))
		}
	}
	sort.Strings(diffs)
	return diffs
}
