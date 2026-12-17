package compiler

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/generation"
)

const editorGenLibrary = "EditorGenLib.fcc"

type editorProperty struct {
	owner, id            uint64
	component, name, typ string
}

type editorSnapshot struct {
	profile     *generation.Context
	contract    emitterContract
	prefix      []byte
	files       map[string]string
	types       map[string]uint64
	reserved    map[uint64]bool
	props       map[uint64]editorProperty
	enums       map[string]map[string]enumValue
	enumBases   map[string]string
	enumStorage map[string]uint64
	enumTypes   map[uint64]string
	components  map[string]uint64
	events      map[string]listenerSignature
	graphs      map[string]editorGraph
	graphIDs    map[string]editorGraph
	libraries   []string
	directory   string
}

func (e *editorSnapshot) validateOutput(dir, editorGen string) error {
	paired := generation.EditorDeclarations{
		Components: make(map[uint64]string, len(e.components)),
		Enums:      e.enumTypes,
		Events:     make(map[uint64]string, len(e.events)),
		Properties: make(generation.PartialFields, len(e.props)),
	}
	for name, id := range e.components {
		paired.Components[id] = name
	}
	for name, event := range e.events {
		paired.Events[event.id] = name
	}
	for id, prop := range e.props {
		paired.Properties[id] = generation.PartialField{Owner: prop.owner, Component: prop.component, Name: prop.name}
	}
	return generation.ValidateGenerationBindingsWithEditor(dir, editorGen, e.profile, paired)
}

type editorSymbols struct {
	NameSpace struct {
		Name    string
		UIDSeed uint64
	}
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
			Enums []struct {
				ID    int64
				Name  string
				Items []struct {
					Name  string
					Value json.RawMessage
				}
			}
			Events, APIs []struct {
				ID   int64
				Name string
			}
			Graphs []editorGraphSymbol
		}
	}
}

func readEditorSnapshot(exe, dir string) (*editorSnapshot, error) {
	ctx, contract, err := compilerContract(exe, dir)
	if err != nil {
		return nil, err
	}
	return loadEditorSnapshot(ctx, contract, dir)
}

func loadEditorSnapshot(ctx *generation.Context, contract emitterContract, dir string) (*editorSnapshot, error) {
	file := filepath.Join(dir, generation.EditorGenSymbolName)
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	s, v := generation.SymbolFingerprintParts(data)
	if s != ctx.Symbol.Stable || v != ctx.Symbol.Volatile {
		return nil, fmt.Errorf("EditorGen symbol changed while pairing")
	}
	library, err := os.ReadFile(filepath.Join(dir, editorGenLibrary))
	if err != nil {
		return nil, err
	}
	e, err := parseEditorSnapshot(ctx, data, library)
	if err != nil {
		return nil, err
	}
	e.directory = dir
	e.contract = contract
	for _, file := range e.libraries {
		if file == editorGenLibrary {
			continue
		}
		digest, err := generation.HashFileHex(filepath.Join(dir, file))
		if err != nil {
			return nil, fmt.Errorf("pair EditorGen library %s: %w", file, err)
		}
		e.files[file] = digest
	}
	for name, digest := range e.files {
		verified, err := generation.HashFileHex(filepath.Join(dir, name))
		if err != nil || verified != digest {
			return nil, fmt.Errorf("EditorGen input changed while pairing: %s", name)
		}
	}
	return e, nil
}

