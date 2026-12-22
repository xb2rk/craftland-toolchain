package compiler

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

const editorGenLibrary = "EditorGenLib.fcc"

type editorProperty struct {
	owner, id            uint64
	component, name, typ string
	library              string
}

type editorSnapshot struct {
	profile          *generation.Context
	contract         emitterContract
	prefix           []byte
	files            map[string]string
	types            map[string]uint64
	reserved         map[uint64]bool
	props            map[uint64]editorProperty
	enums            map[string]map[string]alloc.EnumValue
	enumBases        map[string]string
	enumStorage      map[string]uint64
	enumTypes        map[uint64]string
	components       map[string]uint64
	events           map[string]loader.ListenerSignature
	graphs           map[string]editorGraph
	graphIDs         map[string]editorGraph
	directory        string
	declarationFiles map[string]*syntax.FileIndex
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

func parseEditorSnapshot(ctx *generation.Context, data, library []byte, dir string) (*editorSnapshot, error) {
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
		enums: map[string]map[string]alloc.EnumValue{}, enumBases: map[string]string{},
		enumStorage: map[string]uint64{}, enumTypes: map[uint64]string{},
		components: map[string]uint64{}, events: map[string]loader.ListenerSignature{},
		graphs: map[string]editorGraph{}, graphIDs: map[string]editorGraph{},
	}
	fi := indexFile(editorGenLibrary, string(library))
	if fi.ParseErrs != 0 {
		return nil, fmt.Errorf("%s: %d syntax errors", editorGenLibrary, fi.ParseErrs)
	}
	e.declarationFiles = map[string]*syntax.FileIndex{editorGenLibrary: fi}
	owners := map[uint64]string{}
	eventNames := map[uint64]string{}
	files := map[string]bool{}
	for _, f := range doc.FileSpaces {
		if !filepath.IsLocal(f.Path) || filepath.Base(f.Path) != f.Path || filepath.Ext(f.Path) != ".fcc" || files[f.Path] {
			return nil, fmt.Errorf("invalid EditorGen library identity %q", f.Path)
		}
		files[f.Path] = true
		module := fi
		if f.Path != editorGenLibrary {
			raw, err := os.ReadFile(filepath.Join(dir, f.Path))
			if err != nil {
				return nil, fmt.Errorf("pair EditorGen library %s: %w", f.Path, err)
			}
			module = indexFile(f.Path, string(raw))
			if module.ParseErrs != 0 {
				return nil, fmt.Errorf("%s: %d syntax errors", f.Path, module.ParseErrs)
			}
			e.files[f.Path] = digestHex(raw)
			e.declarationFiles[f.Path] = module
		}
		declarations, err := editorFileDeclarations(module)
		if err != nil {
			return nil, err
		}
		if err := e.pairGraphDeclarations(f.Path, declarations.graphs, f.Symbol.Graphs); err != nil {
			return nil, err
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
				typ := declarations.members[c.Name][p.Name]
				if p.ID == 0 || typ == "" || seen[p.Name] || e.props[p.ID].id != 0 {
					return nil, fmt.Errorf("invalid EditorGen property %s.%s (%d)", c.Name, p.Name, p.ID)
				}
				e.props[p.ID] = editorProperty{c.ID, p.ID, c.Name, p.Name, typ, f.Path}
				seen[p.Name] = true
				e.reserved[p.ID] = true
			}
		}
		for _, n := range f.Symbol.Enums {
			if err := e.addType(n.Name, uint64(n.ID)); err != nil {
				return nil, err
			}
			// Positive generated enums can carry their values in the pinned
			// declaration even when the symbol mirror has only the type ID.
			if n.ID >= 0 {
				d, declared := declarations.enums[n.Name]
				if len(n.Items) != 0 || !declared {
					continue
				}
				resourceKey := strings.HasPrefix(n.Name, "EResKey")
				values, kind, ok := carrier.DecodeEnumValues(d)
				if !ok || (resourceKey && kind != scalarString) {
					continue
				}
				items := map[string]alloc.EnumValue{}
				for _, v := range values {
					if v.Name == "" || items[v.Name].Name != "" || (resourceKey && v.Str == "") {
						items = nil
						break
					}
					items[v.Name] = v
				}
				if len(items) > 0 {
					id := uint64(n.ID)
					if old := e.enumTypes[id]; old != "" && old != n.Name {
						return nil, fmt.Errorf("ambiguous EditorGen enum %d", id)
					}
					e.enums[editorSymbolSite(f.Path, n.Name)] = items
					base := carrier.EnumBaseName(d)
					e.enumBases[n.Name] = base
					if base == "" {
						e.enumStorage[n.Name] = kind
					}
					e.enumTypes[id] = n.Name
				}
				continue
			}
			items := map[string]alloc.EnumValue{}
			duplicates := map[string]bool{}
			for _, item := range n.Items {
				if !declarations.enumMembers[n.Name][item.Name] {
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
					items[item.Name] = alloc.EnumValue{Name: item.Name, Str: s, IsString: true}
				case len(item.Value) > 0 && item.Value[0] != 'n' && json.Unmarshal(item.Value, &i) == nil:
					items[item.Name] = alloc.EnumValue{Name: item.Name, Integer: i}
				}
			}
			for name := range duplicates {
				delete(items, name)
			}
			if len(items) > 0 {
				e.enums[editorSymbolSite(f.Path, n.Name)] = items
				e.enumBases[n.Name] = carrier.EnumBaseName(declarations.enums[n.Name])
			}
		}
		for _, n := range f.Symbol.Events {
			id := uint64(n.ID)
			e.reserved[id] = true
			d, found := declarations.events[n.Name]
			if n.ID <= 0 || !found || e.events[editorSymbolSite(f.Path, n.Name)].ID != 0 || eventNames[id] != "" {
				return nil, fmt.Errorf("unpaired EditorGen event %s (%d)", n.Name, n.ID)
			}
			for _, p := range d.Params {
				if p.Name == "" || p.Type == "" {
					return nil, fmt.Errorf("unpaired EditorGen parameter for %s", n.Name)
				}
			}
			e.events[editorSymbolSite(f.Path, n.Name)] = loader.ListenerSignature{Module: f.Path, ID: id, Params: d.Params, Platform: d.Platform}
			eventNames[id] = n.Name
		}
		for _, n := range f.Symbol.APIs {
			e.reserved[uint64(n.ID)] = true
		}
	}
	return e, nil
}

