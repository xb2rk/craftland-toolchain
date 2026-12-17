package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
)

type dependencyRow struct {
	Scripts          []string
	ComponentItems   []uint64
	PartialPropItems map[string][]uint64
	EnumItems        []uint64
	EventItems       []uint64
}

type scriptManifest struct {
	ScriptDepend        map[string]dependencyRow
	ModuleDepend        []string
	ForceExportScripts  map[string][]string
	GraphID2Path        map[string]string
	ElementEnumValueIDs map[string]json.RawMessage
}

type labBundle struct {
	editor             *editorSnapshot
	alloc              *allocResult
	graphs, assemblies map[string]*wire.Msg // source-relative keys
	manifest           scriptManifest
	bindings           bindings
	diagnostics        map[string]bool
	root               string
	sourceDigests      map[string]string
}

type propertyEdge struct {
	owner           uint64
	name, ownerName string
}

type dependencyIndex struct {
	props                            map[uint64]propertyEdge
	compPaths, enumPaths, eventPaths map[uint64]string
	propertyNames                    map[uint64]string
}

type boundProperty struct {
	owner, id uint64
}

type graphFacts struct {
	enums      map[uint64]bool
	events     map[uint64]bool
	elements   map[uint64]map[any]bool
	components map[uint64]bool
	properties map[boundProperty]bool
}

func (a *allocResult) graphFacts(file string) *graphFacts {
	if a.facts == nil {
		return nil
	}
	f := a.facts[file]
	if f == nil {
		f = &graphFacts{
			enums: map[uint64]bool{}, events: map[uint64]bool{}, elements: map[uint64]map[any]bool{},
			components: map[uint64]bool{}, properties: map[boundProperty]bool{},
		}
		a.facts[file] = f
	}
	return f
}

func (a *allocResult) recordEnum(file string, op typedOperand, unqualified bool) {
	if a.facts == nil || (op.enumLocal == 0 && op.elementEnum == 0) {
		return
	}
	f := a.graphFacts(file)
	if op.enumLocal != 0 {
		f.enums[op.enumLocal] = true
		// Resolving a bare type name in an expression also records the
		// type load. A declaration annotation or a qualified enum lookup
		// does not go through that stock identifier path.
		if unqualified {
			f.components[op.enumLocal] = true
		}
	}
	if op.elementEnum != 0 && int64(op.elementEnum) > 0 {
		var value any = op.enum.integer
		if op.enum.isString {
			value = op.enum.str
		}
		if f.elements[op.elementEnum] == nil {
			f.elements[op.elementEnum] = map[any]bool{}
		}
		f.elements[op.elementEnum][value] = true
	}
}

func buildDependencyIndex(asms map[string]*wire.Msg, e *editorSnapshot, ids bindings) (dependencyIndex, error) {
	d := dependencyIndex{
		props: map[uint64]propertyEdge{}, compPaths: map[uint64]string{},
		enumPaths: map[uint64]string{}, eventPaths: map[uint64]string{},
		propertyNames: ids[propSpace],
	}
	for _, id := range e.components {
		d.compPaths[id] = ""
	}
	for _, signature := range e.events {
		d.eventPaths[signature.id] = ""
	}
	for id, p := range e.props {
		d.props[id] = propertyEdge{p.owner, p.name, p.component}
		d.compPaths[p.owner] = ""
	}
	for id := range e.enumTypes {
		d.enumPaths[id] = ""
	}
	for file, asm := range asms {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		for _, c := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
			owner, _ := wire.MsgVar(c, wire.TypeCompFieldID)
			if ids[tupleSpace][owner] != "" {
				continue
			}
			d.compPaths[owner] = file
			for _, pid := range wire.MsgPacked(c, wire.TypeCompFieldProps) {
				ownerName := ids[typeSpace][owner]
				name, ok := strings.CutPrefix(ids[propSpace][pid], ownerName+".")
				if old, dup := d.props[pid]; !ok || (dup && (old.owner != owner || old.name != name)) {
					return d, fmt.Errorf("conflicting property binding %d for component %s", pid, ownerName)
				}
				d.props[pid] = propertyEdge{owner, name, ownerName}
			}
		}
		for _, v := range wire.MsgList(asm, 2) {
			id, _ := wire.MsgVar(v, wire.EnumTypeFieldTypeID)
			d.enumPaths[id] = file
		}
		for _, v := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			id, _ := wire.MsgVar(v, wire.CustomEventFieldID)
			d.eventPaths[id] = file
		}
	}
	return d, nil
}

