package generation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/pathutil"
)

var manifestIDRoles = []struct{ field, space string }{
	{"ComponentItems", "component"}, {"EnumItems", "enum"}, {"EventItems", "event"},
}

func manifestID(v any) (uint64, bool) {
	n, ok := v.(float64)
	return uint64(n), ok && n >= 0 && n <= 1<<53-1 && n == float64(uint64(n))
}

// Validate every graph row including those inherited from the destination.
// Anonymous compiler types have no assembly declaration. Their numbered
// fields are covered by the remap plan and byte provenance.
func ValidateGenerationBindings(dir, editorGen string, ctx *Context) error {
	return ValidateGenerationBindingsWithEditor(dir, editorGen, ctx, EditorDeclarations{})
}

// EditorDeclarations are IDs paired against the input EditorGen library.
// They can appear in the output without an accompanying assembly.
type EditorDeclarations struct {
	Components map[uint64]string
	Enums      map[uint64]string
	Events     map[uint64]string
	Properties PartialFields
	// Graphs maps external EditorGen graph registration IDs to their
	// declared field registration IDs. These graph IDs are not part of the
	// project inventory and are referenced through GetGlobalEntity.
	Graphs map[string]map[string]bool
}

// ValidateGenerationBindingsWithEditor validates a full emitted generation
// using the declarations already paired by its frontend.
func ValidateGenerationBindingsWithEditor(dir, editorGen string, ctx *Context, editor EditorDeclarations) error {
	manifest, err := LoadManifestTyped(filepath.Join(dir, ScriptManifestName))
	if err != nil {
		return err
	}
	paths, deps := manifest.GraphID2Path, manifest.ScriptDepend
	if len(paths) == 0 || deps == nil {
		return fmt.Errorf("missing graph inventory")
	}
	types := BuildGenMaps(dir)
	events, props := EventIndexByID(dir), PropNameIndex(dir)
	keys, partial := ResourceKeyIDs(editorGen), ReadPartialFields(editorGen)
	if err := editor.addTo(types, events, props, partial); err != nil {
		return err
	}
	types = WithResourceEnums(types, keys)
	seen := make(map[string]bool, len(paths))
	for gid, rel := range paths {
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid || !strings.HasSuffix(rel, ".fcg") || seen[rel] {
			return fmt.Errorf("invalid graph binding %q", rel)
		}
		seen[rel] = true
		if path := BlobSourcePath(gid); strings.TrimPrefix(path, "./") != strings.TrimPrefix(rel, "./") {
			return fmt.Errorf("%s: graph ID does not bind to source path", rel)
		}
		data, err := os.ReadFile(filepath.Join(dir, gid))
		if err != nil || len(data) == 0 {
			return fmt.Errorf("%s: missing graph", rel)
		}
		entry := deps[gid]
		if entry == nil {
			// LoadManifestTyped converts a non-object row to a nil entry
			// (key preserved); consult Raw to keep the legacy fail-closed
			// invalid-row verdict for such rows (absent/JSON-null rows stay
			// a nil entry, exactly as before).
			if raw := ManifestSD(manifest.Raw)[gid]; raw != nil {
				if _, isMap := raw.(map[string]any); !isMap {
					return fmt.Errorf("%s: invalid dependency row", rel)
				}
			}
		}
		if err := ValidateDependencyRow(entry, paths, dir, types, events, keys, props, partial, ctx); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		graph := compwire.DecodeMsg(compwire.UnwrapBlob(data), "Graph")
		if err := validateGraphEvents(graph, events, ctx); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := validateGraphSignatures(graph, types, ctx); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if HasPropertyCall(ctx, data) {
			if err := validateBindings(ctx, rel, graph, entry, props, types.TypeByID, partial, false); err != nil {
				return err
			}
		}
	}
	for gid, entry := range deps {
		if paths[gid] != "" {
			continue
		}
		if entry == nil || !fileForScript(dir, gid) {
			return fmt.Errorf("orphan dependency row %q", gid)
		}
		if err := ValidateDependencyRow(entry, paths, dir, types, events, keys, props, partial, ctx); err != nil {
			return err
		}
	}
	return nil
}

