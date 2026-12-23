package toolchain

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler2/internal/source"
)

// EditorGen file names. The symbol file is the identity authority;
// the .fcc libraries are declarations the frontend parses later.
const (
	EditorSymbolName = "EditorGenSymbol.json"
	EditorLibrary    = "EditorGenLib.fcc"
)

// Site identifies one EditorGen declaration by (file, name) with a
// struct key — never a concatenated string.
type Site struct {
	File string
	Name string
}

// EditorProp is one EditorGen component property identity.
type EditorProp struct {
	Name string
	ID   uint64
}

// EditorComponent is one EditorGen component declaration identity.
type EditorComponent struct {
	Site  Site
	ID    uint64
	Props []EditorProp // declaration order as mirrored
}

// EditorProperty is one flat property registration (by prop ID).
type EditorProperty struct {
	Library   string
	Component string
	Name      string
	ID        uint64
	OwnerID   uint64
}

// EditorEnum is one EditorGen enum identity. ID may be negative for
// generated resource enums; Items are the mirrored raw values.
type EditorEnum struct {
	Site  Site
	ID    int64
	Items []EnumItem
}

// EditorEvent is one EditorGen event identity.
type EditorEvent struct {
	Site Site
	ID   uint64
}

// GraphMember is one named graph member (prop or func) registration.
type GraphMember struct {
	Name string
	ID   string
}

// EditorGraph is one externally registered graph (EditorGen graph).
type EditorGraph struct {
	Site  Site
	ID    string
	Props []GraphMember
	Funcs []GraphMember
}

type propKey struct {
	library   string
	component string
	name      string
}

// EditorSnapshot is the parsed EditorGen identity tables for one
// project. It is built exclusively from source.Manager bytes — this
// package never re-reads EditorGen files from disk.
type EditorSnapshot struct {
	Seed   uint64 // UIDSeed: allocator seed floor reference
	Prefix []byte // decoded namespace prefix (graph ID construction)

	Components map[Site]EditorComponent
	// ComponentByName holds the site only when the name is
	// unambiguous across files.
	ComponentByName map[string]Site
	PropsByID       map[uint64]EditorProperty

	Enums  map[Site]EditorEnum
	Events map[Site]EditorEvent
	Graphs map[Site]EditorGraph
	// GraphByID resolves registration ID -> graph (unambiguous).
	GraphByID map[string]EditorGraph
	// Tuples maps site -> tuple type ID.
	Tuples map[Site]uint64
	// APIs maps site -> reserved API ID when the symbol carries any.
	APIs map[Site]uint64

	// Reserved is every numeric ID owned by EditorGen (allocator
	// must never hand these out).
	Reserved map[uint64]bool

	// Files maps paired EditorGen file path -> Manager digest
	// (symbol file plus every library listed in FileSpaces).
	Files map[string]string
	// Sources holds the Manager files behind Files (no copies).
	Sources map[string]*source.File

	// SemanticDigest is the canonical hash of the parsed meaning:
	// identity tables (volatile registration IDs excluded) plus the
	// paired source digests. See computeSemanticDigest.
	SemanticDigest string

	propIndex map[propKey]EditorProperty
}

// FindProp resolves a property by (library, component, property) in
// O(1). Library may be "" to match any library when unambiguous is
// not guaranteed — callers that pass "" get the first deterministic
// match by sorted library order, so results never depend on map
// iteration.
func (e *EditorSnapshot) FindProp(library, component, name string) (EditorProperty, bool) {
	if e == nil {
		return EditorProperty{}, false
	}
	if library != "" {
		p, ok := e.propIndex[propKey{library, component, name}]
		return p, ok
	}
	// Deterministic any-library fallback: scan sorted libraries.
	libs := make([]string, 0, 8)
	seen := map[string]bool{}
	for k := range e.propIndex {
		if k.component == component && k.name == name && !seen[k.library] {
			seen[k.library] = true
			libs = append(libs, k.library)
		}
	}
	if len(libs) == 0 {
		return EditorProperty{}, false
	}
	sort.Strings(libs)
	return e.propIndex[propKey{libs[0], component, name}], true
}

