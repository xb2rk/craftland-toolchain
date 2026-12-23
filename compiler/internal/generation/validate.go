package generation

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/pathutil"
)

// EditorDeclarations are IDs paired against the input EditorGen library.
// They can appear in output without an accompanying assembly.
type EditorDeclarations struct {
	Components map[uint64]string
	Enums      map[uint64]string
	Events     map[uint64]string
	Properties PartialFields
	// Graphs maps external EditorGen graph registration IDs to their
	// declared field registration IDs.
	Graphs map[string]map[string]bool
}

// Partial fields on built-in components are declared in EditorGenLib.
// Bare names such as Arg0 are not unique, so the component is kept.
type PartialField struct {
	Owner           uint64
	Component, Name string
}
type PartialFields map[uint64]PartialField

func ReadPartialFields(dir string) PartialFields {
	return ParsePartialFields(pathutil.ReadFileBytes(filepath.Join(dir, EditorGenSymbolName)))
}

func ParsePartialFields(data []byte) PartialFields {
	var doc struct {
		FileSpaces []struct {
			Path   string
			Symbol struct {
				Components []struct {
					ID    uint64
					Name  string
					Props []struct {
						ID   uint64
						Name string
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	fields := PartialFields{}
	owners := map[uint64]bool{}
	names := map[string]bool{}
	for _, file := range doc.FileSpaces {
		for _, c := range file.Symbol.Components {
			if owners[c.ID] || names[c.Name] {
				return nil
			}
			owners[c.ID], names[c.Name] = true, true
			seen := map[string]bool{}
			for _, p := range c.Props {
				if _, dup := fields[p.ID]; dup || seen[p.Name] || p.Name == "" || c.Name == "" {
					return nil
				}
				seen[p.Name] = true
				if file.Path != "EditorGenLib.fcc" {
					return nil
				}
				fields[p.ID] = PartialField{c.ID, c.Name, p.Name}
			}
		}
	}
	return fields
}

// callerKindTag reports whether id is a fixed FuncCaller.Type the
// compiler stamps on project calls (func-point variable, global/
// entity and local invoke forms). Values come from the pinned
// profile's opcode table (descriptor-fed at load), never literals.
func (ctx *Context) callerKindTag(id uint64) bool {
	if ctx == nil {
		return false
	}
	for _, name := range []string{
		"InvokeFunctionValue", "StartFunctionValue",
		"InvokeGraphFunc", "StartGraphFunc",
		"InvokeLocalFunc", "InvokeLocalFuncAsync",
	} {
		if v, ok := ctx.Profile.Opcodes[name]; ok && v == id {
			return true
		}
	}
	return false
}

// ValidateGraphSignatures resolves every signature-space reference in a
// graph. Call-site Type fields must be a registry API ID, a caller-kind
// tag, or a named func-point type; return/parameter types must resolve
// by name (sentinels ^uint64(1)/^uint64(0) are the compiler's void/none
// encodings). Declared functions skip the Type check: anonymous func-point
// types have no name to resolve and are covered by the remap plan.
func ValidateGraphSignatures(data []byte, types GenMaps, ctx *Context) error {
	return validateGraphSignatures(compwire.DecodeMsg(compwire.UnwrapBlob(data), "Graph"), types, ctx)
}

func validateGraphSignatures(g *compwire.Msg, types GenMaps, ctx *Context) error {
	if ctx == nil {
		return nil
	}
	if g == nil {
		return fmt.Errorf("unreadable graph")
	}
	resolveType := func(id uint64) bool {
		if id == ^uint64(1) || id == ^uint64(0) {
			return true
		}
		if types.TypeByID[id] != "" || ctx.ScalarNames()[id] != "" {
			return true
		}
		// Aliased builtin types are deleted from the single-name table
		// at harvest but remain legitimate references via TypeAliases.
		if len(ctx.Registry.TypeAliases[id]) > 0 {
			return true
		}
		// Enum types resolve through the candidate assemblies or the
		// registry enum table. Harvest blanks the name on alias conflicts
		// (e.g. SoundEffectType/SoundEffects share ID 31), so map
		// presence, not a non-empty name, is the resolution.
		if _, ok := types.EnumByTID[id]; ok {
			return true
		}
		if _, ok := ctx.Registry.Enums[id]; ok {
			return true
		}
		return !ctx.ReservedID(id)
	}
	check := func(f *compwire.Msg, declared bool) error {
		if !declared {
			if id, ok := compwire.MsgVar(f, funcCallerFieldType); ok && !ctx.Registry.APIIDs[id] && !ctx.callerKindTag(id) && types.TypeByID[id] == "" {
				return fmt.Errorf("unresolved caller type %d (%s)", id, compwire.MsgStr(f, funcCallerFieldName))
			}
		}
		if id, ok := compwire.MsgVar(f, funcCallerFieldReturnType); ok && !resolveType(id) {
			return fmt.Errorf("unresolved return type %d (%s)", id, compwire.MsgStr(f, funcCallerFieldName))
		}
		for _, id := range msgPacked(f, funcCallerFieldParamTypes) {
			if !resolveType(id) {
				return fmt.Errorf("unresolved param type %d (%s)", id, compwire.MsgStr(f, funcCallerFieldName))
			}
		}
		for _, d := range compwire.MsgList(f, funcCallerFieldDefParamInfos) {
			if id, ok := compwire.MsgVar(d, funcDefParamFieldType); ok && !resolveType(id) {
				return fmt.Errorf("unresolved defparam type %d (%s)", id, compwire.MsgStr(f, funcCallerFieldName))
			}
			if id, ok := compwire.MsgVar(d, funcDefParamFieldOutType); ok && !resolveType(id) {
				return fmt.Errorf("unresolved defparam out type %d (%s)", id, compwire.MsgStr(f, funcCallerFieldName))
			}
		}
		return nil
	}
	for _, fn := range compwire.MsgList(g, graphFieldFunctions) {
		if err := WalkFuncTree(fn, true, check); err != nil {
			return err
		}
	}
	for _, r := range compwire.MsgList(g, graphFieldRules) {
		if err := WalkFuncTree(compwire.MsgFirst(r, ruleFieldCallerData), false, check); err != nil {
			return err
		}
	}
	return nil
}
