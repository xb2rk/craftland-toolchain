package bind

import (
	"sort"
	"strings"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/ir"
	"craftland/compiler2/internal/resolve"
	"craftland/compiler2/internal/toolchain"
)

// lookupFuncDecl finds a top-level func declaration visible from
// fromFile: same file, whole-file imports, EditorGen (ambient),
// then StdLibrary base scope.
func (r *Registry) lookupFuncDecl(name, fromFile string) *declInfo {
	if d := r.declAt(fromFile, name); d != nil && d.decl.Kind == ast.DeclFunc {
		return d
	}
	for _, imp := range r.importsOf(fromFile) {
		if imp.Member != "" || imp.Resolved == "" {
			continue
		}
		if d := r.declAt(imp.Resolved, name); d != nil && d.decl.Kind == ast.DeclFunc {
			return d
		}
	}
	for _, path := range sortedFilePaths(r.editorFiles) {
		if d := r.declAt(path, name); d != nil && d.decl.Kind == ast.DeclFunc {
			return d
		}
	}
	if d := r.declAt(r.stdLibBasename, name); d != nil && d.decl.Kind == ast.DeclFunc {
		return d
	}
	return nil
}

// lookupQualifiedFunc resolves a dotted call name through an import
// alias to a func declaration, if any.
func (r *Registry) lookupQualifiedFunc(dotted, fromFile string) *declInfo {
	alias, rest, ok := strings.Cut(dotted, ".")
	if !ok {
		return nil
	}
	info := r.lookupQualified(alias, rest, fromFile)
	if info != nil && info.decl.Kind == ast.DeclFunc {
		return info
	}
	return nil
}

// callTargetForFunc builds the call identity for a resolved func decl.
func (r *Registry) callTargetForFunc(info *declInfo) *ir.CallTarget {
	t := &ir.CallTarget{Kind: ir.CallFunc, Name: info.decl.Name, Site: info.file + "\x00" + info.decl.Name,
		DeclPos: formatPos(displayPath(info.file), info.decl.Span)}
	if info.origin == OriginLibrary {
		base := toolchainLibraryBase(info.file)
		if fileAPIs, ok := r.gen.Mirror.APIsByFile[base]; ok {
			if id, ok := fileAPIs[info.decl.Name]; ok && id != 0 {
				t.Kind = ir.CallAPI
				t.APIID = id
			}
		}
	}
	return t
}

// sigTypeForDecl builds the lookup-only Func TypeRef for a func decl.
func (r *Registry) sigTypeForDecl(info *declInfo) ir.TypeRef {
	ft := &ast.TypeExpr{
		Kind:   ast.TypeFunc,
		Params: info.decl.Params,
		Result: info.decl.Result,
		Span:   info.decl.Span,
	}
	return r.resolveFuncType(ft, info.file, r.alloc, false, nil)
}

// apiVisible reports whether a mirror API name is visible from
// fromFile (declared by an imported library or StdLibrary).
func (r *Registry) apiVisible(name, fromFile string) bool {
	for _, imp := range r.importsOf(fromFile) {
		if imp.Resolved == "" {
			continue
		}
		base := toolchainLibraryBase(imp.Resolved)
		if _, ok := r.gen.Mirror.APIsByFile[base][name]; ok {
			return true
		}
	}
	_, ok := r.gen.Mirror.APIsByFile[r.stdLibBasename][name]
	return ok
}

// eventIDForDecl returns the numeric ID for a specific event decl.
func (r *Registry) eventIDForDecl(info *declInfo) uint64 {
	switch info.origin {
	case OriginProject:
		if id, ok := r.eventBySite[info.file+"\x00"+info.decl.Name]; ok {
			return id
		}
		return r.eventByName[info.decl.Name]
	case OriginLibrary:
		base := toolchainLibraryBase(info.file)
		if m, ok := r.gen.Mirror.EventsByFile[base]; ok {
			return m[info.decl.Name]
		}
		return 0
	case OriginEditor:
		if ev, ok := r.gen.Editor.Events[toolchain.Site{File: info.file, Name: info.decl.Name}]; ok {
			return ev.ID
		}
		return 0
	}
	return 0
}

// eventIDForEventDecl resolves an event *name* visible from fromFile.
func (r *Registry) eventIDForEventDecl(name, fromFile string) uint64 {
	if id, ok := r.eventBySite[fromFile+"\x00"+name]; ok {
		return id
	}
	// Imported project events (whole-file imports, in order).
	for _, imp := range r.importsOf(fromFile) {
		if imp.Resolved == "" || imp.Member != "" {
			continue
		}
		if id, ok := r.eventBySite[imp.Resolved+"\x00"+name]; ok {
			return id
		}
		if info := r.declAt(imp.Resolved, name); info != nil && info.decl.Kind == ast.DeclEvent {
			if id := r.eventIDForDecl(info); id != 0 {
				return id
			}
		}
	}
	// EditorGen events are ambient.
	if id, ok := r.editorEventByName[name]; ok {
		return id
	}
	// Mirror events from imported libraries, then StdLibrary.
	for _, imp := range r.importsOf(fromFile) {
		if imp.Resolved == "" {
			continue
		}
		base := toolchainLibraryBase(imp.Resolved)
		if id, ok := r.gen.Mirror.EventsByFile[base][name]; ok {
			return id
		}
	}
	if id, ok := r.gen.Mirror.EventsByFile[r.stdLibBasename][name]; ok {
		return id
	}
	return r.eventByName[name]
}

