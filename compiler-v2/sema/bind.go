package sema

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/policy"
)

// EnumWitness adapts Registry enum witnesses to the typed surface consumed by
// lower (V1 bind/enum.go:21-58).
type EnumWitness struct{ Registry *Registry }

func (w EnumWitness) Lookup(enum, member string) (string, uint64, bool) {
	if w.Registry == nil {
		return "", 0, false
	}
	return w.Registry.EnumWitness(enum, member)
}

// TypeRequest records one derived type interned during binding (V1
// bind/types.go:37-43).
type TypeRequest struct {
	Kind string
	Key  string
}

// BoundFile is the immutable output of semantic analysis for one file.
type BoundFile struct {
	Path         string
	Types        map[string]TypeInfo
	Symbols      map[string]uint64
	Facts        Facts
	TypeRequests []TypeRequest
	Policy       *policy.IDPolicy
	Witness      EnumWitness
}

// BindProject resolves every parsed file against one complete Registry.
// Files bind in import-topological order against one shared IDPolicy, frozen
// only after every file is bound (OB56 §3.1/§3.3), so a derived type interned
// in one file keeps a single deterministic ID everywhere.
func BindProject(ix *Registry, lookup *dialect.Lookup,
	files []Input, parsed []*ast.File, seed uint64, fixed map[string]uint64) ([]*BoundFile, []contract.Diagnostic) {
	c := &diag.Collector{}
	carriers := NewCarrierRegistry(lookup, ix.Mirror)
	ts := NewTypeSystem(ix, carriers)
	pol := policy.New(seed)
	for name, id := range fixed {
		pol.SetFixed(policy.SpaceType, name, id)
	}
	bound := make([]*BoundFile, len(files))
	for _, i := range topoFileOrder(files, parsed) {
		pf := parsed[i]
		if pf == nil {
			continue
		}
		bf, diags := BindFile(pf, ix, ts, carriers, pol, files[i].Path)
		for _, d := range diags {
			_ = c.Add(d)
		}
		bound[i] = bf
	}
	pol.Freeze()
	if pol.Exceeded {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseAlloc, contract.Span{}, " sema: key-addressed ID range exhausted")
	}
	for _, miss := range pol.MissingTypes() {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseAlloc, contract.Span{}, " sema: type allocated after freeze: "+miss)
	}
	return bound, c.Sorted()
}

// topoFileOrder orders files so imported files bind before their importers
// (OB56 §3.3); ties and cycles fall back to input order deterministically.
func topoFileOrder(files []Input, parsed []*ast.File) []int {
	n := len(files)
	byStem := map[string]int{}
	stemOf := func(p string) string {
		base := p
		if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
			base = base[i+1:]
		}
		if i := strings.LastIndex(base, "."); i > 0 {
			base = base[:i]
		}
		return base
	}
	for i, f := range files {
		byStem[stemOf(f.Path)] = i
		if i < len(parsed) && parsed[i] != nil {
			for _, d := range parsed[i].Decls {
				if g, ok := d.(*ast.GraphDecl); ok {
					byStem[g.Name] = i
				}
			}
		}
	}
	deps := make([][]int, n)
	for i, pf := range parsed {
		if pf == nil {
			continue
		}
		seen := map[int]bool{}
		var list []int
		for _, d := range pf.Decls {
			var target string
			switch v := d.(type) {
			case *ast.ImportDecl:
				target = v.Path
			case *ast.ImportPartDecl:
				target = v.Path
			default:
				continue
			}
			if j, ok := byStem[stemOf(target)]; ok && j != i && !seen[j] {
				seen[j] = true
				list = append(list, j)
			}
		}
		deps[i] = list
	}
	done := make([]bool, n)
	order := make([]int, 0, n)
	for len(order) < n {
		progress := false
		for i := 0; i < n; i++ {
			if done[i] {
				continue
			}
			ready := true
			for _, dep := range deps[i] {
				if !done[dep] {
					ready = false
					break
				}
			}
			if ready {
				done[i] = true
				order = append(order, i)
				progress = true
			}
		}
		if !progress {
			for i := 0; i < n; i++ {
				if !done[i] {
					done[i] = true
					order = append(order, i)
				}
			}
		}
	}
	return order
}

