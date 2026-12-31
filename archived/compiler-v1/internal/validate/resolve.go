package validate

// Symbol resolution, ownership and wire decoding helpers.

import (
	"fmt"
	"strings"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
)

func walkCallers(m *compwire.Msg, schema string, visit func(*compwire.Msg) error) error {
	if m == nil {
		return nil
	}
	if schema == "FuncCaller" {
		if err := visit(m); err != nil {
			return err
		}
	}
	for field, values := range m.V {
		spec := compwire.Schemas[schema][field]
		for _, value := range values {
			if sub, ok := value.(*compwire.Msg); ok {
				if err := walkCallers(sub, spec.Sub, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resolvesType(types, components map[uint64]string, id uint64) bool {
	return types[id] != "" || components[id] != ""
}

func validateAliases(aliases map[uint64]*compwire.Msg, types, enums map[uint64]string, ctx *generation.Context) error {
	visited, active := map[uint64]bool{}, map[uint64]bool{}
	var visit func(uint64) error
	visit = func(id uint64) error {
		if active[id] {
			return fmt.Errorf("validate: cyclic alias %d", id)
		}
		if visited[id] {
			return nil
		}
		active[id] = true
		alias := aliases[id]
		base := compwire.MsgPacked(alias, compwire.UgcTypeFieldBaseTypeIDs)
		accept := compwire.MsgPacked(alias, compwire.UgcTypeFieldAcceptTypeIDs)
		if (len(base) == 0) == (len(accept) == 0) {
			return fmt.Errorf("validate: invalid alias relation %d", id)
		}
		refs := base
		if len(refs) == 0 {
			refs = accept
		}
		for _, ref := range refs {
			if aliases[ref] != nil {
				if err := visit(ref); err != nil {
					return err
				}
			} else if ref != 0 && types[ref] == "" && !ctxScalar(ctx, ref) && !resolvesEnum(enums, types, ref, ctx) {
				return fmt.Errorf("validate: alias %d references unknown type %d", id, ref)
			}
		}
		delete(active, id)
		visited[id] = true
		return nil
	}
	for id, alias := range aliases {
		if compwire.MsgStr(alias, compwire.UgcTypeFieldName) != "" {
			if err := visit(id); err != nil {
				return err
			}
		}
	}
	if len(visited) != len(aliases) {
		return fmt.Errorf("validate: unreferenced anonymous alias")
	}
	return nil
}

func ctxScalar(ctx *generation.Context, id uint64) bool {
	if ctx == nil {
		return false
	}
	return ctx.ScalarNames()[id] != "" || len(ctx.Registry.TypeAliases[id]) > 0
}

func resolvesEnum(enums, types map[uint64]string, id uint64, ctx *generation.Context) bool {
	if enums[id] != "" {
		return true
	}
	if ctx != nil {
		if _, ok := ctx.Registry.Enums[id]; ok {
			return true
		}
	}
	return false
}

func resolvesEvent(events map[uint64]string, id uint64, ctx *generation.Context) bool {
	if id == 0 || id == ^uint64(0) || id == ^uint64(1) {
		return true
	}
	if events[id] != "" {
		return true
	}
	if ctx != nil {
		return ctx.StableOperand("event", id)
	}
	return false
}

func propertyOwnedBy(owner, id uint64, types, components map[uint64]string, propNames map[uint64]string, propOwners map[uint64]uint64, partial generation.PartialFields, ctx *generation.Context) bool {
	if pidOwner, ok := propOwners[id]; ok {
		if pidOwner == owner {
			return true
		}
		// EditorGen partial fields carry the canonical component owner.
		if field, ok := partial[id]; ok && field.Owner == owner {
			return true
		}
	}
	if field, ok := partial[id]; ok {
		if field.Owner != owner {
			// Owner aliases are only accepted when both sides resolve.
			if ctx == nil || !ctx.OwnerMatches(owner, field.Component) || !ctx.OwnerMatches(owner, componentName(types, components, field.Owner)) {
				return false
			}
		}
		return ctx == nil || field.Component == "" || componentName(types, components, owner) == field.Component || ctx.OwnerMatches(owner, field.Component)
	}
	if pname := propNames[id]; pname != "" {
		dot := strings.IndexByte(pname, '.')
		if dot > 0 && componentName(types, components, owner) == pname[:dot] {
			return true
		}
	}
	if ctx != nil {
		for _, p := range ctx.Registry.Properties[int64(id)] {
			dot := strings.LastIndexByte(p, '.')
			if dot > 0 && ctx.OwnerMatches(owner, p[:dot]) {
				return true
			}
		}
	}
	return false
}

func componentName(types, components map[uint64]string, id uint64) string {
	if name := components[id]; name != "" {
		return name
	}
	return types[id]
}

func decodeBlob(data []byte, schema string) (*compwire.Msg, error) {
	var wrapped bool
	for _, f := range compwire.ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		return nil, fmt.Errorf("missing UGC blob envelope")
	}
	inner := compwire.UnwrapBlob(data)
	if len(inner) == 0 {
		return nil, fmt.Errorf("empty %s payload", schema)
	}
	m := compwire.DecodeMsg(inner, schema)
	if m == nil {
		return nil, fmt.Errorf("unreadable %s payload", schema)
	}
	return m, nil
}

func checkUnknown(m *compwire.Msg, schema string) error {
	if m == nil {
		return nil
	}
	if len(m.U) != 0 {
		return fmt.Errorf("unknown %s field(s)", schema)
	}
	for field, values := range m.V {
		spec := compwire.Schemas[schema][field]
		for _, v := range values {
			if sub, ok := v.(*compwire.Msg); ok {
				if err := checkUnknown(sub, spec.Sub); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