// componentDeclForType finds the declaration behind a resolved type
// (following entity<T> to T, and DeclSite when present).
func (r *Registry) componentDeclForType(t ir.TypeRef, fromFile string) *declInfo {
	if t.DeclSite != "" {
		if file, name, ok := strings.Cut(t.DeclSite, "\x00"); ok {
			if d := r.declAt(file, name); d != nil {
				return d
			}
		}
	}
	if t.Kind == ir.TypeEntity && len(t.Args) > 0 {
		return r.componentDeclForType(t.Args[0], fromFile)
	}
	if t.Head != "" {
		if d := r.lookupTypeDecl(t.Head, fromFile); d != nil {
			return d
		}
	}
	return nil
}

func memberReadonly(m *ast.Member) bool {
	for _, d := range m.Decorators {
		if d.Name == "readonly" {
			return true
		}
	}
	return false
}

// resolveProp resolves a property access on a typed receiver.
func (r *Registry) resolveProp(target *ir.Operand, name, fromFile string) (*ir.PropTarget, ir.TypeRef, bool) {
	if target == nil {
		return nil, ir.UnknownType(), false
	}
	// EditorGen graph members by name (Res.UI and friends) are
	// handled through the graph-member path in bindQualifiedIdent;
	// here we resolve component-style props.
	decl := r.componentDeclForType(target.Type, fromFile)
	if decl != nil {
		switch decl.origin {
		case OriginProject:
			for _, m := range decl.decl.Members {
				if m.Kind == ast.MemberField && m.Name == name {
					typ := ir.UnknownType()
					if m.Type != nil {
						typ = r.resolveType(m.Type, decl.file, r.alloc, false, nil)
					}
					propID, _ := r.alloc.Lookup("prop", decl.file+"\x00"+decl.decl.Name+"\x00"+name)
					ownerID, _ := r.alloc.Lookup("type", decl.file+"\x00"+decl.decl.Name)
					return &ir.PropTarget{Name: name, ID: int64(propID), Owner: decl.decl.Name, OwnerID: ownerID, ReadOnly: memberReadonly(m)}, typ, true
				}
			}
			if decl.decl.Kind == ast.DeclGraph {
				// Graph fields are addressed by name at emit; still
				// report the field type so downstream typing works.
				for _, m := range decl.decl.Members {
					if m.Kind == ast.MemberField && m.Name == name {
						typ := ir.UnknownType()
						if m.Type != nil {
							typ = r.resolveType(m.Type, decl.file, r.alloc, false, nil)
						}
						return &ir.PropTarget{Name: name, Owner: decl.decl.Name, ReadOnly: memberReadonly(m)}, typ, true
					}
				}
			}
		case OriginLibrary:
			base := toolchainLibraryBase(decl.file)
			if comp, ok := r.gen.Mirror.Components[decl.decl.Name]; ok && comp.Library == base {
				for _, p := range comp.Props {
					if p.Name == name {
						typ := ir.UnknownType()
						// Prefer the AST field type when the library
						// declaration is available.
						readonly := false
						for _, m := range decl.decl.Members {
							if m.Kind == ast.MemberField && m.Name == name {
								readonly = memberReadonly(m)
								if m.Type != nil {
									typ = r.resolveType(m.Type, decl.file, r.alloc, false, nil)
								}
								break
							}
						}
						return &ir.PropTarget{Name: name, ID: p.ID, Owner: comp.Name, OwnerID: comp.ID, ReadOnly: readonly}, typ, true
					}
				}
			}
		case OriginEditor:
			if prop, ok := r.gen.Editor.FindProp(decl.file, decl.decl.Name, name); ok {
				typ := ir.UnknownType()
				readonly := false
				for _, m := range decl.decl.Members {
					if m.Kind == ast.MemberField && m.Name == name {
						readonly = memberReadonly(m)
						if m.Type != nil {
							typ = r.resolveType(m.Type, decl.file, r.alloc, false, nil)
						}
						break
					}
				}
				return &ir.PropTarget{Name: name, ID: int64(prop.ID), Owner: prop.Component, OwnerID: prop.OwnerID, ReadOnly: readonly}, typ, true
			}
		}
	}
	// EditorGen fallback: for non-project components, editor
	// registered props (e.g. Collider.Arg0, proven by stock dump)
	// win over mirror props. Project components never rescue
	// through the editor tables.
	if decl == nil || decl.origin != OriginProject {
		ownerName := target.Type.Head
		if target.Type.Kind == ir.TypeEntity && len(target.Type.Args) > 0 {
			ownerName = target.Type.Args[0].Head
		}
		if prop, ok := r.gen.Editor.FindProp("", ownerName, name); ok {
			typ := ir.UnknownType()
			readonly := false
			if decl != nil {
				for _, m := range decl.decl.Members {
					if m.Kind == ast.MemberField && m.Name == name {
						readonly = memberReadonly(m)
						if m.Type != nil {
							typ = r.resolveType(m.Type, decl.file, r.alloc, false, nil)
						}
						break
					}
				}
			}
			return &ir.PropTarget{Name: name, ID: int64(prop.ID), Owner: prop.Component, OwnerID: prop.OwnerID, ReadOnly: readonly}, typ, true
		}
	}
	// Mirror-only fallback by head name (StdLibrary-scoped types
	// whose AST declaration was not found, e.g. entity<Transform>).
	head := target.Type.Head
	if target.Type.Kind == ir.TypeEntity && len(target.Type.Args) > 0 {
		head = target.Type.Args[0].Head
	}
	if comp, ok := r.gen.Mirror.Components[head]; ok {
		for _, p := range comp.Props {
			if p.Name == name {
				return &ir.PropTarget{Name: name, ID: p.ID, Owner: comp.Name, OwnerID: comp.ID}, ir.UnknownType(), true
			}
		}
	}
	return nil, ir.UnknownType(), false
}

