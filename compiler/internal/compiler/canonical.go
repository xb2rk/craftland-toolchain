package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

type idSpace string

const (
	typeSpace  idSpace = "type"
	propSpace  idSpace = "owner.property"
	eventSpace idSpace = "event"
	apiSpace   idSpace = "api"
	tupleSpace idSpace = "tuple"
)

type bindings map[idSpace]map[uint64]string

func (b bindings) bind(space idSpace, id uint64, name string) error {
	if id == 0 || name == "" {
		return fmt.Errorf("invalid %s binding %d=%q", space, id, name)
	}
	if b[space] == nil {
		b[space] = map[uint64]string{}
	}
	if old, exists := b[space][id]; exists && old != name {
		return fmt.Errorf("%s %d resolves to both %q and %q", space, id, old, name)
	}
	b[space][id] = name
	return nil
}

// Read the emitted ownership edges independently of the allocator. Build the
// maps over all assemblies before canonicalizing any cross-file references.
func assemblyBindings(assemblies map[string]*wire.Msg) (bindings, error) {
	b := bindings{}
	props := map[uint64]string{}
	for _, asm := range assemblies {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		for _, ty := range wire.MsgList(tree, wire.TypeTreeFieldTypeMap) {
			id, _ := wire.MsgVar(ty, wire.UgcTypeFieldID)
			name := wire.MsgStr(ty, wire.UgcTypeFieldName)
			if name != "" {
				if err := b.bind(typeSpace, id, name); err != nil {
					return nil, err
				}
				if declare, _ := wire.MsgVar(ty, 1); declare == assemblyTupleDeclare {
					if err := b.bind(tupleSpace, id, name); err != nil {
						return nil, err
					}
				}
			}
		}
		for _, p := range wire.MsgList(tree, wire.TypeTreeFieldCmpProps) {
			id, _ := wire.MsgVar(p, wire.TypePropFieldID)
			name := wire.MsgStr(p, wire.TypePropFieldName)
			if old, ok := props[id]; id == 0 || name == "" || (ok && old != name) {
				return nil, fmt.Errorf("invalid property definition %d=%q", id, name)
			}
			props[id] = name
		}
		for _, m := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			id, _ := wire.MsgVar(m, wire.CustomEventFieldID)
			if err := b.bind(eventSpace, id, wire.MsgStr(m, wire.CustomEventFieldName)); err != nil {
				return nil, err
			}
		}
		for _, m := range wire.MsgList(asm, 4) {
			id, _ := wire.MsgVar(m, 2)
			if err := b.bind(apiSpace, id, wire.MsgStr(m, 3)); err != nil {
				return nil, err
			}
		}
	}
	for path, asm := range assemblies {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		if err := bindAssemblyAliasNodes(b, tree); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, c := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
			ownerID, _ := wire.MsgVar(c, wire.TypeCompFieldID)
			owner := b[typeSpace][ownerID]
			for _, propID := range wire.MsgPacked(c, wire.TypeCompFieldProps) {
				if owner == "" || props[propID] == "" {
					return nil, fmt.Errorf("%s: unresolved owner/property edge %d/%d", path, ownerID, propID)
				}
				if err := b.bind(propSpace, propID, owner+"."+props[propID]); err != nil {
					return nil, err
				}
			}
		}
	}
	for id := range props {
		if b[propSpace][id] == "" {
			return nil, fmt.Errorf("property %d has no owner", id)
		}
	}
	for space, ids := range b {
		if space == eventSpace {
			// Identical header event declarations in separate files get
			// distinct stock IDs; canonical identity is the event name.
			continue
		}
		seen := map[string]uint64{}
		for id, name := range ids {
			if old, ok := seen[name]; ok && old != id {
				return nil, fmt.Errorf("ambiguous declaration %q: %d and %d", name, old, id)
			}
			seen[name] = id
		}
	}
	return b, nil
}