func (e EditorDeclarations) addTo(types GenMaps, events, props map[uint64]string, partial PartialFields) error {
	for id, name := range e.Components {
		if old := types.TypeByID[id]; old != "" && old != name {
			return fmt.Errorf("EditorGen component %d conflicts with assembly type %q", id, old)
		}
		types.TypeByID[id] = name
	}
	for id, name := range e.Enums {
		if old := types.EnumByTID[id]; old.Name != "" {
			if old.Name != name {
				return fmt.Errorf("EditorGen enum %d conflicts with assembly enum %q", id, old.Name)
			}
			continue
		}
		types.EnumByTID[id] = EnumInfo{Name: name}
	}
	for id, name := range e.Events {
		if old := events[id]; old != "" && old != name {
			return fmt.Errorf("EditorGen event %d conflicts with assembly event %q", id, old)
		}
		events[id] = name
	}
	for id, field := range e.Properties {
		if partial[id] != field || types.TypeByID[field.Owner] != field.Component {
			return fmt.Errorf("EditorGen property %d has unpaired owner %d", id, field.Owner)
		}
		name := field.Component + "." + field.Name
		if old := props[id]; old != "" && old != name {
			return fmt.Errorf("EditorGen property %d conflicts with assembly property %q", id, old)
		}
		props[id] = name
	}
	return nil
}

// withResourceEnums marks resource-key enum IDs (EResKey*) from the
// paired symbol as resolvable enum types for signature validation.
// Their IDs are volatile across symbol generations and can land
// below the builtin floor, where resolved-by-name checks would
// otherwise reject them as unknown reserved-range types (live case:
// EResKeySprite=26484 in a 2026-12-15 symbol generation).
func WithResourceEnums(types GenMaps, keys map[uint64]string) GenMaps {
	if len(keys) == 0 {
		return types
	}
	if types.EnumByTID == nil {
		types.EnumByTID = map[uint64]EnumInfo{}
	}
	for id := range keys {
		if _, ok := types.EnumByTID[id]; !ok {
			types.EnumByTID[id] = EnumInfo{}
		}
	}
	return types
}

func fileForScript(dir, id string) bool {
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, id+ExtFCCB))
	return err == nil && info.Mode().IsRegular()
}

// callerKindTag reports the fixed FuncCaller.Type values the compiler
// stamps on project calls (REA GetIFuncCallerFuncTypeID @0x83fce0):
// 55/56 = func-point variable call, 1012/1013 = global/entity,
// 1014/1015 = local, selected by IsStartCor. They are binary constants
// of the pinned profile, never generation-allocated.
func callerKindTag(id uint64) bool {
	switch id {
	case 55, 56, 1012, 1013, 1014, 1015:
		return true
	}
	return false
}

// validateGraphSignatures resolves every signature-space reference in a
// graph. Call-site Type fields must be a registry API ID, a caller-kind
// tag, or a named func-point type; return/parameter types must resolve
// by name (sentinels ^uint64(1)/^uint64(0) are the compiler's void/none
// encodings). Declared functions skip the Type check: anonymous
// func-point types have no name to resolve and are covered by the remap
// plan. Unpinned contexts (unit tests without a generation) skip the
// check entirely, matching the legacy validator behavior.
func ValidateGraphSignatures(data []byte, types GenMaps, ctx *Context) error {
	if ctx == nil {
		return nil
	}
	return validateGraphSignatures(compwire.DecodeMsg(compwire.UnwrapBlob(data), "Graph"), types, ctx)
}