// PropByID resolves a property registration by its numeric ID.
func (e *EditorSnapshot) PropByID(id uint64) (EditorProperty, bool) {
	if e == nil {
		return EditorProperty{}, false
	}
	p, ok := e.PropsByID[id]
	return p, ok
}

// --- raw EditorGenSymbol.json shapes (stock) ---

type editorDoc struct {
	NameSpace struct {
		Name    string
		UIDSeed flexUint
	}
	FileSpaces []editorSpace
}

type editorSpace struct {
	Path   string
	Symbol editorSpaceSymbol
}

type editorSpaceSymbol struct {
	Components []editorComponentJSON
	Enums      []editorEnumJSON
	Events     []editorNamedJSON
	APIs       []editorNamedJSON
	Graphs     []editorGraphJSON
	Tuples     []editorNamedJSON
}

type editorComponentJSON struct {
	ID    flexInt64
	Name  string
	Props []editorPropJSON
}

type editorPropJSON struct {
	ID   flexInt64
	Name string
}

type editorEnumJSON struct {
	ID    flexInt64
	Name  string
	Items []enumItemJSON
}

type editorNamedJSON struct {
	ID   flexInt64
	Name string
}

type editorGraphJSON struct {
	ID    flexStringID
	Name  string
	Props []editorMemberJSON
	Funcs []editorMemberJSON
}

type editorMemberJSON struct {
	ID   flexStringID
	Name string
}

