package parity

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/wire"
)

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
		g := wire.DecodeBlob(files[name], wire.MsgGraph)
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
		walk(wire.DecodeBlob(files[name], wire.MsgGraph))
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
		g := wire.DecodeBlob(files[e.blob], wire.MsgGraph)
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
		walk(wire.DecodeBlob(files[e.blob], wire.MsgGraph))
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