func validateGraphSignatures(g *compwire.Msg, types GenMaps, ctx *Context) error {
	if ctx == nil {
		return nil
	}
	if g == nil {
		return fmt.Errorf("unreadable graph")
	}
	// Return/parameter types: a name is required only inside the
	// reserved stable range. Custom-range IDs without names are the
	// compiler's anonymous logic types and are legitimate; their
	// correctness is established by the remap plan, not by name lookup.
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
		// registry enum table. Harvest blanks the name on alias
		// conflicts (e.g. SoundEffectType/SoundEffects share ID 31),
		// so map presence — not a non-empty name — is the resolution.
		if _, ok := types.EnumByTID[id]; ok {
			return true
		}
		if _, ok := ctx.Registry.Enums[id]; ok {
			return true
		}
		return !ctx.ReservedID(id)
	}
	// check runs pre-order per caller via the shared walker
	// (graphwalk.go); declared roots skip only the Type check.
	check := func(f *compwire.Msg, declared bool) error {
		if !declared {
			if id, ok := compwire.MsgVar(f, funcCallerFieldType); ok && !ctx.Registry.APIIDs[id] && !callerKindTag(id) && types.TypeByID[id] == "" {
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
func validateGraphEvents(g *compwire.Msg, events map[uint64]string, ctx *Context) error {
	check := func(id uint64) error {
		if events[id] == "" && !ctx.StableOperand("event", id) {
			return fmt.Errorf("unresolved event %d", id)
		}
		return nil
	}
	for _, r := range compwire.MsgList(g, graphFieldRules) {
		if id, ok := compwire.MsgVar(r, ruleFieldEventType); ok {
			if err := check(id); err != nil {
				return err
			}
		}
	}
	var err error
	ScanGraphIDs(ctx, g, nil, nil, nil, func(f *compwire.Msg) {
		role := ctx.RoleOf(f)
		args := compwire.MsgList(f, funcCallerFieldParams)
		if err == nil && role.Space == "event" && role.Position < len(args) {
			if id, ok := compwire.MsgVar(args[role.Position], varValueFieldInt64Value); ok {
				err = check(id)
			}
		}
	})
	return err
}

func ValidateDependencyRow(entry map[string]any, paths map[string]string, dir string, types GenMaps, events, keys, props map[uint64]string, partial PartialFields, ctx *Context) error {
	scripts, ok := entry["Scripts"].([]any)
	if !ok && entry["Scripts"] != nil {
		return fmt.Errorf("invalid Scripts")
	}
	for _, v := range scripts {
		id, ok := v.(string)
		if !ok || !filepath.IsLocal(id) || filepath.Base(id) != id {
			return fmt.Errorf("invalid script dependency")
		}
		if paths[id] == "" && !fileForScript(dir, id) {
			return fmt.Errorf("missing dependency %s", id)
		}
	}
	for _, role := range manifestIDRoles {
		values, ok := entry[role.field].([]any)
		if !ok && entry[role.field] != nil {
			return fmt.Errorf("invalid %s", role.field)
		}
		for _, v := range values {
			id, ok := manifestID(v)
			if !ok {
				return fmt.Errorf("invalid %s ID", role.field)
			}
			resolved := ctx.StableOperand(role.space, id)
			_, isEnum := types.EnumByTID[id]
			switch role.space {
			case "event":
				resolved = resolved || events[id] != ""
			case "enum":
				resolved = resolved || isEnum || keys[id] != ""
			case "component":
				// Resource-key enums can also appear in ComponentItems.
				resolved = resolved || isEnum || types.TypeByID[id] != "" || keys[id] != ""
			}
			if !resolved {
				return fmt.Errorf("%s has no declaration for %d", role.field, id)
			}
		}
	}
	rows, ok := entry["PartialPropItems"].(map[string]any)
	if !ok && entry["PartialPropItems"] != nil {
		return fmt.Errorf("invalid PartialPropItems")
	}
	for k, v := range rows {
		cid, err := strconv.ParseUint(k, 10, 64)
		ids, ok := v.([]any)
		if err != nil || U64s(cid) != k || !ok {
			return fmt.Errorf("invalid partial owner %q", k)
		}
		for _, raw := range ids {
			pid, valid := manifestID(raw)
			if !valid || !propertyOwnedBy(cid, pid, types.TypeByID, props, partial, ctx) {
				return fmt.Errorf("partial property %v does not belong to %d", raw, cid)
			}
		}
	}
	return nil
}

func propertyOwnedBy(owner, id uint64, types, props map[uint64]string, partial PartialFields, ctx *Context) bool {
	if p, ok := partial[id]; ok {
		return editorPropertyMatches(ctx, owner, p, types[owner], props[id])
	}
	if p := props[id]; p != "" && types[owner] != "" {
		dot := strings.LastIndexByte(p, '.')
		return dot > 0 && p[:dot] == types[owner]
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

func editorPropertyMatches(ctx *Context, owner uint64, field PartialField, assemblyType, assemblyProp string) bool {
	matchesOwner := func(name string) bool {
		return name == field.Component || (ctx.OwnerMatches(owner, name) && ctx.OwnerMatches(owner, field.Component))
	}
	if field.Owner != owner || (assemblyType != "" && !matchesOwner(assemblyType)) {
		return false
	}
	if assemblyProp == "" {
		return true
	}
	component, ok := strings.CutSuffix(assemblyProp, "."+field.Name)
	return ok && matchesOwner(component)
}

// ValidateGraphProps, ValidateBindings, CheckReplicationGraph, and
// HasPropertyCall moved here from internal/wrapper/replication.go
// with ValidateGenerationBindings, which depends on them; the
// wrapper aliases them back for its replication checks. The proof
// cache and verifyReplication entry point stay in the wrapper.
func ValidateGraphProps(ctx *Context, rel string, b []byte, entry map[string]any, props, types map[uint64]string, editor PartialFields) error {
	return validateBindings(ctx, rel, compwire.DecodeMsg(compwire.UnwrapBlob(b), "Graph"), entry, props, types, editor, false)
}

func ValidateBindings(ctx *Context, rel string, b []byte, entry map[string]any, props, types map[uint64]string, numericOnly bool) error {
	return validateBindings(ctx, rel, compwire.DecodeMsg(compwire.UnwrapBlob(b), "Graph"), entry, props, types, nil, numericOnly)
}

func validateBindings(ctx *Context, rel string, g *compwire.Msg, entry map[string]any, props, types map[uint64]string, editor PartialFields, numericOnly bool) error {
	partial, valid := entry["PartialPropItems"].(map[string]any)
	if !valid && entry["PartialPropItems"] != nil {
		return fmt.Errorf("%s: invalid partial property table", rel)
	}
	allowed := map[uint64]bool{}
	for owner, raw := range partial {
		cid, err := strconv.ParseInt(owner, 10, 64)
		if err != nil {
			return err
		}
		ids, valid := raw.([]any)
		if !valid {
			return fmt.Errorf("%s: invalid partial property list", rel)
		}
		for _, v := range ids {
			if id, ok := v.(float64); ok && id >= 0 && id <= 1<<53-1 && float64(uint64(id)) == id {
				if allowed[uint64(id)] && !ctx.ReservedID(uint64(id)) {
					return fmt.Errorf("%s: duplicate partial property %.0f", rel, id)
				}
				if !numericOnly {
					ownerID, propID := uint64(cid), uint64(id)
					assemblyType, assemblyProp := types[ownerID], props[propID]
					if field, found := editor[propID]; found {
						if !editorPropertyMatches(ctx, ownerID, field, assemblyType, assemblyProp) {
							return fmt.Errorf("%s: EditorGen property %d does not bind to owner %d", rel, propID, ownerID)
						}
					} else if !ctx.ReservedID(ownerID) && (assemblyType == "" || !strings.HasPrefix(assemblyProp, assemblyType+".")) {
						return fmt.Errorf("%s: undefined custom property %d", rel, propID)
					}
				}
				allowed[uint64(id)] = true
			} else {
				return fmt.Errorf("%s: invalid partial property ID", rel)
			}
		}
	}
	if g == nil {
		return fmt.Errorf("%s: unreadable graph", rel)
	}
	if err := CheckReplicationGraph(ctx, g, props, allowed); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}
func CheckReplicationGraph(ctx *Context, g *compwire.Msg, props map[uint64]string, allowed map[uint64]bool) error {
	var failure error
	ScanGraphIDs(ctx, g, nil, nil, nil, func(f *compwire.Msg) {
		if failure != nil || ctx.RoleOf(f).Space != "prop" {
			return
		}
		args := compwire.MsgList(f, funcCallerFieldParams)
		pos := ctx.RoleOf(f).Position
		if len(args) <= pos {
			failure = fmt.Errorf("missing replication operand")
			return
		}
		id, ok := compwire.MsgVar(args[pos], varValueFieldInt64Value)
		if !ok {
			failure = fmt.Errorf("unknown replication operand %s", compwire.MsgStr(f, funcCallerFieldName))
			return
		}
		if int64(id) > 0 && !ctx.ReservedID(id) && !allowed[id] {
			failure = fmt.Errorf("unbound property %d (%s)", id, props[id])
		}
	})
	return failure
}
func HasPropertyCall(ctx *Context, data []byte) bool {
	for name, role := range ctx.Roles() {
		if role.Space == "prop" && bytes.Contains(data, []byte(name)) {
			return true
		}
	}
	return false
}

// Partial fields on built-in components are declared in
// EditorGenLib, not necessarily in the assembly TypeMap. Moved here
// from internal/wrapper/partialprops.go with the validator that
// consumes them; the wrapper aliases the type and reader back.
// Partial fields on built-in components are declared in EditorGenLib, not
// necessarily in the assembly TypeMap. Bare names such as Arg0 are not unique.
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

// DirFileNames returns the sorted non-dir entry names of dir.
// (Moved from internal/wrapper/paralleliso_verify.go; the wrapper
// aliases it back.)
func DirFileNames(dir string) ([]string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	out := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, true
}
