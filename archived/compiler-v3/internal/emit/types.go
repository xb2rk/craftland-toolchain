package emit

import (
	"path"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

// typeNameOf reduces a TypeRef to its spelling for mirror lookups:
// generic family wins, then the recorded name, then the carrier
// name from the dialect spec table. No literal name switches.
func typeNameOf(t ir.TypeRef) string {
	if t.Family != ast.FamilyNone {
		return t.Family.String()
	}
	if t.Name != "" {
		return t.Name
	}
	return dialect.CarrierOf(t.Carrier).Name
}

// carrierOf returns the typed carrier of t, recovering it from the
// spelling at this emit boundary when the tag is absent.
func carrierOf(t ir.TypeRef) dialect.BuiltinType {
	if t.Carrier != dialect.BuiltinUnknown {
		return t.Carrier
	}
	if bt, ok := dialect.BuiltinByName(t.Name); ok {
		return bt
	}
	return dialect.BuiltinUnknown
}

func typePresent(t ir.TypeRef) bool {
	return t.Name != "" || t.Carrier != dialect.BuiltinUnknown || t.Family != ast.FamilyNone || t.HasSymbol
}

func (b *builder) graphIDFor(module, graph string) string {
	if b.gen != nil && b.gen.Editor != nil && graph != "" {
		if id, ok := b.gen.Editor.GraphRegistrationID(module, graph); ok {
			return id
		}
	}
	return b.graphID(module)
}

// graphFieldOperand returns the stock field operand for a graph
// field: editor field registration ID when available, else the
// declaration position string.
func (b *builder) graphFieldOperand(ref sema.Ref, field string) string {
	if b.gen != nil && b.gen.Editor != nil {
		if id, ok := b.gen.Editor.GraphFieldID(ref.Module, ref.Graph, field); ok {
			return id
		}
	}
	return posString(ref.Span)
}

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

// allocPropIDFor resolves an allocated property by identity when
// the Ref carries a module, falling back to the bare-name slot only
// for refs without module identity (legacy/hand-built IR).
func (b *builder) allocPropIDFor(ref sema.Ref, member string) (uint64, bool) {
	if ref.Module != "" && b.alloc != nil {
		if id, ok := b.alloc.PropIDFor(ref.Module, ref.Component, member); ok {
			return id, true
		}
	}
	return b.allocPropID(ref.Component, member)
}

func (b *builder) allocEventID(name string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	return b.alloc.EventID("", name)
}

// allocEventIDFor resolves an allocated event by exact identity.
func (b *builder) allocEventIDFor(module, name string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	return b.alloc.EventIDFor(module, name)
}

// indexLookups builds the one-time unique-name indexes for events
// and properties from editor + mirror tables. Ambiguous names
// (same name, different IDs) are dropped fail-closed, matching the
// previous per-call scans without their O(files) cost per lookup.
func (b *builder) indexLookups() {
	if b.eventIDs == nil {
		b.eventIDs = map[string]uint64{}
	}
	if b.propIDs == nil {
		b.propIDs = map[string]uint64{}
	}
	eventBad := map[string]bool{}
	propBad := map[string]bool{}
	addEvent := func(name string, id uint64) {
		if name == "" || id == 0 || eventBad[name] {
			return
		}
		if prev, ok := b.eventIDs[name]; ok && prev != id {
			delete(b.eventIDs, name)
			eventBad[name] = true
			return
		}
		b.eventIDs[name] = id
	}
	addProp := func(comp, member string, id uint64) {
		if comp == "" || member == "" || id == 0 {
			return
		}
		keys := []string{comp}
		if base := baseComponentName(comp); base != comp {
			keys = append(keys, base)
		}
		for _, key := range keys {
			k := key + "\x00" + member
			if propBad[k] {
				continue
			}
			if prev, ok := b.propIDs[k]; ok && prev != id {
				delete(b.propIDs, k)
				propBad[k] = true
				continue
			}
			b.propIDs[k] = id
		}
	}
	if b.gen == nil {
		return
	}
	if snap := b.gen.Editor; snap != nil {
		for _, site := range contract.SortedKeys(snap.Events) {
			_, name, _ := strings.Cut(site, "\x00")
			addEvent(name, snap.Events[site].ID)
		}
		for _, comp := range contract.SortedKeys(snap.PropsByComponent) {
			for _, member := range contract.SortedKeys(snap.PropsByComponent[comp]) {
				addProp(comp, member, snap.PropsByComponent[comp][member])
			}
		}
	}
	if m := b.gen.Mirror; m != nil {
		for _, file := range contract.SortedKeys(m.EventsByFile) {
			for _, name := range contract.SortedKeys(m.EventsByFile[file]) {
				addEvent(name, uint64(m.EventsByFile[file][name]))
			}
		}
		for _, file := range contract.SortedKeys(m.ComponentsByFile) {
			for _, compName := range contract.SortedKeys(m.ComponentsByFile[file]) {
				c := m.ComponentsByFile[file][compName]
				for _, p := range c.Props {
					if p.ID != 0 {
						addProp(c.Name, p.Name, uint64(p.ID))
					}
				}
			}
		}
	}
}

func baseComponentName(comp string) string {
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		return comp[i+1:]
	}
	return comp
}

// eventIDFor resolves an event wire ID by name from the prebuilt
// unique-name index, then the allocator. Used only for event-rule
// declarations whose IDs sema did not bake into IR.
func (b *builder) eventIDFor(name string) (uint64, bool) {
	if name == "" {
		return 0, false
	}
	if id, ok := b.eventIDs[name]; ok {
		return id, true
	}
	return b.allocEventID(name)
}

// propertyID resolves a component property wire ID from the
// prebuilt unique-name index (editor + mirror); ambiguous names
// fail closed.
func (b *builder) propertyID(comp, member string) (uint64, bool) {
	if comp == "" {
		return 0, false
	}
	found := map[uint64]bool{}
	if id, ok := b.propIDs[comp+"\x00"+member]; ok {
		found[id] = true
	}
	if base := baseComponentName(comp); base != comp {
		if id, ok := b.propIDs[base+"\x00"+member]; ok {
			found[id] = true
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

// zeroValue is the carrier zero for a resolved type (V1
// carrier.Table.ZeroWire semantics over the spec row).
func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	return zeroScalar(carrierOf(t))
}