func (d dependencyIndex) graphRow(g *wire.Msg, roles map[uint64]operandRole, e *editorSnapshot, facts *graphFacts) (dependencyRow, error) {
	row := dependencyRow{}
	comps, enums, events := map[uint64]bool{}, map[uint64]bool{}, map[uint64]bool{}
	props := map[uint64]map[uint64]bool{}
	addProperty := func(id, owner uint64) error {
		// Native stable properties have a signed mirror identity. They
		// still need a binding, but are outside PartialPropItems.
		if int64(id) < 0 && owner == 0 && d.propertyNames[id] != "" {
			return nil
		}
		p, ok := d.props[id]
		if !ok || owner != 0 && owner != p.owner {
			return fmt.Errorf("property operand %d does not bind to owner %d", id, owner)
		}
		if p.owner >= e.profile.Profile.Floor {
			comps[p.owner] = true
		}
		if props[p.owner] == nil {
			props[p.owner] = map[uint64]bool{}
		}
		props[p.owner][id] = true
		return nil
	}
	var visit func(*wire.Msg, string, operandRole) error
	if facts != nil {
		for id := range facts.events {
			if _, known := d.eventPaths[id]; !known {
				return row, fmt.Errorf("source event %d has no declaration", id)
			}
			events[id] = true
		}
		for p := range facts.properties {
			if p.owner == 0 {
				return row, fmt.Errorf("unbound owner of source property %d", p.id)
			}
			if err := addProperty(p.id, p.owner); err != nil {
				return row, err
			}
		}
		for id := range facts.enums {
			if id >= e.profile.Profile.Floor {
				enums[id] = true
			}
		}
		for id := range facts.components {
			if id >= e.profile.Profile.Floor {
				_, component := d.compPaths[id]
				_, enum := d.enumPaths[id]
				if component || enum {
					comps[id] = true
				}
			}
		}
	}
	visit = func(m *wire.Msg, schema string, parent operandRole) error {
		if m == nil {
			return nil
		}
		if schema == "Rule" {
			id, _ := wire.MsgVar(m, wire.RuleFieldEventType)
			if _, known := d.eventPaths[id]; known {
				events[id] = true
			}
		}
		op, _ := wire.MsgVar(m, wire.FuncCallerFieldType)
		for field, vs := range m.V {
			k := fieldKey{schema, field}
			for i, v := range vs {
				var numbers []uint64
				switch value := v.(type) {
				case *wire.Msg:
					role := parent
					if schema == "FuncCaller" {
						role = operandRole{}
						if special, ok := roles[op]; ok && field == wire.FuncCallerFieldParams && special.Position == i {
							role = special
						}
					}
					if err := visit(value, wire.Schemas[schema][field].Sub, role); err != nil {
						return err
					}
				case uint64:
					numbers = []uint64{value}
				case []uint64:
					numbers = value
				}
				for _, id := range numbers {
					if idFields[k] == typeSpace {
						if _, known := d.compPaths[id]; known && id >= e.profile.Profile.Floor {
							comps[id] = true
						}
					}
					if schema != "VarValue" || field != wire.VarValueFieldInt64Value {
						continue
					}
					switch parent.Space {
					case "prop":
						if err := addProperty(id, 0); err != nil {
							return err
						}
					case "event":
						if _, ok := d.eventPaths[id]; !ok {
							return fmt.Errorf("event operand %d has no declaration", id)
						}
						events[id] = true
					}
				}
			}
		}
		return nil
	}
	if err := visit(g, "Graph", operandRole{}); err != nil {
		return row, err
	}
	row.ComponentItems = sortedIDs(comps)
	row.EnumItems = sortedIDs(enums)
	row.EventItems = sortedIDs(events)
	for owner, ps := range props {
		if row.PartialPropItems == nil {
			row.PartialPropItems = map[string][]uint64{}
		}
		row.PartialPropItems[strconv.FormatUint(owner, 10)] = sortedIDs(ps)
	}
	for _, group := range []struct {
		ids   []uint64
		paths map[uint64]string
	}{
		{row.ComponentItems, d.compPaths}, {row.EnumItems, d.enumPaths}, {row.EventItems, d.eventPaths},
	} {
		for _, id := range group.ids {
			if path := group.paths[id]; path != "" {
				gid, err := e.blobID(path)
				if err != nil {
					return row, err
				}
				row.Scripts = append(row.Scripts, gid)
			}
		}
	}
	slices.Sort(row.Scripts)
	row.Scripts = slices.Compact(row.Scripts)
	return row, nil
}