// resolveMethod resolves a method call on a typed receiver.
func (r *Registry) resolveMethod(receiverType ir.TypeRef, method, fromFile string) (*ir.CallTarget, *ast.Decl) {
	decl := r.componentDeclForType(receiverType, fromFile)
	if decl == nil {
		return nil, nil
	}
	for _, m := range decl.decl.Members {
		if m.Kind == ast.MemberFunc && m.Name == method {
			t := &ir.CallTarget{Kind: ir.CallMethod, Name: method, Method: method, Site: decl.file + "\x00" + method}
			if decl.origin == OriginLibrary {
				base := toolchainLibraryBase(decl.file)
				if fileAPIs, ok := r.gen.Mirror.APIsByFile[base]; ok {
					if id, ok := fileAPIs[method]; ok {
						t.Kind = ir.CallAPI
						t.APIID = id
					}
				}
			}
			return t, memberAsDecl(m)
		}
	}
	return nil, nil
}

// graphImportDecl resolves an import alias to the graph declaration
// it denotes. Whole-file .fcg imports denote the (first) graph in
// that file with matching staticness; selective imports denote the
// named member graph (e.g. `import Res as AssetGraph`). This mirrors
// stock's graphImport rule.
func (r *Registry) graphImportDecl(alias, fromFile string, instance bool) *declInfo {
	var matched []resolve.ResolvedImport
	for _, imp := range r.importsOf(fromFile) {
		if imp.Alias == alias {
			matched = append(matched, imp)
		}
	}
	if len(matched) != 1 {
		return nil
	}
	imp := matched[0]
	if imp.Resolved == "" {
		return nil
	}
	if imp.Member != "" {
		if d := r.declAt(imp.Resolved, imp.Member); d != nil && d.decl.Kind == ast.DeclGraph {
			return d
		}
		return nil
	}
	if !strings.HasSuffix(strings.ToLower(imp.Resolved), ".fcg") {
		return nil
	}
	f := r.fileOf(imp.Resolved)
	if f == nil {
		return nil
	}
	for _, d := range f.Decls {
		if d.Kind == ast.DeclGraph && d.Static != instance {
			return &declInfo{decl: d, file: imp.Resolved, origin: r.originOf(imp.Resolved)}
		}
	}
	return nil
}

// lookupGraphMemberFunc finds a static graph function through an
// import alias (`Peer.Increase(...)`, `RichText.VisibleCount(...)`).
func (r *Registry) lookupGraphMemberFunc(alias, member, fromFile string) (*declInfo, *ast.Member) {
	g := r.graphImportDecl(alias, fromFile, false)
	if g == nil {
		g = r.graphImportDecl(alias, fromFile, true)
		if g == nil {
			return nil, nil
		}
	}
	for _, m := range g.decl.Members {
		if m.Kind == ast.MemberFunc && m.Name == member {
			return g, m
		}
	}
	return nil, nil
}

// lookupGraphMemberField finds a graph field through an import alias.
func (r *Registry) lookupGraphMemberField(alias, member, fromFile string) (*declInfo, *ast.Member) {
	g := r.graphImportDecl(alias, fromFile, false)
	if g == nil {
		g = r.graphImportDecl(alias, fromFile, true)
		if g == nil {
			return nil, nil
		}
	}
	for _, m := range g.decl.Members {
		if m.Kind == ast.MemberField && m.Name == member {
			return g, m
		}
	}
	return nil, nil
}

// sortedSites is defined in toolchain (generation.go) for its own
// package; bind needs the same ordering for editor event scans.
func sortedSites[V any](m map[toolchain.Site]V) []toolchain.Site {
	keys := make([]toolchain.Site, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].File != keys[j].File {
			return keys[i].File < keys[j].File
		}
		return keys[i].Name < keys[j].Name
	})
	return keys
}
