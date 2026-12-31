package validate

// Symbol-table resolution predicates shared by the checks
// in validate.go/graph.go (Phase 8R Inc10 split of the old
// resolve.go; tables in tables.go, loading in load.go,
// wire walking in wirewalk.go).

import (
	"strings"

	"craftland/compiler/internal/dialect"
)

// packedIDs converts wire varints to typed IDs at the decode
// edge (the one conversion validate performs on wire values).
func packedIDs(raw []uint64) []dialect.ID {
	out := make([]dialect.ID, len(raw))
	for i, v := range raw {
		out[i] = dialect.IDFromUint64(v)
	}
	return out
}

func (t *symbolTables) resolvesType(id dialect.ID) bool {
	return t.types[id] != "" || t.components[id] != ""
}

func (t *symbolTables) resolvesEnum(id dialect.ID) bool {
	return t.enums[id] != "" || t.editorEnums[id]
}

// resolvesEvent: sentinels (unset 0, return sentinels via the
// named predicate, negative stock IDs) always resolve; otherwise
// the event must be declared in an assembly or by the editor
// snapshot (V1 StableOperand).
func (t *symbolTables) resolvesEvent(id dialect.ID) bool {
	if id == 0 || id.IsReturnSentinel() || id < 0 {
		return true
	}
	return t.events[id] != "" || t.editorEvents[id]
}

// resolvesTypeLike admits type, enum, alias (already in types)
// and scalar pin IDs — signature positions (V1 gm maps).
func (t *symbolTables) resolvesTypeLike(id dialect.ID) bool {
	return t.resolvesType(id) || t.resolvesEnum(id) || t.scalarPins[id] || t.derived[id]
}

// callerKindCodes is the pinned opcode code set stamped on
// FuncCaller.Type for intrinsic callers (dialect opcodeTable
// is the single owner of the codes).
var callerKindCodes = func() map[dialect.ID]bool {
	out := map[dialect.ID]bool{}
	for _, op := range dialect.AllOpcodes() {
		if code, ok := op.Code(); ok {
			out[dialect.IDFromUint64(code)] = true
		}
	}
	return out
}()

// resolvesCallerType reports whether a FuncCaller.Type value
// is legitimate: a harvested API ID, a pinned opcode code
// (caller-kind tags 55/56/1011-1015 et al. in V1's table), or
// a declared type ID (named func-point types). Declared
// funcs/functions carrying an allocated type slot are
// covered by the declared-type arm via resolvesTypeLike.
func (t *symbolTables) resolvesCallerType(id dialect.ID) bool {
	if callerKindCodes[id] {
		return true
	}
	if _, ok := t.apis[id]; ok {
		return true
	}
	if _, ok := t.editorEvents[id]; ok {
		return true
	}
	return t.resolvesTypeLike(id)
}

func (t *symbolTables) componentName(id dialect.ID) string {
	if name := t.components[id]; name != "" {
		return name
	}
	return t.types[id]
}

// propertyOwnedBy: direct assembly ownership, editor partial
// ownership (by owner ID or component name), or the dotted
// "Component.member" prop-name convention.
func (t *symbolTables) propertyOwnedBy(owner, id dialect.ID) bool {
	if pidOwner, ok := t.propOwners[id]; ok && pidOwner == owner {
		return true
	}
	if p, ok := t.editorProps[id]; ok {
		if p.OwnerID == owner {
			return true
		}
		if p.Component != "" && t.componentName(owner) == p.Component {
			return true
		}
		return false
	}
	if pname := t.propNames[id]; pname != "" {
		if dot := strings.IndexByte(pname, '.'); dot > 0 && t.componentName(owner) == pname[:dot] {
			return true
		}
	}
	return false
}