// BindFile resolves one AST file against the project Registry and the shared
// project IDPolicy (not yet frozen; BindProject freezes after all files).
func BindFile(f *ast.File, ix *Registry, ts *TypeSystem, carriers *CarrierRegistry,
	pol *policy.IDPolicy, path string) (*BoundFile, []contract.Diagnostic) {
	c := &diag.Collector{}
	if pol == nil {
		pol = policy.New(0)
	}
	bf := &BoundFile{
		Path: path, Types: map[string]TypeInfo{}, Symbols: map[string]uint64{},
		Facts: NewFacts(), Policy: pol, Witness: EnumWitness{Registry: ix},
	}
	for name, ti := range ix.Types {
		bf.Types[name] = ti
	}
	b := &binder{
		bf: bf, index: ix, ts: ts, carriers: carriers, calls: NewCallTable(ix),
		diags: c, scopes: []map[string]TypeInfo{{}}, path: path,
		requests: map[TypeRequest]bool{},
	}
	if f == nil {
		return bf, c.Sorted()
	}
	for _, d := range f.Decls {
		if imp, ok := d.(*ast.ImportDecl); ok && imp.Alias != "" {
			b.scopes[0][imp.Alias] = TypeInfo{Name: imp.Alias, Kind: DeclGraph}
		}
		if imp, ok := d.(*ast.ImportPartDecl); ok && imp.Alias != "" {
			b.scopes[0][imp.Alias] = TypeInfo{Name: imp.Alias, Kind: DeclGraph}
		}
	}
	b.registerDecls(f.Decls)
	b.bindDecls(f.Decls)
	return bf, c.Sorted()
}

type binder struct {
	bf          *BoundFile
	index       *Registry
	ts          *TypeSystem
	carriers    *CarrierRegistry
	calls       *CallTable
	diags       *diag.Collector
	scopes      []map[string]TypeInfo
	path        string
	requests    map[TypeRequest]bool
	curFunc     string
	curAsync    bool
	curEvent    bool
	curGraph    string
	curPlatform Platform
	callMode    CallModeKind
	sawCallMode bool
	callFailed  bool
	typeDecls   map[string]bool
}

// declareType records one locally-declared type name; redeclaration in the
// same file is a duplicate-identifier error (stock invalid-component-dup).
func (b *binder) declareType(name string, span contract.Span) {
	if b.typeDecls == nil {
		b.typeDecls = map[string]bool{}
	}
	if b.typeDecls[name] {
		b.errorRule(span, contract.RuleIdentifierRedefinition, name)
		return
	}
	b.typeDecls[name] = true
}

// funcSigOf builds the resolved function-point signature of a declaration.
func (b *binder) funcSigOf(fd ast.FuncDecl) *FuncSig {
	sig := &FuncSig{Async: fd.Async}
	for _, p := range fd.Params {
		sig.Params = append(sig.Params, FuncParam{Name: p.Name, Type: b.index.ParseTypeRef(p.Type, b.carriers), IsOut: p.IsOut, Default: p.Default})
	}
	if fd.Result != nil {
		sig.Result = b.index.ParseTypeRef(*fd.Result, b.carriers)
	}
	return sig
}

// errorAt records a diagnostic with a preformatted message under an explicit rule.
func (b *binder) errorAt(span contract.Span, rule contract.RuleID, phase contract.Phase, msg string) {
	_ = b.diags.Add(contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: phase, Span: span, Message: msg})
}

// errorRule records a diagnostic formatted from the rule's catalog template.
func (b *binder) errorRule(span contract.Span, rule contract.RuleID, args ...any) {
	_ = b.diags.AddRule(rule, span, args...)
}

// TypeIDFor resolves the generation ID of a named type for wire
// emission: the bound file's own unfolded entry first, then the
// recording symbol, editor pinned IDs, and finally the shared
// key-addressed policy allocation (deterministic by name, identical
// in every file because the policy is project-global and cached).
func (bf *BoundFile) TypeIDFor(name string) uint64 {
	if name == "" {
		return 0
	}
	if ti, ok := bf.Types[name]; ok && ti.ID != 0 && ti.Name == name {
		return ti.ID
	}
	if id, ok := bf.Symbols["type\x00"+name]; ok && id != 0 {
		return id
	}
	if reg := bf.Witness.Registry; reg != nil {
		if id := reg.EditorTypes[name]; id != 0 {
			return id
		}
	}
	if bf.Policy != nil {
		return bf.Policy.Allocate(policy.SpaceType, name)
	}
	if ti, ok := bf.Types[name]; ok {
		return ti.ID
	}
	return 0
}

