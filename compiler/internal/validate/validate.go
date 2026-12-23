package validate

// Bundle, manifest and assembly validation entry point.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"craftland/compiler/contract"
	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
)

// Options is the complete input to an independent validation run.
type Options struct {
	Files        map[string][]byte
	Identity     contract.BundleIdentity
	Proof        contract.Proof
	Context      *generation.Context
	EditorGenDir string
	Editor       generation.EditorDeclarations
	// Workers bounds parallel per-graph validation. Zero or negative means
	// sequential. Worker count never changes the reported result: errors
	// are collected in sorted graph-ID order.
	Workers int
	// Opcodes is the generation opcode table from the dialect
	// descriptor (names as keys). Required: validator stays an
	// independent checker, but its opcode constants come from the
	// same reviewed data as the emitter's, never a second copy.
	Opcodes map[string]uint64
}

// opcodeSet is the resolved subset of the descriptor opcode table
// this validator needs. Missing keys fail validation setup instead
// of silently comparing against zero.
type opcodeSet struct {
	invokeGraphFunc uint64
	startGraphFunc  uint64
	setGraphField   uint64
	getGraphField   uint64
	globalEntity    uint64
}

func resolveOpcodes(m map[string]uint64) (opcodeSet, error) {
	get := func(name string) (uint64, error) {
		v, ok := m[name]
		if !ok {
			return 0, fmt.Errorf("validate: opcode table missing %q", name)
		}
		return v, nil
	}
	var s opcodeSet
	var err error
	if s.invokeGraphFunc, err = get("InvokeGraphFunc"); err != nil {
		return s, err
	}
	if s.startGraphFunc, err = get("StartGraphFunc"); err != nil {
		return s, err
	}
	if s.setGraphField, err = get("SetGraphField"); err != nil {
		return s, err
	}
	if s.getGraphField, err = get("GetGraphField"); err != nil {
		return s, err
	}
	if s.globalEntity, err = get("GlobalEntity"); err != nil {
		return s, err
	}
	return s, nil
}

type manifestDoc struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}

const manifestFile = "ScriptManifest.json"

func genericDeclarationName(m *compwire.Msg) string {
	tag, _ := compwire.MsgVar(m, compwire.UgcTypeFieldGenericsID)
	t0, _ := compwire.MsgVar(m, compwire.UgcTypeFieldT0ID)
	t1, _ := compwire.MsgVar(m, compwire.UgcTypeFieldT1ID)
	switch {
	case tag == 1 && t1 == 0:
		return fmt.Sprintf("struct:List<%d>", t0)
	case tag == 216:
		return fmt.Sprintf("struct:Map<%d,%d>", t0, t1)
	default:
		return fmt.Sprintf("struct:generic:%d<%d,%d>", tag, t0, t1)
	}
}