// loadEditor parses the EditorGen identity tables from Manager bytes.
//
// Fail-closed rules (each mirrors a stock pairing invariant): the
// symbol file must exist in the Manager; every listed library must
// exist in the Manager; names/IDs must be unique within their space;
// property IDs are globally unique registrations. Enum *items* are
// the one tolerated duplication: a duplicated item name drops that
// enum's item list (the .fcc declaration re-supplies values at
// resolve time), matching stock mirrors that carry redundant rows.
func loadEditor(mgr *source.Manager) (*EditorSnapshot, error) {
	sym, ok := mgr.GetEditorGen(EditorSymbolName)
	if !ok {
		return nil, fmt.Errorf("toolchain: EditorGen symbol %q missing from source manager", EditorSymbolName)
	}
	var doc editorDoc
	if err := json.Unmarshal(sym.Bytes, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse %s: %w", EditorSymbolName, err)
	}
	prefix, err := base64.StdEncoding.Strict().DecodeString(doc.NameSpace.Name)
	if err != nil || len(prefix) == 0 || len(prefix)%3 != 0 {
		return nil, fmt.Errorf("toolchain: invalid EditorGen namespace")
	}
	seed := uint64(doc.NameSpace.UIDSeed)
	if seed == 0 || seed > (uint64(1)<<53)-1 {
		return nil, fmt.Errorf("toolchain: invalid EditorGen UIDSeed %d", seed)
	}

	e := &EditorSnapshot{
		Seed:            seed,
		Prefix:          append([]byte(nil), prefix...),
		Components:      map[Site]EditorComponent{},
		ComponentByName: map[string]Site{},
		PropsByID:       map[uint64]EditorProperty{},
		Enums:           map[Site]EditorEnum{},
		Events:          map[Site]EditorEvent{},
		Graphs:          map[Site]EditorGraph{},
		GraphByID:       map[string]EditorGraph{},
		Tuples:          map[Site]uint64{},
		APIs:            map[Site]uint64{},
		Reserved:        map[uint64]bool{},
		Files:           map[string]string{EditorSymbolName: sym.Digest},
		Sources:         map[string]*source.File{EditorSymbolName: sym},
		propIndex:       map[propKey]EditorProperty{},
	}
	componentNameOwner := map[string]Site{} // name -> site (ambiguity detection)
	propIDOwner := map[uint64]string{}      // prop id -> "comp.prop"
	eventIDOwner := map[uint64]string{}     // event id -> name
	graphIDOwner := map[string]string{}     // graph id -> name
	tupleNameOwner := map[string]Site{}

	for _, space := range doc.FileSpaces {
		lib := strings.ReplaceAll(space.Path, "\\", "/")
		if !filepath.IsLocal(lib) || filepath.Base(lib) != lib || !strings.EqualFold(filepath.Ext(lib), ".fcc") {
			return nil, fmt.Errorf("toolchain: invalid EditorGen library path %q", space.Path)
		}
		if _, dup := e.Files[lib]; dup && lib != EditorSymbolName {
			return nil, fmt.Errorf("toolchain: duplicate EditorGen library %q", lib)
		}
		srcFile, ok := mgr.GetEditorGen(lib)
		if !ok {
			return nil, fmt.Errorf("toolchain: paired EditorGen library %q missing from source manager", lib)
		}
		e.Files[lib] = srcFile.Digest
		e.Sources[lib] = srcFile
		symSpace := space.Symbol

		// Components + props.
		for _, c := range symSpace.Components {
			if c.Name == "" || c.ID <= 0 {
				return nil, fmt.Errorf("toolchain: invalid EditorGen component %q (%d) in %s", c.Name, int64(c.ID), lib)
			}
			site := Site{File: lib, Name: c.Name}
			if _, dup := e.Components[site]; dup {
				return nil, fmt.Errorf("toolchain: duplicate EditorGen component %s.%s", lib, c.Name)
			}
			comp := EditorComponent{Site: site, ID: uint64(c.ID)}
			seenPropName := map[string]bool{}
			for _, p := range c.Props {
				if p.Name == "" || p.ID <= 0 {
					return nil, fmt.Errorf("toolchain: invalid EditorGen prop %s.%s (%d)", c.Name, p.Name, int64(p.ID))
				}
				if seenPropName[p.Name] {
					return nil, fmt.Errorf("toolchain: duplicate EditorGen prop %s.%s", c.Name, p.Name)
				}
				seenPropName[p.Name] = true
				pid := uint64(p.ID)
				if owner, dup := propIDOwner[pid]; dup {
					return nil, fmt.Errorf("toolchain: EditorGen prop ID %d claimed by both %s and %s.%s", pid, owner, c.Name, p.Name)
				}
				propIDOwner[pid] = c.Name + "." + p.Name
				comp.Props = append(comp.Props, EditorProp{Name: p.Name, ID: pid})
				prop := EditorProperty{Library: lib, Component: c.Name, Name: p.Name, ID: pid, OwnerID: comp.ID}
				e.PropsByID[pid] = prop
				e.propIndex[propKey{lib, c.Name, p.Name}] = prop
				e.Reserved[pid] = true
			}
			e.Components[site] = comp
			e.Reserved[comp.ID] = true
			if prev, exists := componentNameOwner[c.Name]; exists && prev != site {
				delete(e.ComponentByName, c.Name) // ambiguous by name
			} else {
				componentNameOwner[c.Name] = site
				e.ComponentByName[c.Name] = site
			}
		}

		// Enums.
		for _, en := range symSpace.Enums {
			if en.Name == "" {
				return nil, fmt.Errorf("toolchain: invalid EditorGen enum in %s", lib)
			}
			site := Site{File: lib, Name: en.Name}
			if _, dup := e.Enums[site]; dup {
				return nil, fmt.Errorf("toolchain: duplicate EditorGen enum %s.%s", lib, en.Name)
			}
			def := EditorEnum{Site: site, ID: int64(en.ID)}
			seenItem := map[string]bool{}
			ambiguousItems := false
			for _, it := range en.Items {
				if seenItem[it.Name] {
					ambiguousItems = true
					break
				}
				seenItem[it.Name] = true
				def.Items = append(def.Items, EnumItem{Name: it.Name, Value: canonicalJSONToken(it.Value)})
			}
			if ambiguousItems {
				def.Items = nil
			}
			e.Enums[site] = def
			if en.ID > 0 {
				e.Reserved[uint64(en.ID)] = true
			}
		}

		// Events.
		for _, ev := range symSpace.Events {
			if ev.Name == "" || ev.ID <= 0 {
				return nil, fmt.Errorf("toolchain: invalid EditorGen event %q (%d) in %s", ev.Name, int64(ev.ID), lib)
			}
			site := Site{File: lib, Name: ev.Name}
			if _, dup := e.Events[site]; dup {
				return nil, fmt.Errorf("toolchain: duplicate EditorGen event %s.%s", lib, ev.Name)
			}
			id := uint64(ev.ID)
			if owner, dup := eventIDOwner[id]; dup && owner != ev.Name {
				return nil, fmt.Errorf("toolchain: EditorGen event ID %d claimed by both %s and %s", id, owner, ev.Name)
			}
			eventIDOwner[id] = ev.Name
			e.Events[site] = EditorEvent{Site: site, ID: id}
			e.Reserved[id] = true
		}

		// APIs (reserved only; present in some symbol shapes).
		for _, a := range symSpace.APIs {
			if a.Name == "" || a.ID <= 0 {
				return nil, fmt.Errorf("toolchain: invalid EditorGen API %q (%d) in %s", a.Name, int64(a.ID), lib)
			}
			e.APIs[Site{File: lib, Name: a.Name}] = uint64(a.ID)
			e.Reserved[uint64(a.ID)] = true
		}

		// Tuples.
		for _, tp := range symSpace.Tuples {
			if tp.Name == "" || tp.ID <= 0 {
				return nil, fmt.Errorf("toolchain: invalid EditorGen tuple %q (%d) in %s", tp.Name, int64(tp.ID), lib)
			}
			site := Site{File: lib, Name: tp.Name}
			if _, dup := e.Tuples[site]; dup {
				return nil, fmt.Errorf("toolchain: duplicate EditorGen tuple %s.%s", lib, tp.Name)
			}
			e.Tuples[site] = uint64(tp.ID)
			e.Reserved[uint64(tp.ID)] = true
			if prev, exists := tupleNameOwner[tp.Name]; exists && prev != site {
				// Same tuple name in two libraries: site-keyed map
				// stays authoritative; no by-name shortcut is kept.
				delete(tupleNameOwner, tp.Name)
			} else {
				tupleNameOwner[tp.Name] = site
			}
		}

		// Graphs.
		for _, g := range symSpace.Graphs {
			if g.Name == "" || g.ID == "" {
				return nil, fmt.Errorf("toolchain: invalid EditorGen graph %q in %s", g.Name, lib)
			}
			site := Site{File: lib, Name: g.Name}
			if _, dup := e.Graphs[site]; dup {
				return nil, fmt.Errorf("toolchain: duplicate EditorGen graph %s.%s", lib, g.Name)
			}
			if owner, dup := graphIDOwner[string(g.ID)]; dup && owner != g.Name {
				return nil, fmt.Errorf("toolchain: EditorGen graph ID %q claimed by both %s and %s", string(g.ID), owner, g.Name)
			}
			graphIDOwner[string(g.ID)] = g.Name
			graph := EditorGraph{Site: site, ID: string(g.ID)}
			seenM := map[string]bool{}
			for _, m := range g.Props {
				if m.Name == "" || m.ID == "" || seenM["p:"+m.Name] {
					return nil, fmt.Errorf("toolchain: invalid EditorGen graph prop %s.%s", g.Name, m.Name)
				}
				seenM["p:"+m.Name] = true
				graph.Props = append(graph.Props, GraphMember{Name: m.Name, ID: string(m.ID)})
			}
			for _, m := range g.Funcs {
				if m.Name == "" || m.ID == "" || seenM["f:"+m.Name] {
					return nil, fmt.Errorf("toolchain: invalid EditorGen graph func %s.%s", g.Name, m.Name)
				}
				seenM["f:"+m.Name] = true
				graph.Funcs = append(graph.Funcs, GraphMember{Name: m.Name, ID: string(m.ID)})
			}
			e.Graphs[site] = graph
			e.GraphByID[graph.ID] = graph
		}
	}

	e.SemanticDigest = e.computeSemanticDigest()
	return e, nil
}