type editorDeclarations struct {
	members     map[string]map[string]string
	enumMembers map[string]map[string]bool
	enums       map[string]syntax.Decl
	events      map[string]syntax.Decl
	graphs      map[string]syntax.Decl
}

func editorFileDeclarations(fi *syntax.FileIndex) (editorDeclarations, error) {
	result := editorDeclarations{
		members: map[string]map[string]string{}, enumMembers: map[string]map[string]bool{},
		enums: map[string]syntax.Decl{}, events: map[string]syntax.Decl{}, graphs: map[string]syntax.Decl{},
	}
	for _, d := range fi.Decls {
		if d.Kind == "graph" && d.IsStatic {
			if _, exists := result.graphs[d.Name]; exists {
				return result, fmt.Errorf("ambiguous EditorGen graph %s", d.Name)
			}
			result.graphs[d.Name] = d
		}
		if d.Kind == "event" {
			if _, exists := result.events[d.Name]; exists {
				return result, fmt.Errorf("ambiguous EditorGen event %s", d.Name)
			}
			result.events[d.Name] = d
		}
		if d.Kind == "enum" {
			result.enums[d.Name] = d
			fields := map[string]bool{}
			for _, m := range d.Members {
				if m.Kind == "enum-member" {
					fields[m.Name] = true
				}
			}
			result.enumMembers[d.Name] = fields
		}
		if d.Kind != "component" {
			continue
		}
		if result.members[d.Name] != nil {
			return result, fmt.Errorf("ambiguous EditorGen component %s", d.Name)
		}
		result.members[d.Name] = map[string]string{}
		for _, m := range d.Members {
			if m.Kind != "field" {
				continue
			}
			if m.Name == "" || m.TypeText == "" || result.members[d.Name][m.Name] != "" {
				return result, fmt.Errorf("invalid EditorGen field %s.%s", d.Name, m.Name)
			}
			result.members[d.Name][m.Name] = m.TypeText
		}
	}
	return result, nil
}

func (e *editorSnapshot) addType(name string, id uint64) error {
	if id == 0 || name == "" || (e.types[name] != 0 && e.types[name] != id) {
		return fmt.Errorf("invalid EditorGen type %q (%d)", name, id)
	}
	e.types[name] = id
	e.reserved[id] = true
	return nil
}

func editorSymbolSite(file, name string) string { return file + "\x00" + name }

func editorSymbolName(site string) string {
	_, name, _ := strings.Cut(site, "\x00")
	return name
}

func (e *editorSnapshot) findProp(library, owner, name string) (editorProperty, bool) {
	var found editorProperty
	for _, p := range e.props {
		if (library == "" || p.library == library) && p.name == name && (p.component == owner || e.profile.OwnerMatches(p.owner, owner)) {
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