func validateExternalGraphLink(f *compwire.Msg, fields map[string]bool, fieldID string, ops opcodeSet) error {
	op, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
	if op != ops.getGraphField || !fields[fieldID] {
		return fmt.Errorf("invalid external graph field reference")
	}
	params := compwire.MsgList(f, compwire.FuncCallerFieldParams)
	if len(params) == 0 {
		return fmt.Errorf("incomplete external graph field reference")
	}
	host := compwire.MsgFirst(params[0], compwire.VarValueFieldFuncValue)
	hostOp, _ := compwire.MsgVar(host, compwire.FuncCallerFieldType)
	if hostOp != ops.globalEntity || compwire.MsgStr(host, compwire.FuncCallerFieldName) != "Invoke GetGlobalEntity" ||
		len(compwire.MsgList(host, compwire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph receiver")
	}
	return nil
}

// Validate returns a structured result; Result.Valid is true only when
// every check passes.
func Validate(opts Options) contract.ValidationResult {
	if err := ValidateErr(opts); err != nil {
		return contract.ValidationResult{Valid: false, Errors: []string{err.Error()}}
	}
	return contract.ValidationResult{Valid: true}
}

// ValidateErr performs the checks and returns the first failure.
func ValidateErr(opts Options) error {
	files := opts.Files
	if len(files) == 0 {
		return fmt.Errorf("validate: empty bundle")
	}
	ops, err := resolveOpcodes(opts.Opcodes)
	if err != nil {
		return err
	}
	if err := contract.VerifyIdentity(opts.Identity); err != nil {
		return fmt.Errorf("validate: identity: %w", err)
	}
	if opts.Proof.Identity != opts.Identity {
		return fmt.Errorf("validate: proof identity differs from bundle identity")
	}
	if opts.Proof.Version != contract.ValidatorVersion {
		return fmt.Errorf("validate: unsupported proof version %q", opts.Proof.Version)
	}
	if err := contract.VerifyProof(opts.Proof, files); err != nil {
		return fmt.Errorf("validate: proof: %w", err)
	}
	manifestData, ok := files[manifestFile]
	if !ok {
		return fmt.Errorf("validate: missing %s", manifestFile)
	}
	var manifest manifestDoc
	dec := json.NewDecoder(bytes.NewReader(manifestData))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&manifest); err != nil {
		return fmt.Errorf("validate: manifest: %w", err)
	}
	if len(manifest.GraphID2Path) == 0 {
		return fmt.Errorf("validate: manifest has no graph inventory")
	}
	if manifest.ScriptDepend == nil {
		return fmt.Errorf("validate: manifest has no ScriptDepend table")
	}

	// Decode every assembly and build the declared symbol tables.
	types := map[uint64]string{}
	enums := map[uint64]string{}
	components := map[uint64]string{}
	events := map[uint64]string{}
	apis := map[uint64]string{}
	propNames := map[uint64]string{}
	propOwners := map[uint64]uint64{}
	propsByOwner := map[uint64]map[uint64]bool{}
	declare := func(space string, id uint64, name string) error {
		if id == 0 || name == "" {
			return fmt.Errorf("validate: invalid %s declaration %d=%q", space, id, name)
		}
		var table map[uint64]string
		switch space {
		case "type":
			table = types
		case "enum":
			table = enums
		case "event":
			table = events
		case "api":
			table = apis
		}
		if old, exists := table[id]; exists && old != name {
			return fmt.Errorf("validate: %s %d conflicts: %q vs %q", space, id, old, name)
		}
		table[id] = name
		return nil
	}

	assemblies := map[string]*compwire.Msg{}
	aliases := map[uint64]*compwire.Msg{}
	var assemblyIDs []string
	for name := range files {
		if strings.HasSuffix(name, ".fccb") {
			assemblyIDs = append(assemblyIDs, name)
		}
	}
	sort.Strings(assemblyIDs)
	for _, name := range assemblyIDs {
		m, err := decodeBlob(files[name], "Assembly")
		if err != nil {
			return fmt.Errorf("validate: assembly %s: %w", name, err)
		}
		if err := checkUnknown(m, "Assembly"); err != nil {
			return fmt.Errorf("validate: assembly %s: %w", name, err)
		}
		assemblies[name] = m
		tree := compwire.MsgFirst(m, compwire.AssemblyFieldCustomTypeMap)
		for _, ty := range compwire.MsgList(tree, compwire.TypeTreeFieldTypeMap) {
			id, _ := compwire.MsgVar(ty, compwire.UgcTypeFieldID)
			name := compwire.MsgStr(ty, compwire.UgcTypeFieldName)
			declareKind, _ := compwire.MsgVar(ty, compwire.UgcTypeFieldDeclare)
			if declareKind == 4 {
				if id == 0 || aliases[id] != nil {
					return fmt.Errorf("validate: duplicate or zero alias ID %d", id)
				}
				aliases[id] = ty
				if name == "" {
					name = fmt.Sprintf("anonymous alias %d", id)
				}
			}
			if name == "" && declareKind == 16 {
				// Structural generic declarations (List/Map instantiations)
				// carry no display name; give them a deterministic structural
				// identity so signature/store type references resolve.
				name = genericDeclarationName(ty)
			}
			if err := declare("type", id, name); err != nil {
				return err
			}
		}
		for _, en := range compwire.MsgList(m, compwire.AssemblyFieldCustomEnumData) {
			id, _ := compwire.MsgVar(en, compwire.EnumTypeFieldTypeID)
			if name := compwire.MsgStr(en, compwire.EnumTypeFieldName); name != "" {
				if err := declare("enum", id, name); err != nil {
					return err
				}
			}
		}
		for _, ev := range compwire.MsgList(m, compwire.AssemblyFieldCustomEventData) {
			id, _ := compwire.MsgVar(ev, compwire.CustomEventFieldID)
			if err := declare("event", id, compwire.MsgStr(ev, compwire.CustomEventFieldName)); err != nil {
				return err
			}
		}
		for _, api := range compwire.MsgList(m, 4) {
			id, _ := compwire.MsgVar(api, 2)
			if err := declare("api", id, compwire.MsgStr(api, 3)); err != nil {
				return err
			}
		}
		for _, prop := range compwire.MsgList(tree, compwire.TypeTreeFieldCmpProps) {
			id, _ := compwire.MsgVar(prop, compwire.TypePropFieldID)
			pname := compwire.MsgStr(prop, compwire.TypePropFieldName)
			if id == 0 || pname == "" {
				return fmt.Errorf("validate: assembly %s has invalid property %d=%q", name, id, pname)
			}
			if old := propNames[id]; old != "" && old != pname {
				return fmt.Errorf("validate: property %d conflicts: %q vs %q", id, old, pname)
			}
			propNames[id] = pname
		}
		for _, comp := range compwire.MsgList(tree, compwire.TypeTreeFieldComponents) {
			owner, _ := compwire.MsgVar(comp, compwire.TypeCompFieldID)
			ownerName := types[owner]
			if ownerName == "" {
				return fmt.Errorf("validate: assembly %s component %d has no type declaration", name, owner)
			}
			components[owner] = ownerName
			for _, pid := range compwire.MsgPacked(comp, compwire.TypeCompFieldProps) {
				if propNames[pid] == "" {
					return fmt.Errorf("validate: assembly %s component %s references undefined property %d", name, ownerName, pid)
				}
				if old, exists := propOwners[pid]; exists && old != owner {
					return fmt.Errorf("validate: property %d has multiple owners %d and %d", pid, old, owner)
				}
				propOwners[pid] = owner
				if propsByOwner[owner] == nil {
					propsByOwner[owner] = map[uint64]bool{}
				}
				propsByOwner[owner][pid] = true
			}
		}
	}
	for pid := range propNames {
		if _, owned := propOwners[pid]; !owned {
			return fmt.Errorf("validate: property %d (%s) has no owner", pid, propNames[pid])
		}
	}

	// Merge EditorGen declarations supplied by the caller (paired input).
	editor := opts.Editor
	for id, name := range editor.Components {
		if err := declare("type", id, name); err != nil {
			return err
		}
		components[id] = name
	}
	for id, name := range editor.Enums {
		if err := declare("enum", id, name); err != nil {
			return err
		}
	}
	for id, name := range editor.Events {
		if err := declare("event", id, name); err != nil {
			return err
		}
	}
	if err := validateAliases(aliases, types, enums, opts.Context); err != nil {
		return err
	}
	partial := generation.PartialFields{}
	if opts.EditorGenDir != "" {
		for id, field := range generation.ReadPartialFields(opts.EditorGenDir) {
			partial[id] = field
		}
	}
	for id, field := range editor.Properties {
		partial[id] = field
	}
	for id, field := range partial {
		if _, exists := propOwners[id]; exists {
			continue
		}
		if field.Owner == 0 || field.Component == "" || field.Name == "" {
			// Ignore synthetic zero fields rather than accepting an empty owner.
			continue
		}
		propOwners[id] = field.Owner
		propNames[id] = field.Name
	}
	var resourceKeys map[uint64]string
	if opts.EditorGenDir != "" {
		resourceKeys = generation.ResourceKeyIDs(opts.EditorGenDir)
	}

	// Validate graph inventory and graph blobs.
	graphs := map[string]*compwire.Msg{}
	graphsByID := map[string]*compwire.Msg{}
	for gid, rel := range manifest.GraphID2Path {
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid || strings.Contains(gid, "\\") {
			return fmt.Errorf("validate: invalid graph ID %q", gid)
		}
		if !strings.HasSuffix(rel, ".fcg") {
			return fmt.Errorf("validate: graph path %q is not an .fcg", rel)
		}
		if source := generation.BlobSourcePath(gid); strings.TrimPrefix(source, "./") != strings.TrimPrefix(rel, "./") {
			return fmt.Errorf("validate: graph ID %q does not bind to %q", gid, rel)
		}
		data, ok := files[gid]
		if !ok {
			return fmt.Errorf("validate: missing graph blob %q", gid)
		}
		g, err := decodeBlob(data, "Graph")
		if err != nil {
			return fmt.Errorf("validate: graph %s (%s): %w", gid, rel, err)
		}
		if err := checkUnknown(g, "Graph"); err != nil {
			return fmt.Errorf("validate: graph %s: %w", gid, err)
		}
		if got := compwire.MsgStr(g, compwire.GraphFieldID); got != gid {
			return fmt.Errorf("validate: graph %s (%s) carries ID %q", gid, rel, got)
		}
		graphs[rel] = g
		graphsByID[gid] = g
	}
	for name := range files {
		if name == manifestFile || strings.HasSuffix(name, ".fccb") || strings.HasSuffix(name, ".json") {
			continue
		}
		if _, known := graphsByID[name]; !known {
			return fmt.Errorf("validate: unreferenced graph blob %q", name)
		}
	}

	// Validate ScriptDepend rows and collect partial property allowances.
	allowedProps := map[string]map[uint64]bool{}
	for graphID, row := range manifest.ScriptDepend {
		if !filepath.IsLocal(graphID) || filepath.Base(graphID) != graphID || strings.Contains(graphID, "\\") {
			return fmt.Errorf("validate: invalid dependency key %q", graphID)
		}
		if manifest.GraphID2Path[graphID] == "" {
			if _, ok := files[graphID+".fccb"]; !ok {
				return fmt.Errorf("validate: orphan dependency row %q", graphID)
			}
		}
		for _, script := range row.Scripts {
			if !filepath.IsLocal(script) || filepath.Base(script) != script || strings.Contains(script, "\\") {
				return fmt.Errorf("validate: %s: invalid script dependency %q", graphID, script)
			}
			if manifest.GraphID2Path[script] == "" {
				if _, ok := files[script+".fccb"]; !ok {
					return fmt.Errorf("validate: %s: missing script dependency %q", graphID, script)
				}
			}
		}
		for _, id := range row.ComponentItems {
			if !resolvesType(types, components, id) && !resolvesEnum(enums, types, id, opts.Context) && !ctxScalar(opts.Context, id) && resourceKeys[id] == "" {
				return fmt.Errorf("validate: %s: ComponentItems has no declaration for %d", graphID, id)
			}
		}
		for _, id := range row.EnumItems {
			if !resolvesEnum(enums, types, id, opts.Context) && resourceKeys[id] == "" {
				return fmt.Errorf("validate: %s: EnumItems has no declaration for %d", graphID, id)
			}
		}
		for _, id := range row.EventItems {
			if !resolvesEvent(events, id, opts.Context) {
				return fmt.Errorf("validate: %s: EventItems has no declaration for %d", graphID, id)
			}
		}
		allowed := map[uint64]bool{}
		for ownerKey, ids := range row.PartialPropItems {
			owner, err := strconv.ParseUint(ownerKey, 10, 64)
			if err != nil || strconv.FormatUint(owner, 10) != ownerKey {
				return fmt.Errorf("validate: %s: invalid partial owner %q", graphID, ownerKey)
			}
			for _, id := range ids {
				if !propertyOwnedBy(owner, id, types, components, propNames, propOwners, partial, opts.Context) {
					return fmt.Errorf("validate: %s: PropID %d does not belong to owner %d", graphID, id, owner)
				}
				allowed[id] = true
			}
		}
		allowedProps[graphID] = allowed
	}

	// Build generation maps for the shared signature validator.
	gm := generation.GenMaps{TypeByID: map[uint64]string{}, EnumByTID: map[uint64]generation.EnumInfo{}}
	for id, name := range types {
		gm.TypeByID[id] = name
	}
	for id, name := range enums {
		gm.EnumByTID[id] = generation.EnumInfo{Name: name}
	}
	for id, name := range editor.Components {
		gm.TypeByID[id] = name
	}
	for id, name := range editor.Enums {
		gm.EnumByTID[id] = generation.EnumInfo{Name: name}
	}
	for id := range resourceKeys {
		if _, ok := gm.EnumByTID[id]; !ok {
			gm.EnumByTID[id] = generation.EnumInfo{}
		}
	}

	// Graph member inventory for link validation.
	type graphMembers struct {
		functions map[string]string // FuncCaller.ID -> name
		fields    map[string]bool
	}
	members := map[string]graphMembers{}
	for gid, g := range graphsByID {
		m := graphMembers{functions: map[string]string{}, fields: map[string]bool{}}
		for _, f := range compwire.MsgList(g, compwire.GraphFieldFunctions) {
			m.functions[compwire.MsgStr(f, compwire.FuncCallerFieldID)] = compwire.MsgStr(f, compwire.FuncCallerFieldName)
		}
		for _, v := range compwire.MsgList(g, compwire.GraphFieldVariables) {
			m.fields[compwire.MsgStr(v, compwire.VarDefFieldID)] = true
		}
		members[gid] = m
	}

	graphIDs := make([]string, 0, len(graphsByID))
	for gid := range graphsByID {
		graphIDs = append(graphIDs, gid)
	}
	sort.Strings(graphIDs)
	checkGraph := func(gid string, g *compwire.Msg) error {
		rel := manifest.GraphID2Path[gid]
		if opts.Context != nil {
			if err := generation.ValidateGraphSignatures(files[gid], gm, opts.Context); err != nil {
				return fmt.Errorf("validate: %s: %w", rel, err)
			}
		}
		// Rule event listeners must reference declared events.
		for _, rule := range compwire.MsgList(g, compwire.GraphFieldRules) {
			if id, ok := compwire.MsgVar(rule, compwire.RuleFieldEventType); ok && id != 0 {
				if !resolvesEvent(events, id, opts.Context) {
					return fmt.Errorf("validate: %s: unresolved rule event %d", rel, id)
				}
			}
			if c := compwire.MsgFirst(rule, compwire.RuleFieldCallerData); c != nil {
				if err := checkCallerRoles(c, opts.Context, events, allowedProps[gid], rel); err != nil {
					return err
				}
			}
		}
		for _, fn := range compwire.MsgList(g, compwire.GraphFieldFunctions) {
			if err := checkCallerRoles(fn, opts.Context, events, allowedProps[gid], rel); err != nil {
				return err
			}
		}
		for _, v := range compwire.MsgList(g, compwire.GraphFieldVariables) {
			if vv := compwire.MsgFirst(v, compwire.VarDefFieldValue); vv != nil {
				if err := checkVVRoles(vv, opts.Context, events, allowedProps[gid], rel); err != nil {
					return err
				}
			}
		}
		// Cross-graph links require a recorded dependency edge.
		row := manifest.ScriptDepend[gid]
		if err := walkCallers(g, "Graph", func(f *compwire.Msg) error {
			op, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
			fn := op == ops.invokeGraphFunc || op == ops.startGraphFunc
			if !fn && op != ops.getGraphField && op != ops.setGraphField {
				return nil
			}
			p := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			if len(p) < 3 {
				return fmt.Errorf("%s: incomplete graph link", rel)
			}
			to := compwire.MsgStr(p[1], compwire.VarValueFieldStringValue)
			at := compwire.MsgStr(p[2], compwire.VarValueFieldStringValue)
			if fields, external := opts.Editor.Graphs[to]; external {
				if manifest.GraphID2Path[to] != "" || containsString(row.Scripts, to) {
					return fmt.Errorf("%s: external graph registration appears in project inventory", rel)
				}
				if err := validateExternalGraphLink(f, fields, at, ops); err != nil {
					return fmt.Errorf("%s: %w", rel, err)
				}
				return nil
			}
			target, ok := members[to]
			if !ok || manifest.GraphID2Path[to] == "" {
				return fmt.Errorf("%s: unknown graph link target %q", rel, to)
			}
			if to != gid && !containsString(row.Scripts, to) {
				return fmt.Errorf("%s: graph link %q missing from Scripts dependency", rel, to)
			}
			if fn {
				name := strings.TrimPrefix(compwire.MsgStr(f, compwire.FuncCallerFieldName), "Invoke ")
				if target.functions[at] == "" || target.functions[at] != name {
					return fmt.Errorf("%s: function %q does not belong to linked graph", rel, name)
				}
			} else if !target.fields[at] {
				return fmt.Errorf("%s: property %q does not belong to linked graph", rel, at)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("validate: %w", err)
		}
		return nil
	}
	workers := opts.Workers
	if workers < 1 {
		workers = 1
	}
	if workers > len(graphIDs) {
		workers = len(graphIDs)
	}
	graphErrs := make([]error, len(graphIDs))
	if workers <= 1 {
		for i, gid := range graphIDs {
			graphErrs[i] = checkGraph(gid, graphsByID[gid])
		}
	} else {
		next := make(chan int)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					graphErrs[i] = checkGraph(graphIDs[i], graphsByID[graphIDs[i]])
				}
			}()
		}
		for i := range graphIDs {
			next <- i
		}
		close(next)
		wg.Wait()
	}
	for _, err := range graphErrs {
		if err != nil {
			return err
		}
	}
	if err := validateForceExports(manifest, files); err != nil {
		return err
	}
	return nil
}