// isVolatileEnum reports whether an EditorGen enum's ID is rerolled
// by Studio on every regeneration (resource enums). Their *names*
// and item values are semantic; the numeric ID is not.
func isVolatileEnum(name string) bool { return strings.HasPrefix(name, "ERes") }

// isVolatileGraph reports whether a graph registration ID rerolls
// per regeneration. Stock uses exactly one such graph, named "Res",
// whose registration ID carries the volatile suffix.
func isVolatileGraph(name string) bool { return name == "Res" }

// computeSemanticDigest hashes the parsed meaning of EditorGen:
// identity tables in canonical order, with volatile registration IDs
// excluded (structure kept, ID dropped), plus the paired source
// digests. Two symbol files that parse to the same tables always
// produce the same digest, however Studio formatted or regenerated
// them; any semantic change (new component, renumbered prop,
// changed declaration source) changes it fail-closed.
func (e *EditorSnapshot) computeSemanticDigest() string {
	var d digestBuilder
	d.str("compiler2/editor-semantic/v1")
	d.num(e.Seed)
	d.str(hex.EncodeToString(e.Prefix))

	// Components (sorted by site, props sorted by name).
	compSites := sortedSites(e.Components)
	d.num(uint64(len(compSites)))
	for _, site := range compSites {
		c := e.Components[site]
		d.str(site.File)
		d.str(site.Name)
		d.num(c.ID)
		props := append([]EditorProp(nil), c.Props...)
		sort.Slice(props, func(i, j int) bool { return props[i].Name < props[j].Name })
		d.num(uint64(len(props)))
		for _, p := range props {
			d.str(p.Name)
			d.num(p.ID)
		}
	}

	// Enums (volatile IDs excluded).
	enumSites := sortedSites(e.Enums)
	d.num(uint64(len(enumSites)))
	for _, site := range enumSites {
		en := e.Enums[site]
		d.str(site.File)
		d.str(site.Name)
		if isVolatileEnum(site.Name) {
			d.str("<volatile>")
		} else {
			d.num64(en.ID)
		}
		items := append([]EnumItem(nil), en.Items...)
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		d.num(uint64(len(items)))
		for _, it := range items {
			d.str(it.Name)
			d.str(it.Value)
		}
	}

	// Events.
	eventSites := sortedSites(e.Events)
	d.num(uint64(len(eventSites)))
	for _, site := range eventSites {
		d.str(site.File)
		d.str(site.Name)
		d.num(e.Events[site].ID)
	}

	// Graphs (volatile registration ID excluded for "Res").
	graphSites := sortedSites(e.Graphs)
	d.num(uint64(len(graphSites)))
	for _, site := range graphSites {
		g := e.Graphs[site]
		d.str(site.File)
		d.str(site.Name)
		if isVolatileGraph(site.Name) {
			d.str("<volatile>")
		} else {
			d.str(g.ID)
		}
		writeMembers := func(ms []GraphMember) {
			sorted := append([]GraphMember(nil), ms...)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
			d.num(uint64(len(sorted)))
			for _, mm := range sorted {
				d.str(mm.Name)
				d.str(mm.ID)
			}
		}
		writeMembers(g.Props)
		writeMembers(g.Funcs)
	}

	// Tuples and APIs.
	tupleSites := sortedSites(e.Tuples)
	d.num(uint64(len(tupleSites)))
	for _, site := range tupleSites {
		d.str(site.File)
		d.str(site.Name)
		d.num(e.Tuples[site])
	}
	apiSites := sortedSites(e.APIs)
	d.num(uint64(len(apiSites)))
	for _, site := range apiSites {
		d.str(site.File)
		d.str(site.Name)
		d.num(e.APIs[site])
	}

	// Paired declaration source digests (the .fcc text is semantic
	// input for resolve). The symbol file's own raw digest is
	// excluded: its parsed tables are already encoded above, and
	// its raw bytes carry the volatile registration IDs we just
	// excluded — including it would reintroduce exactly the churn
	// the semantic digest exists to ignore.
	files := make([]string, 0, len(e.Files))
	for path := range e.Files {
		if path != EditorSymbolName {
			files = append(files, path)
		}
	}
	sort.Strings(files)
	d.num(uint64(len(files)))
	for _, path := range files {
		d.str(path)
		d.str(e.Files[path])
	}
	return shaHexString(d.sb.String())
}