func bindAssemblyAliasNodes(ids bindings, tree *wire.Msg) error {
	types := wire.MsgList(tree, wire.TypeTreeFieldTypeMap)
	unnamed := map[uint64]*wire.Msg{}
	var roots []*wire.Msg
	for _, typ := range types {
		if declare, _ := wire.MsgVar(typ, wire.UgcTypeFieldDeclare); declare != 4 {
			continue
		}
		if wire.MsgStr(typ, wire.UgcTypeFieldName) != "" {
			roots = append(roots, typ)
		} else if id, _ := wire.MsgVar(typ, wire.UgcTypeFieldID); id != 0 {
			unnamed[id] = typ
		}
	}
	slices.SortFunc(roots, func(a, b *wire.Msg) int {
		return strings.Compare(wire.MsgStr(a, wire.UgcTypeFieldName), wire.MsgStr(b, wire.UgcTypeFieldName))
	})
	var visit func(*wire.Msg, string) error
	visit = func(typ *wire.Msg, name string) error {
		for _, field := range []int{wire.UgcTypeFieldBaseTypeIDs, wire.UgcTypeFieldAcceptTypeIDs} {
			for i, id := range wire.MsgPacked(typ, field) {
				child := unnamed[id]
				if child == nil || ids[typeSpace][id] != "" {
					continue
				}
				childName := fmt.Sprintf("alias:%s/%d/%d", name, field, i)
				if err := ids.bind(typeSpace, id, childName); err != nil {
					return err
				}
				if err := visit(child, childName); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root, wire.MsgStr(root, wire.UgcTypeFieldName)); err != nil {
			return err
		}
	}
	return nil
}

type fieldKey struct {
	schema string
	field  int
}

// idFields is generated from compwire.IDFieldSpaces (single source
// beside Schemas); TestCanonicalIDFieldsCoverSchema fails on drift.
var idFields = buildIDFields()

func buildIDFields() map[fieldKey]idSpace {
	out := make(map[fieldKey]idSpace, 24)
	for schema, fields := range wire.IDFieldSpaces {
		for num, space := range fields {
			out[fieldKey{schema, num}] = idSpace(space)
		}
	}
	return out
}

// Only collections whose order is immaterial in the stock contract.
var unordered = map[fieldKey]bool{
	{"Assembly", wire.AssemblyFieldCustomEnumData}: true, {"Assembly", wire.AssemblyFieldCustomEventData}: true, {"Assembly", wire.AssemblyFieldCustomAPIData}: true,
	{"TypeTree", wire.TypeTreeFieldTypeMap}: true, {"TypeTree", wire.TypeTreeFieldCmpProps}: true, {"TypeTree", wire.TypeTreeFieldComponents}: true, {"TypeComp", wire.TypeCompFieldProps}: true,
	{"Graph", wire.GraphFieldVariables}: true, {"Graph", wire.GraphFieldFunctions}: true,
}

// Stock serializes distinct event rules in varying order with identical
// source and an identical EditorGen snapshot. Preserve the order if any
// event ID is repeated or the rule key cannot be validated.
func distinctEventRules(values []any) bool {
	seen := map[uint64]bool{}
	for _, item := range values {
		rule, ok := item.(*wire.Msg)
		if !ok {
			return false
		}
		event, present := wire.MsgVar(rule, wire.RuleFieldEventType)
		if !present || event == 0 || seen[event] {
			return false
		}
		seen[event] = true
	}
	return true
}

type operandRole struct {
	Space    string
	Position int
}

func builtinOperandRoles(bs *loader.BuiltinSymbol, roles map[string]operandRole) (map[uint64]operandRole, error) {
	res := map[uint64]operandRole{}
	found := map[string]bool{}
	for _, apis := range bs.APIsByFile {
		for name, id := range apis {
			if role, ok := roles[name]; ok {
				if (role.Space != "prop" && role.Space != "event") || role.Position < 0 {
					return nil, fmt.Errorf("unsupported operand role for %s", name)
				}
				if old, found := res[id]; found && old != role {
					return nil, fmt.Errorf("conflicting operand roles for API %d", id)
				}
				res[id] = role
				found[name] = true
			}
		}
	}
	for name := range roles {
		if !found[name] {
			return nil, fmt.Errorf("builtin mirror missing API role %q", name)
		}
	}
	return res, nil
}

type canonicalizer struct {
	ids          bindings
	roles        map[uint64]operandRole
	typeOperands map[*wire.Msg]bool
	// Nil for pure structural unit checks. The corpus uses this to require
	// explicit evidence for every generation-sensitive operand encountered.
	unproven map[string]bool
}

func (c canonicalizer) ref(space idSpace, id uint64) any {
	if name, ok := c.ids[space][id]; ok {
		return []string{string(space), name}
	}
	// Unknown IDs remain numeric. Never discard them by range or token text.
	return id
}

func (c canonicalizer) key(m *wire.Msg, schema string, inherited idSpace) (json.RawMessage, error) {
	if m == nil {
		return json.RawMessage("null"), nil
	}
	fields := map[int][]json.RawMessage{}
	op, _ := wire.MsgVar(m, wire.FuncCallerFieldType)
	for field, values := range m.V {
		k := fieldKey{schema, field}
		if schema == "Graph" && field == wire.GraphFieldID {
			// The caller validates graph identity against the manifest/path.
			continue
		}
		space := idFields[k]
		if schema == "VarValue" && field == wire.VarValueFieldInt64Value {
			space = inherited
			if c.typeOperands[m] {
				space = typeSpace
			}
		}
		for slot, value := range values {
			var encoded json.RawMessage
			var err error
			switch v := value.(type) {
			case *wire.Msg:
				next := inherited
				if schema == "FuncCaller" {
					next = ""
					if op == opDefLocalVar && field == wire.FuncCallerFieldParams && slot == 2 {
						// Third DefLocalVar parameter is the local's storage type ID.
						next = typeSpace
					} else if role, ok := c.roles[op]; ok && field == wire.FuncCallerFieldParams && role.Position == slot {
						next = eventSpace
						if role.Space == "prop" {
							next = propSpace
						}
					}
				}
				encoded, err = c.key(v, wire.Schemas[schema][field].Sub, next)
			case uint64:
				if schema == "VarValue" && field == wire.VarValueFieldInt64Value && (inherited == eventSpace || inherited == propSpace) && v != 0 && c.ids[inherited][v] == "" && c.unproven != nil {
					c.unproven[fmt.Sprintf("%s:%d", inherited, v)] = true
				}
				encoded, err = json.Marshal(c.ref(space, v))
			case []uint64:
				for _, id := range v {
					el, err := json.Marshal(c.ref(space, id))
					if err != nil {
						return nil, err
					}
					fields[field] = append(fields[field], el)
				}
				continue
			default:
				encoded, err = json.Marshal(value)
			}
			if err != nil {
				return nil, err
			}
			fields[field] = append(fields[field], encoded)
		}
		unorderedField := unordered[k]
		if schema == "TypeComp" && field == wire.TypeCompFieldProps {
			owner, _ := wire.MsgVar(m, wire.TypeCompFieldID)
			unorderedField = c.ids[tupleSpace][owner] == ""
		}
		if unorderedField || (schema == "Graph" && field == wire.GraphFieldRules && distinctEventRules(values)) {
			slices.SortFunc(fields[field], func(a, b json.RawMessage) int { return bytes.Compare(a, b) })
		}
	}
	return json.Marshal(struct {
		Fields  map[int][]json.RawMessage
		Unknown []byte
	}{fields, wire.EncodeFields(m.U)})
}

func sourcePath(path string) string {
	return strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./")
}

// The research encoder is intentionally permissive. Check the IR lowering
// output before handing it bytes so a typed nil or wrong field type cannot
// become a zero-valued operand or crash the entire corpus.
func encodeCandidate(m *wire.Msg, schema string) ([]byte, error) {
	if err := validateCandidate(m, schema); err != nil {
		return nil, err
	}
	return wire.EncodeMsg(m, schema), nil
}

func validateCandidate(m *wire.Msg, schema string) error {
	if m == nil {
		return fmt.Errorf("missing %s message", schema)
	}
	for field, values := range m.V {
		spec, known := wire.Schemas[schema][field]
		if !known {
			return fmt.Errorf("unknown %s field %d", schema, field)
		}
		for _, v := range values {
			var valid bool
			switch spec.Kind {
			case wire.KVar:
				_, valid = v.(uint64)
			case wire.KStr:
				_, valid = v.(string)
			case wire.KPacked:
				_, valid = v.([]uint64)
			case wire.KOpaque:
				_, valid = v.([]byte)
			case wire.KFixed:
				b, ok := v.([]byte)
				valid = ok && len(b) == 4
			case wire.KMsg:
				if child, ok := v.(*wire.Msg); ok {
					if err := validateCandidate(child, spec.Sub); err != nil {
						return fmt.Errorf("%s.%s: %w", schema, spec.Name, err)
					}
					valid = true
				}
			}
			if !valid {
				return fmt.Errorf("invalid %s.%s value (%T)", schema, spec.Name, v)
			}
		}
	}
	return nil
}