func (b *binder) sym(space policy.IDSpace, key string) uint64 {
	full := string(space) + "\x00" + key
	if id, ok := b.bf.Symbols[full]; ok {
		return id
	}
	id := b.bf.Policy.Allocate(space, key)
	b.bf.Symbols[full] = id
	return id
}

func (b *binder) addType(name string, kind DeclKind, storage string) TypeInfo {
	if ti, ok := b.bf.Types[name]; ok {
		// Registry entries for project declarations may carry ID 0
		// (placeholder) or, for aliases, the folded target identity
		// (ti.Name rewritten by resolveAliases). The declaring file
		// needs its own key-addressed ID for assembly emission, so
		// allocate it here (deterministic by name, same in every file).
		folded := (kind == DeclAlias || kind == DeclDefine) && ti.Name != name
		if ti.ID == 0 || folded {
			own := ti
			own.ID = b.bf.Policy.Allocate(policy.SpaceType, name)
			own.Name = name
			own.Kind = kind
			if storage != "" {
				own.Storage = storage
			}
			b.bf.Types[name] = own
			return own
		}
		return ti
	}
	ref := b.index.ParseTypeRef(ast.TypeRef{Name: name}, b.carriers)
	ti := TypeInfo{ID: b.bf.Policy.Allocate(policy.SpaceType, name), Name: name, Kind: kind, Storage: storage, Ref: &ref}
	b.bf.Types[name] = ti
	return ti
}

func (b *binder) request(kind, key string) uint64 {
	req := TypeRequest{Kind: kind, Key: key}
	if !b.requests[req] {
		b.requests[req] = true
		b.bf.TypeRequests = append(b.bf.TypeRequests, req)
	}
	return b.bf.Policy.InternDerived(kind, key)
}

func (b *binder) resolveType(t ast.TypeRef, span contract.Span) TypeInfo {
	ref := b.index.ParseTypeRef(t, b.carriers)
	if ref.Family != "" {
		key := ref.Name
		r := ref
		return TypeInfo{ID: b.request(ref.Family, key), Name: ref.Name, Kind: DeclDerived, Storage: ref.Carrier, Ref: &r}
	}
	if ref.Func != nil {
		return TypeInfo{Name: ref.Name, Kind: DeclDerived, Func: ref.Func}
	}
	if ti, ok := b.bf.Types[ref.Name]; ok {
		if ti.Name != ref.Name {
			ti.Name = ref.Name
		}
		return ti
	}
	return TypeInfo{Name: ref.Name, Kind: DeclKind(0), Storage: ref.Carrier}
}

// declDecorators extracts name/decorators/span from any declaration shape.
func stmtsAssignName(stmts []ast.Stmt, name string) bool {
	for _, s := range stmts {
		switch v := s.(type) {
		case *ast.AssignStmt:
			if id, ok := v.Target.(*ast.IdentExpr); ok && id.Name == name {
				return true
			}
		case *ast.IfStmt:
			if v.Then != nil && stmtsAssignName(v.Then.Stmts, name) {
				return true
			}
			if v.Else != nil && stmtsAssignName(v.Else.Stmts, name) {
				return true
			}
		case *ast.WhileStmt:
			if v.Body != nil && stmtsAssignName(v.Body.Stmts, name) {
				return true
			}
		case *ast.ForStmt:
			if v.Body != nil && stmtsAssignName(v.Body.Stmts, name) {
				return true
			}
		}
	}
	return false
}

// isFailedExpr reports whether an expression already failed inside bindExpr
// (empty result from a non-nil-literal), so enclosing checks do not cascade.
// isFailedExpr reports whether binding e already failed (empty result from
// a non-nil expression). Cascade invariant: enclosing assignment/return
// checks must not add a second diagnostic for an operand whose own binding
// failed; the nil literal is exempt because nullability is checked there.
func isFailedExpr(ti TypeInfo, e ast.Expr) bool {
	if ti.Name != "" || ti.Func != nil {
		return false
	}
	// The nil literal parses as an identifier or a literal depending on
	// position; both forms are exempt (nullability is checked by caller).
	switch v := e.(type) {
	case *ast.IdentExpr:
		return v.Name != "nil"
	case *ast.LitExpr:
		return v.Text != "nil"
	}
	return true
}