func sortedIDs(m map[uint64]bool) []uint64 {
	var ids []uint64
	for id := range m {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func newManifest() scriptManifest {
	return scriptManifest{
		ScriptDepend: map[string]dependencyRow{}, GraphID2Path: map[string]string{},
		ForceExportScripts: map[string][]string{}, ElementEnumValueIDs: map[string]json.RawMessage{},
	}
}

func generateBundle(idx *ProjectIndex, root string, bs *builtinSymbol, e *editorSnapshot, roles map[uint64]operandRole) (*labBundle, error) {
	return generateBundleMode(idx, root, bs, e, roles, false)
}

func generateBundleMode(idx *ProjectIndex, root string, bs *builtinSymbol, e *editorSnapshot, roles map[uint64]operandRole, debug bool) (*labBundle, error) {
	profile := idx.profile
	start := profile.start()
	b := &labBundle{
		editor: e, alloc: allocateWithEditor(idx, e.profile.Symbol.Seed, e),
		graphs: map[string]*wire.Msg{}, assemblies: map[string]*wire.Msg{},
		manifest: newManifest(), diagnostics: map[string]bool{},
		root: root, sourceDigests: map[string]string{},
	}
	profile.record("allocate", start)
	b.alloc.debug = debug
	start = profile.start()
	witnesses, err := resolveElementEnums(idx, bs, e)
	profile.record("probeEnum", start)
	if err != nil {
		b.diagnostics["element witness: "+err.Error()] = true
	}
	b.alloc.elements = witnesses
	b.alloc.elementStorage = map[string]uint64{}
	for key, value := range witnesses {
		typ, _, _ := strings.Cut(key, ".")
		if previous := b.alloc.elementStorage[typ]; previous != 0 && previous != value.localType {
			return b, fmt.Errorf("inconsistent element storage type for %s", typ)
		}
		b.alloc.elementStorage[typ] = value.localType
	}
	emit := &emitCtx{alloc: b.alloc, idx: idx, bs: bs, unresolved: b.diagnostics}
	modules := map[string]bool{}
	var elements = map[uint64]map[any]bool{}
	imports := map[string][]string{}
	for _, file := range idx.Order {
		fi := idx.Files[file]
		b.sourceDigests[file] = fi.sourceDigest
		emit.file = file
		if fi.ParseErrs != 0 {
			b.diagnostics[file+":parse"] = true
			continue
		}
		for _, im := range fi.Imports {
			if target := manifestImportTarget(file, im.Target, idx); target != "" {
				gid, err := e.blobID(target)
				if err != nil {
					return b, err
				}
				imports[file] = append(imports[file], gid)
			} else if im.Target == pathBase(im.Target) {
				if _, ok := bs.libraries[im.Target]; ok || im.Target == editorGenLibrary {
					modules[strings.TrimSuffix(im.Target, ".fcc")] = true
				} else if _, ok := e.files[im.Target]; ok {
					modules[strings.TrimSuffix(im.Target, ".fcc")] = true
				} else {
					b.diagnostics[file+":unproved import:"+im.Target] = true
				}
			} else {
				b.diagnostics[file+":unproved relative import:"+im.Target] = true
			}
		}
		if asm := emitAssemblyForFile(fi, emit); asm != nil {
			if _, err := encodeCandidate(asm, "Assembly"); err != nil {
				b.diagnostics[file+":"+err.Error()] = true
				continue
			}
			b.assemblies[file] = asm
		}
	}
	ids, err := assemblyBindings(b.assemblies)
	if err != nil {
		return b, err
	}
	if err := bindEditorIDs(ids, e); err != nil {
		return b, err
	}
	if err := bindAssemblyGenerics(b.assemblies, ids, bs); err != nil {
		return b, err
	}
	if err := bs.bindPropertyNames(ids); err != nil {
		return b, err
	}
	d, err := buildDependencyIndex(b.assemblies, e, ids)
	if err != nil {
		return b, err
	}
	if len(modules) > 0 {
		for name := range modules {
			b.manifest.ModuleDepend = append(b.manifest.ModuleDepend, name)
		}
		slices.Sort(b.manifest.ModuleDepend)
	}
	for file := range b.assemblies {
		if len(imports[file]) == 0 {
			continue
		}
		id, err := e.blobID(file)
		if err != nil {
			return b, err
		}
		edges := imports[file]
		slices.Sort(edges)
		b.manifest.ScriptDepend[id] = dependencyRow{Scripts: slices.Compact(edges)}
	}
	for _, file := range idx.Order {
		if filepath.Ext(file) != ".fcg" {
			continue
		}
		fi := idx.Files[file]
		if fi.ParseErrs != 0 {
			continue
		}
		tree := fi.graphTree
		if tree == nil {
			start = profile.start()
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil {
				return b, err
			}
			if digestHex(data) != b.sourceDigests[file] {
				return b, fmt.Errorf("source changed while generating: %s", file)
			}
			profile.record("sourceRead", start)
			start = profile.start()
			var errs int
			tree, errs = parseSourceTree(string(data))
			profile.record("parseGraph", start)
			if errs != 0 {
				b.diagnostics[file+":parse"] = true
				continue
			}
		}
		start = profile.start()
		g := emitGraphFile(fi, tree, b.alloc, bs, idx, b.diagnostics)
		profile.record("bindLower", start)
		start = profile.start()
		if _, err := encodeCandidate(g, "Graph"); err != nil {
			b.diagnostics[file+":"+err.Error()] = true
			continue
		}
		profile.record("preencode", start)
		start = profile.start()
		row, err := d.graphRow(g, roles, e, b.alloc.facts[file])
		profile.record("dependencies", start)
		if err != nil {
			b.diagnostics[file+":"+err.Error()] = true
			continue
		}
		id, err := e.blobID(file)
		if err != nil || wire.MsgStr(g, wire.GraphFieldID) != id {
			return b, fmt.Errorf("graph identity does not bind to path: %s", file)
		}
		if b.manifest.GraphID2Path[id] != "" {
			return b, fmt.Errorf("graph ID collision for %s", file)
		}
		b.manifest.GraphID2Path[id] = displayPath(file)
		if needsForceExport(idx.Files[file]) {
			b.manifest.ForceExportScripts[id] = []string{id}
		}
		row.Scripts = append(row.Scripts, imports[file]...)
		slices.Sort(row.Scripts)
		row.Scripts = slices.Compact(row.Scripts)
		if row.Scripts != nil || row.ComponentItems != nil || len(row.PartialPropItems) != 0 || row.EnumItems != nil || row.EventItems != nil {
			b.manifest.ScriptDepend[id] = row
		}
		b.graphs[file] = g
		if f := b.alloc.facts[file]; f != nil {
			for kind, values := range f.elements {
				if elements[kind] == nil {
					elements[kind] = map[any]bool{}
				}
				for value := range values {
					elements[kind][value] = true
				}
			}
		}
	}
	for kind, values := range elements {
		var ordered []any
		for v := range values {
			ordered = append(ordered, v)
		}
		slices.SortFunc(ordered, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
		data, err := json.Marshal(ordered)
		if err != nil {
			return b, err
		}
		b.manifest.ElementEnumValueIDs[strconv.FormatUint(kind, 10)] = data
	}
	for _, t := range b.alloc.derivedTypes() {
		if err := ids.bind(typeSpace, t.ID, "struct:"+t.Key); err != nil {
			return b, err
		}
	}
	if b.alloc.Exceeded {
		b.diagnostics["ID space exhausted"] = true
	}
	if err := b.validateGraphLinks(); err != nil {
		b.diagnostics["graph-link:"+err.Error()] = true
	}
	b.bindings = ids
	return b, nil
}

func manifestImportTarget(file, target string, idx *ProjectIndex) string {
	name := localImportPath(file, target)
	if idx.Files[name] != nil {
		return name
	}
	return ""
}

func localImportPath(file, target string) string {
	local := strings.TrimPrefix(target, "./Assets/")
	if filepath.IsAbs(target) {
		return ""
	}
	if local == target {
		local = filepath.Join(filepath.Dir(file), target)
	}
	name := filepath.ToSlash(filepath.Clean(local))
	if !filepath.IsLocal(name) || name == "." {
		return ""
	}
	return name
}

// Across both stock corpora every static graph with a listener has a
// self export entry, including graphs that listen only to custom events.
// Instance graphs and static graphs without a listener have no self entry.
func needsForceExport(fi *FileIndex) bool {
	for _, d := range fi.Decls {
		if d.Kind != "graph" || !d.IsStatic {
			continue
		}
		for _, m := range d.Members {
			if m.Kind == "event" {
				return true
			}
		}
	}
	return false
}

func propertyRows(m scriptManifest) []string {
	var out []string
	for graph, row := range m.ScriptDepend {
		for owner, ps := range row.PartialPropItems {
			for _, id := range ps {
				out = append(out, fmt.Sprintf("%s:%s:%d", graph, owner, id))
			}
		}
	}
	slices.Sort(out)
	return out
}

// This verifier validates bound pairs independently of the emitter's type
// resolver. The manifest cannot switch a property to an unrelated owner.
func validatePropertyRows(m scriptManifest, d dependencyIndex) error {
	for graph, row := range m.ScriptDepend {
		for owner, ps := range row.PartialPropItems {
			id, err := strconv.ParseUint(owner, 10, 64)
			if err != nil || strconv.FormatUint(id, 10) != owner {
				return fmt.Errorf("invalid property owner key %q", owner)
			}
			for _, prop := range ps {
				if edge, ok := d.props[prop]; !ok || edge.owner != id {
					return fmt.Errorf("%s: PropID %d does not belong to %d", graph, prop, id)
				}
			}
		}
	}
	return nil
}

func (b *labBundle) writeBundle(output, editorGen string) error {
	if len(b.diagnostics) != 0 {
		return fmt.Errorf("%d unresolved diagnostics", len(b.diagnostics))
	}
	if len(b.graphs) == 0 {
		return fmt.Errorf("empty graph inventory")
	}
	output, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return fmt.Errorf("output path already exists or cannot be verified")
	}
	stage, err := os.MkdirTemp(filepath.Dir(output), ".phase3-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files, err := b.materializeFiles()
	if err != nil {
		return err
	}
	if err := writeBundleFiles(stage, files); err != nil {
		return err
	}
	if err := b.editor.validateOutput(stage, editorGen); err != nil {
		return err
	}
	if current, _, _, err := generation.ReadToolchain(b.editor.profile.Exe); err != nil || current != b.editor.profile.Profile.Toolchain {
		return fmt.Errorf("compiler toolchain changed before write")
	}
	for file, hash := range b.editor.files {
		live, err := generation.HashFileHex(filepath.Join(editorGen, file))
		if err != nil || live != hash {
			return fmt.Errorf("EditorGen changed before write: %s", file)
		}
	}
	for file, hash := range b.sourceDigests {
		live, err := generation.HashFileHex(filepath.Join(b.root, filepath.FromSlash(file)))
		if err != nil || live != hash {
			return fmt.Errorf("source changed before write: %s", file)
		}
	}
	identity := struct {
		Profile string
		Seed    uint64
		Files   map[string]string
		Types   []derivedType
		Sources map[string]string
		Debug   bool `json:"Debug,omitempty"`
	}{b.editor.profile.ProfileHash, b.alloc.SeedEff, b.editor.files, b.alloc.derivedTypes(), b.sourceDigests, b.alloc.debug}
	if err := writeJSON(filepath.Join(stage, "LabGeneration.json"), identity); err != nil {
		return err
	}
	return os.Rename(stage, output)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

func sameElementValues(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for group, raw := range a {
		x, y := elementValueKeys(raw), elementValueKeys(b[group])
		if x == nil || y == nil || !slices.Equal(x, y) {
			return false
		}
	}
	return true
}

func elementValueKeys(raw json.RawMessage) []string {
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, v := range values {
		var scalar any
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		if err := d.Decode(&scalar); err != nil {
			return nil
		}
		switch scalar.(type) {
		case string, json.Number, bool:
		default:
			return nil
		}
		encoded, _ := json.Marshal(scalar)
		result = append(result, string(encoded))
	}
	slices.Sort(result)
	return result
}

func runEmitBundleWithWorkers(assets, compiler, editorGen, output string, debug bool, workers int) error {
	profile := startBundleProfile()
	defer profile.report()
	stopCPU, err := startBundleCPUProfile()
	if err != nil {
		return err
	}
	defer stopCPU()
	start := profile.start()
	editor, err := readEditorSnapshot(compiler, editorGen)
	if err != nil {
		return err
	}
	lib := filepath.Dir(compiler)
	bs, err := loadBuiltinSymbol(filepath.Join(lib, "BuiltinSymbol.json"))
	if err != nil {
		return err
	}
	if err := loadCallables(lib, bs); err != nil {
		return err
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		return err
	}
	profile.record("setup", start)
	idx, err := buildProjectIndex(assets, true, profile, workers)
	if err != nil {
		return err
	}
	b, err := generateBundleMode(idx, assets, bs, editor, roles, debug)
	if err != nil {
		return err
	}
	if len(b.diagnostics) != 0 {
		return newPreviewDiagnostics(b.diagnostics)
	}
	start = profile.start()
	err = b.writeBundle(output, editorGen)
	profile.record("writeValidate", start)
	return err
}

func profileOperandRoles(p *generation.Context) map[string]operandRole {
	out := map[string]operandRole{}
	for name, role := range p.Profile.Roles {
		out[name] = operandRole{Space: role.Space, Position: role.Position}
	}
	return out
}
