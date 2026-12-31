package parity

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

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
// Bindings maps one ID space to id -> canonical name.
type Bindings map[wire.IDSpace]map[uint64]string

// binder accumulates one side's bindings plus the witness
// conflicts that kept names unbound (D7): a binding table is
// only a valid alpha-renaming when it is consistent, so
// conflicts are surfaced on Report instead of silently
// rendering raw IDs. The sink is nil-safe (discard mode).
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
	return bindingsOf(decodeBundle(files), ed, oracle...)
}

// bindingsOf derives bindings from an already-decoded bundle
// (Phase 10 tour T11: decode-once — binder, witnesses and the
// comparator share one decode of each blob per side).
func bindingsOf(db decodedBundle, ed *toolchain.EditorSnapshot, oracle ...ReturnClassOracle) (Bindings, []string) {
	var conflicts []string
	bb := &binder{b: Bindings{}, conflicts: &conflicts}
	for _, pin := range dialect.Pins() {
		bb.bind(wire.IDSpaceType, pin.ID, pin.Name)
	}
	generics := map[uint64]genericEnt{}
	for _, name := range db.sortedAssemblyNames() {
		m := db.assemblies[name]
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
				tname = wire.GenericDeclarationName(ty)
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
	bindReceiverWitness(db, bb)
	var oc ReturnClassOracle
	if len(oracle) > 0 {
		oc = oracle[0]
	}
	bindDerivedReturnIDs(db, bb, oc)
	bindEventWitness(db, bb)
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