// typeDisplayName renders a type for diagnostic messages; function types use
// the stock Func(...)int spelling.
func typeDisplayName(ti TypeInfo) string {
	if ti.Func != nil {
		return funcSpelling(ti.Func)
	}
	if ti.Ref != nil {
		if d := ti.Ref.Display(); d != "" {
			return d
		}
	}
	if ti.Name == "" {
		// The zero TypeInfo is the nil literal in this binder (S-013).
		return "Nil"
	}
	return ti.Name
}

func funcSpelling(sig *FuncSig) string {
	params := make([]string, len(sig.Params))
	for i, p := range sig.Params {
		params[i] = typeRefDisplayName(p.Type)
	}
	sep := strings.Join(params, ",")
	result := typeRefDisplayName(sig.Result)
	if result == "" {
		return "Func(" + sep + ")"
	}
	return "Func(" + sep + ")" + result
}

func typeRefDisplayName(r TypeRef) string {
	return r.Display()
}

// ownerNameOf extracts the static owner name of a member-access target
// without binding it (identifiers and entity<Component> views).
func ownerNameOf(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.IdentExpr:
		return t.Name
	case *ast.GenericExpr:
		if len(t.Args) > 0 {
			return t.Args[0].Name
		}
		return ownerNameOf(t.Base)
	}
	return ""
}

// targetProperty resolves the declared property written by an assignment.
func (b *binder) targetProperty(target ast.Expr) (PropertyRef, bool) {
	switch v := target.(type) {
	case *ast.MemberExpr:
		owner := ownerNameOf(v.Target)
		if owner == "" {
			return PropertyRef{}, false
		}
		return b.index.PropertyType(owner, v.Name)
	case *ast.IdentExpr:
		if b.curGraph != "" {
			return b.index.PropertyType(b.curGraph, v.Name)
		}
	}
	return PropertyRef{}, false
}

// takeCallFailed reports and clears the failed-call marker so enclosing
// assignment/return checks do not cascade a second diagnostic.
func (b *binder) takeCallFailed() bool {
	f := b.callFailed
	b.callFailed = false
	return f
}

func (b *binder) pushScope() { b.scopes = append(b.scopes, map[string]TypeInfo{}) }
func (b *binder) popScope()  { b.scopes = b.scopes[:len(b.scopes)-1] }

func (b *binder) lookup(name string) (TypeInfo, bool) {
	for i := len(b.scopes) - 1; i >= 0; i-- {
		if ti, ok := b.scopes[i][name]; ok {
			return ti, true
		}
	}
	if ti, ok := b.bf.Types[name]; ok && ti.Kind != 0 && ti.Kind != DeclComponent && ti.Kind != DeclEnum && ti.Kind != DeclAlias && ti.Kind != DeclDefine && ti.Kind != DeclTuple && ti.Kind != DeclGraph {
		return ti, true
	}
	return TypeInfo{}, false
}