func parseEditorSnapshot(ctx *generation.Context, data, library []byte) (*editorSnapshot, error) {
	var doc editorSymbols
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	prefix, err := base64.StdEncoding.Strict().DecodeString(doc.NameSpace.Name)
	if err != nil || len(prefix) == 0 || len(prefix)%3 != 0 || doc.NameSpace.UIDSeed != ctx.Symbol.Seed {
		return nil, fmt.Errorf("invalid EditorGen namespace or seed")
	}
	e := &editorSnapshot{
		profile: ctx, prefix: prefix, files: map[string]string{generation.EditorGenSymbolName: digestHex(data), editorGenLibrary: digestHex(library)},
		types: map[string]uint64{}, reserved: map[uint64]bool{}, props: map[uint64]editorProperty{},
		enums: map[string]map[string]enumValue{}, enumBases: map[string]string{},
		enumStorage: map[string]uint64{}, enumTypes: map[uint64]string{},
		components: map[string]uint64{}, events: map[string]listenerSignature{},
		graphs: map[string]editorGraph{}, graphIDs: map[string]editorGraph{},
	}
	fi := indexFile(editorGenLibrary, string(library))
	if fi.ParseErrs != 0 {
		return nil, fmt.Errorf("%s: %d syntax errors", editorGenLibrary, fi.ParseErrs)
	}
	members := map[string]map[string]string{}
	editorEnums := map[string]map[string]bool{}
	sourceEnums := map[string]Decl{}
	sourceEvents := map[string]Decl{}
	sourceGraphs := map[string]Decl{}
	for _, d := range fi.Decls {
		if d.Kind == "graph" && d.IsStatic {
			if _, exists := sourceGraphs[d.Name]; exists {
				return nil, fmt.Errorf("ambiguous EditorGen graph %s", d.Name)
			}
			sourceGraphs[d.Name] = d
		}
		if d.Kind == "event" {
			if _, exists := sourceEvents[d.Name]; exists {
				return nil, fmt.Errorf("ambiguous EditorGen event %s", d.Name)
			}
			sourceEvents[d.Name] = d
		}
		if d.Kind == "enum" {
			sourceEnums[d.Name] = d
			fields := map[string]bool{}
			for _, m := range d.Members {
				if m.Kind == "enum-member" {
					fields[m.Name] = true
				}
			}
			editorEnums[d.Name] = fields
		}
		if d.Kind != "component" {
			continue
		}
		if members[d.Name] != nil {
			return nil, fmt.Errorf("ambiguous EditorGen component %s", d.Name)
		}
		members[d.Name] = map[string]string{}
		for _, m := range d.Members {
			if m.Kind != "field" {
				continue
			}
			if m.Name == "" || m.TypeText == "" || members[d.Name][m.Name] != "" {
				return nil, fmt.Errorf("invalid EditorGen field %s.%s", d.Name, m.Name)
			}
			members[d.Name][m.Name] = m.TypeText
		}
	}
	owners := map[uint64]string{}
	eventNames := map[uint64]string{}
	files := map[string]bool{}
	for _, f := range doc.FileSpaces {
		if !filepath.IsLocal(f.Path) || filepath.Base(f.Path) != f.Path || filepath.Ext(f.Path) != ".fcc" || files[f.Path] {
			return nil, fmt.Errorf("invalid EditorGen library identity %q", f.Path)
		}
		files[f.Path] = true
		e.libraries = append(e.libraries, f.Path)
		if f.Path == editorGenLibrary {
			if err := e.pairGraphDeclarations(f.Path, sourceGraphs, f.Symbol.Graphs); err != nil {
				return nil, err
			}
		}
		for _, c := range f.Symbol.Components {
			if err := e.addType(c.Name, c.ID); err != nil {
				return nil, err
			}
			if previous, exists := owners[c.ID]; exists && previous != c.Name {
				return nil, fmt.Errorf("ambiguous EditorGen owner %d", c.ID)
			}
			owners[c.ID] = c.Name
			e.components[c.Name] = c.ID
			seen := map[string]bool{}
			for _, p := range c.Props {
				typ := members[c.Name][p.Name]
				if f.Path != editorGenLibrary || p.ID == 0 || typ == "" || seen[p.Name] || e.props[p.ID].id != 0 {
					return nil, fmt.Errorf("invalid EditorGen property %s.%s (%d)", c.Name, p.Name, p.ID)
				}
				e.props[p.ID] = editorProperty{c.ID, p.ID, c.Name, p.Name, typ}
				seen[p.Name] = true
				e.reserved[p.ID] = true
			}
		}
		for _, n := range f.Symbol.Enums {
			if err := e.addType(n.Name, uint64(n.ID)); err != nil {
				return nil, err
			}
			if f.Path != editorGenLibrary {
				continue
			}
			// Positive generated enums can carry their values in the pinned
			// declaration even when the symbol mirror has only the type ID.
			if n.ID >= 0 {
				d, declared := sourceEnums[n.Name]
				if len(n.Items) != 0 || !declared {
					continue
				}
				resourceKey := strings.HasPrefix(n.Name, "EResKey")
				values, kind, ok := enumValues(d)
				if !ok || (resourceKey && kind != scalarString) {
					continue
				}
				items := map[string]enumValue{}
				for _, v := range values {
					if v.name == "" || items[v.name].name != "" || (resourceKey && v.str == "") {
						items = nil
						break
					}
					items[v.name] = v
				}
				if len(items) > 0 {
					id := uint64(n.ID)
					if old := e.enumTypes[id]; old != "" && old != n.Name {
						return nil, fmt.Errorf("ambiguous EditorGen enum %d", id)
					}
					e.enums[n.Name] = items
					e.enumBases[n.Name] = d.ElementType
					if d.ElementType == "" {
						e.enumStorage[n.Name] = kind
					}
					e.enumTypes[id] = n.Name
				}
				continue
			}
			items := map[string]enumValue{}
			duplicates := map[string]bool{}
			for _, item := range n.Items {
				if !editorEnums[n.Name][item.Name] {
					continue
				}
				if _, exists := items[item.Name]; exists {
					duplicates[item.Name] = true
					continue
				}
				var s string
				var i int64
				switch {
				case len(item.Value) > 0 && item.Value[0] == '"' && json.Unmarshal(item.Value, &s) == nil:
					items[item.Name] = enumValue{name: item.Name, str: s, isString: true}
				case len(item.Value) > 0 && item.Value[0] != 'n' && json.Unmarshal(item.Value, &i) == nil:
					items[item.Name] = enumValue{name: item.Name, integer: i}
				}
			}
			for name := range duplicates {
				delete(items, name)
			}
			if len(items) > 0 {
				e.enums[n.Name] = items
				e.enumBases[n.Name] = sourceEnums[n.Name].ElementType
			}
		}
		for _, n := range f.Symbol.Events {
			id := uint64(n.ID)
			e.reserved[id] = true
			if f.Path != editorGenLibrary {
				continue
			}
			d, found := sourceEvents[n.Name]
			if n.ID <= 0 || !found || e.events[n.Name].id != 0 || eventNames[id] != "" {
				return nil, fmt.Errorf("unpaired EditorGen event %s (%d)", n.Name, n.ID)
			}
			for _, p := range d.Params {
				if p.Name == "" || p.Type == "" {
					return nil, fmt.Errorf("unpaired EditorGen parameter for %s", n.Name)
				}
			}
			e.events[n.Name] = listenerSignature{module: f.Path, id: id, params: d.Params}
			eventNames[id] = n.Name
		}
		for _, n := range f.Symbol.APIs {
			e.reserved[uint64(n.ID)] = true
		}
	}
	return e, nil
}

func (e *editorSnapshot) addType(name string, id uint64) error {
	if id == 0 || name == "" || (e.types[name] != 0 && e.types[name] != id) {
		return fmt.Errorf("invalid EditorGen type %q (%d)", name, id)
	}
	e.types[name] = id
	e.reserved[id] = true
	return nil
}

func (e *editorSnapshot) findProp(owner, name string) (editorProperty, bool) {
	var found editorProperty
	for _, p := range e.props {
		if p.name == name && (p.component == owner || e.profile.OwnerMatches(p.owner, owner)) {
			if found.id != 0 {
				return editorProperty{}, false
			}
			found = p
		}
	}
	return found, found.id != 0
}

func (e *editorSnapshot) blobID(file string) (string, error) {
	if !filepath.IsLocal(file) || strings.Contains(file, "\\") || file == "." {
		return "", fmt.Errorf("non-local source path %q", file)
	}
	id := base64.StdEncoding.EncodeToString(append(append([]byte(nil), e.prefix...), displayPath(file)...))
	if filepath.Base(id) != id || !filepath.IsLocal(id) || generation.BlobSourcePath(id) != displayPath(file) {
		return "", fmt.Errorf("unrepresentable graph ID for %q", file)
	}
	return id, nil
}

func digestHex(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