func (b *binder) bindStmts(stmts []ast.Stmt, ret TypeInfo) {
	for _, s := range stmts {
		switch v := s.(type) {
		case *ast.VarStmt:
			want := TypeInfo{}
			if v.Type != nil {
				want = b.resolveType(*v.Type, v.Span)
			}
			if v.Init != nil {
				got := b.bindExpr(v.Init)
				failed := b.takeCallFailed() || isFailedExpr(got, v.Init)
				if want.Name != "" {
					if !failed && !b.ts.Assignable(want, got, AssignLocal) {
						b.errorRule(v.Span, contract.RuleAssignmentTypeNotMatch, typeDisplayName(want), typeDisplayName(got))
					}
				} else {
					want = got
				}
			}
			b.scopes[len(b.scopes)-1][v.Name] = want
		case *ast.AssignStmt:
			dst := b.bindExpr(v.Target)
			if v.Op == ast.AssignInc || v.Op == ast.AssignDec {
				if dst.Storage != "" && !b.carriers.isNumeric(dst.Storage) {
					b.errorRule(v.Span, contract.RuleUnknownArithmeticType, dst.Storage)
				}
				continue
			}
			src := b.bindExpr(v.Value)
			failed := b.takeCallFailed() || isFailedExpr(src, v.Value)
			if pr, ok := b.targetProperty(v.Target); ok && pr.ReadOnly &&
				(pr.Origin == OriginProject || pr.Origin == OriginHeader) {
				b.errorRule(v.Span, contract.RuleReadonly, pr.Name)
				failed = true
			}
			if v.Op != ast.AssignSet {
				dn, sn := dst.Storage, src.Storage
				if dn == "" {
					dn = dst.Name
				}
				if sn == "" {
					sn = src.Name
				}
				if _, ok := b.carriers.BinaryCarrier(assignBinaryOp(v.Op), dn, sn); !ok && dst.Name != "" && !failed {
					b.errorRule(v.Span, contract.RuleUnknownArithmeticType, dn+" and "+sn)
				}
			} else if !failed && !b.ts.Assignable(dst, src, AssignLocal) {
				b.errorRule(v.Span, contract.RuleAssignmentTypeNotMatch, typeDisplayName(dst), typeDisplayName(src))
			}
		case *ast.ReturnStmt:
			if v.Value == nil {
				if ret.Name != "" && !b.curAsync && !b.curEvent {
					b.errorRule(v.Span, contract.RuleMustReturnValue, b.curFunc)
				}
			} else {
				got := b.bindExpr(*v.Value)
				failed := b.takeCallFailed() || isFailedExpr(got, *v.Value)
				switch {
				case b.curEvent:
					b.errorRule(v.Span, contract.RuleNoReturnValueInEvent, b.curFunc)
				case b.curAsync:
					b.errorRule(v.Span, contract.RuleNoReturnInAsyncFunc, b.curFunc)
				case ret.Name == "" && ret.Func == nil:
					b.errorRule(v.Span, contract.RuleNoReturnTypeDeclared, b.curFunc)
				case failed:
					// Call already reported its own diagnostic.
				case !b.ts.Assignable(ret, got, AssignReturn):
					b.errorRule(v.Span, contract.RuleAssignmentTypeNotMatch, typeDisplayName(ret), typeDisplayName(got))
				}
			}
		case *ast.ExprStmt:
			b.bindExpr(v.Expr)
		case *ast.CallModeStmt:
			b.sawCallMode = true
			prevMode := b.callMode
			switch v.Mode {
			case ast.CallStart:
				b.callMode = CallStart
			case ast.CallWait:
				b.callMode = CallWait
			default:
				b.callMode = CallNormal
			}
			if v.Call != nil {
				b.bindExpr(v.Call)
			}
			b.callMode = prevMode
		case *ast.IfStmt:
			b.bindExpr(v.Cond)
			if v.Then != nil {
				b.pushScope()
				b.bindStmts(v.Then.Stmts, ret)
				b.popScope()
			}
			if v.Else != nil {
				b.pushScope()
				b.bindStmts(v.Else.Stmts, ret)
				b.popScope()
			}
		case *ast.WhileStmt:
			b.bindExpr(v.Cond)
			if v.Body != nil {
				b.pushScope()
				b.bindStmts(v.Body.Stmts, ret)
				b.popScope()
			}
		case *ast.ForStmt:
			index := TypeInfo{Name: "int", Storage: "int", Kind: DeclComponent}
			b.pushScope()
			if v.Key != "" {
				b.scopes[len(b.scopes)-1][v.Key] = index
			}
			if v.Value != "" {
				b.scopes[len(b.scopes)-1][v.Value] = TypeInfo{Name: "object", Kind: DeclComponent}
			}
			for _, bound := range v.Bounds {
				bt := b.bindExpr(bound)
				if bt.Name != "" && bt.Name != "int" && bt.Name != "float" && bt.Name != "Number" {
					b.errorRule(bound.NodeSpan(), contract.RuleNonNumericForLoop)
				}
			}
			if v.Iter != nil {
				iterType := b.bindExpr(v.Iter)
				if v.Value != "" {
					if elem, ok := b.ts.refOf(iterType).ElementType(); ok {
						b.scopes[len(b.scopes)-1][v.Value] = elem.TypeInfoFromRef()
					}
				}
			}
			if v.Body != nil {
				b.bindStmts(v.Body.Stmts, ret)
			}
			b.popScope()
		}
	}
}
