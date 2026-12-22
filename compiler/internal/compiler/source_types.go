package compiler

import (
	"craftland/compiler/internal/bind"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"encoding/json"
	"strings"
)

func (c *graphCtx) bindTypedValue(expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	value, ok := c.bindExpectedType(expr, expected)
	return value, ok && c.assignmentCompatibleAt(expected.File, expected.Text, value)
}

func (c *graphCtx) assignmentCompatible(typ string, value irpkg.TypedOperand) bool {
	return c.assignmentCompatibleAt(c.file, typ, value)
}

func (c *graphCtx) assignmentCompatibleAt(file, typ string, value irpkg.TypedOperand) bool {
	return c.assignmentCompatibleAtMode(file, typ, value, false)
}

// assignmentCheckWithContext in stock accepts a small set of ID-pair
// conversions beyond same-type assignment (audit E-020): BigFloat (69)
// accepts int/int64/float, float and int64 accept int, int accepts Type
// (1027), and ScriptID/GraphID (286) accept StaticScriptID/StaticGraphID
// (287). Inside a container comparison the BigFloat pair is blocked by
// containerAssignmentCheckWithContext, so it only applies at scalar level.
func (c *graphCtx) assignmentCompatibleAtMode(file, typ string, value irpkg.TypedOperand, inContainer bool) bool {
	if operandAssignable(typ, value) || typ == "string" && value.Typ != "" ||
		c.declarationValueAssignable(syntax.SourceType{Text: typ, File: file}, value) ||
		c.aliasAccepts(file, typ, value) || c.strictIDPair(file, typ, value, inContainer) {
		return true
	}
	if c.componentTypeAssignable(value.Source.File, typ, value.Typ) {
		return true
	}
	if c.enumAcceptsValue(file, typ, value) {
		return true
	}
	if scalar := c.enumScalar(value.Source.File, value.Typ); scalar != "" && scalar == typ {
		return true
	}
	if value.Call != nil && collectionConstructorFits(typ, value.Call.Target) {
		return true
	}
	if c.collectionAssignable(file, typ, value) {
		return true
	}
	return value.IsNil && !value.NilCast && c.nullableDeclaration(file, typ)
}

func (c *graphCtx) strictIDPair(file, typ string, value irpkg.TypedOperand, inContainer bool) bool {
	expectedID, ok := c.namedTypeID(file, typ)
	if !ok {
		return false
	}
	actualFile := value.Source.File
	if actualFile == "" {
		actualFile = c.file
	}
	actualID, ok := c.namedTypeID(actualFile, value.Typ)
	if !ok {
		return false
	}
	switch expectedID {
	case 69: // BigFloat
		return !inContainer && (actualID == 3 || actualID == 108 || actualID == 4)
	case 4: // float
		return actualID == 3
	case 108: // int64
		return actualID == 3
	case 3: // int
		return actualID == 1027 // Type
	case 286: // ScriptID / GraphID
		return actualID == 287 // StaticScriptID / StaticGraphID
	}
	return false
}

// OB56 attaches nullability to the visible declaration. Names sharing a
// builtin Type ID can carry different [notnull] annotations.
func (c *graphCtx) nullableDeclaration(file, typ string) bool {
	if typ == "Type" || typ == "Color" || c.aliasDeclaration(file, typ) != nil {
		return true
	}
	if _, ok := c.functionSignature(syntax.SourceType{Text: typ, File: file}); ok {
		return true
	}
	if _, ok := c.tupleDeclarationAt(file, typ); ok {
		return true
	}
	if d, ok := c.visibleDeclAt(file, "type", typ); ok {
		return !d.NotNull
	}
	if _, ok := c.visibleDeclAt(file, "component", typ); ok {
		return true
	}
	registry := c.declarations()
	for _, origin := range [...]bind.DeclarationOrigin{bind.EditorDeclaration, bind.BuiltinDeclaration} {
		if d, ok := registry.External(file, origin, "type", typ, true); ok {
			return !d.NotNull
		}
		if _, ok := registry.External(file, origin, "component", typ, true); ok {
			return true
		}
	}
	return false
}

// A declaration and an enum's declared carrier obey the same identity and
// inheritance checks. Runtime scalar encoding is independent of those checks.
func (c *graphCtx) declarationValueAssignable(want syntax.SourceType, value irpkg.TypedOperand) bool {
	actual := syntax.SourceType{Text: value.Typ, File: value.Source.File}
	if actual.File == "" {
		actual.File = c.file
	}
	return c.declarationAssignable(want, actual) ||
		c.declarationAssignable(want, c.enumElementType(actual.File, actual.Text))
}

func (c *graphCtx) declarationAssignable(want, actual syntax.SourceType) bool {
	return want.Text != "" && actual.Text != "" &&
		(c.sameSourceType(want, actual) || c.nominalAssignable(actual.File, want.Text, actual.Text))
}

func (c *graphCtx) sameBuiltinType(want, actual syntax.SourceType) bool {
	_, left := bind.QualifiedDeclaration(want.Text)
	_, right := bind.QualifiedDeclaration(actual.Text)
	typeID := c.bs.TypesByName[left]
	enumID := c.bs.EnumsByName[left]
	sameType := typeID != 0 && typeID == c.bs.TypesByName[right]
	sameEnum := enumID != 0 && enumID == c.bs.EnumsByName[right]
	// Component/type and enum mirror IDs live in separate name indexes.
	if !sameType && !sameEnum {
		return false
	}
	wantID, wok := c.namedTypeID(want.File, want.Text)
	actualID, aok := c.namedTypeID(actual.File, actual.Text)
	return wok && aok && wantID == actualID && (sameType && wantID == typeID || sameEnum && wantID == enumID)
}
func (c *graphCtx) collectionAssignable(file, typ string, value irpkg.TypedOperand) bool {
	want, wantKey, wantItem, expected := syntax.CollectionTypes(typ)
	actual, actualKey, actualItem, found := syntax.CollectionTypes(value.Typ)
	if !expected || !found || want != actual {
		return false
	}
	ref := func(name string) irpkg.TypedOperand {
		return irpkg.TypedOperand{Typ: name, Source: syntax.SourceType{Text: name, File: value.Source.File}}
	}
	return c.assignmentCompatibleAtMode(file, wantKey, ref(actualKey), true) &&
		c.assignmentCompatibleAtMode(file, wantItem, ref(actualItem), true)
}

func (c *graphCtx) componentTypeAssignable(file, want, actual string) bool {
	if c.entityComponentAssignable(file, want, actual) {
		return true
	}
	wantFamily, _, wantValue, wantList := syntax.CollectionTypes(want)
	actualFamily, _, actualValue, actualList := syntax.CollectionTypes(actual)
	return wantList && actualList && wantFamily == "List" && actualFamily == "List" &&
		c.componentTypeAssignable(file, wantValue, actualValue)
}

func (c *graphCtx) nominalParents(file, typ string) []string {
	seen := map[string]bool{}
	var parents []string
	for !seen[typ] {
		seen[typ] = true
		if base := c.bs.NominalBases[typ]; base != "" {
			typ = base
		} else if d, ok := c.visibleDeclAt(file, "type", typ); ok && d.NominalBase != "" {
			file, typ = d.File, d.NominalBase
		} else {
			break
		}
		parents = append(parents, typ)
	}
	return parents
}

func (c *graphCtx) nominalAssignable(file, want, actual string) bool {
	for _, parent := range c.nominalParents(file, actual) {
		if parent == want {
			return true
		}
	}
	return false
}

func (c *graphCtx) sameParamTypes(a []syntax.Param, aFile string, b []syntax.Param, bFile string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].IsOut != b[i].IsOut ||
			!c.sameSourceType(
				syntax.SourceType{Text: a[i].Type, File: aFile, Node: a[i].TypeNode},
				syntax.SourceType{Text: b[i].Type, File: bFile, Node: b[i].TypeNode},
			) {
			return false
		}
	}
	return true
}

func (c *graphCtx) sameSourceType(a, b syntax.SourceType) bool {
	if a.File == b.File && a.Text == b.Text {
		return true
	}
	af, ak, av, ac := a.Collection()
	bf, bk, bv, bc := b.Collection()
	if ac || bc {
		return ac && bc && af == bf && c.sameSourceType(ak, bk) && c.sameSourceType(av, bv)
	}
	for _, kind := range []string{"type", "enum", "component", "tuple", "alias", "funcpoint"} {
		left, lok := c.visibleDeclAt(a.File, kind, a.Text)
		right, rok := c.visibleDeclAt(b.File, kind, b.Text)
		if lok || rok {
			return lok && rok && left == right
		}
	}
	return a.Text == b.Text || c.sameBuiltinType(a, b)
}

func (c *graphCtx) sameFunctionParameters(actual, expected []syntax.Param, actualFile, expectedFile string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i, a := range actual {
		b := expected[i]
		if a.IsOut != b.IsOut || !c.sameSourceType(syntax.TypeAt(a.TypeNode, actualFile), syntax.TypeAt(b.TypeNode, expectedFile)) {
			return false
		}
	}
	return true
}

func (c *graphCtx) functionSignature(typ syntax.SourceType) (loader.Callable, bool) {
	header := unwrapTo(typ.Node, syntax.KindAnonFuncHeaderDecl)
	if header == nil && typ.Node != nil && typ.Node.Kind == syntax.KindFuncHeaderDecl {
		header = typ.Node
	}
	if header == nil && typ.Text != "" {
		if d, ok := c.visibleDeclAt(typ.File, "funcpoint", typ.Text); ok {
			header, typ.File = d.FunctionHeader, d.File
		}
	}
	if header == nil {
		return loader.Callable{}, false
	}
	signature := findChild(header, syntax.KindSignature)
	f := loader.Callable{
		File: typ.File, Params: syntax.ParamsOf(signature), Async: tokAt(header).Tok == "async",
		ResultType: findChild(findChild(signature, syntax.KindResult), syntax.KindDomainType),
	}
	f.Result = tokTextJoined(f.ResultType)
	names := make([]string, 0, len(f.Params))
	for _, p := range f.Params {
		names = append(names, p.Type)
	}
	f.Name = "Func(" + strings.Join(names, ",") + ")" + f.Result
	if f.Async {
		f.Name = "async " + f.Name
	}
	return f, true
}

func (c *graphCtx) sameFunctionType(expected, actual syntax.SourceType) bool {
	a, aOK := c.functionSignature(expected)
	b, bOK := c.functionSignature(actual)
	return aOK && bOK && a.Async == b.Async &&
		c.sameSourceType(syntax.TypeAt(a.ResultType, a.File), syntax.TypeAt(b.ResultType, b.File)) &&
		c.sameFunctionParameters(b.Params, a.Params, b.File, a.File)
}

// Named function types use their declaration ID. Inline return signatures
// use the compiler's interned shape, with out flags encoded on parameters.
func (c *graphCtx) functionResultClass(typ syntax.SourceType) string {
	if d, named := c.visibleDeclAt(typ.File, "funcpoint", typ.Text); named {
		return "runtime:func-declaration:" + d.File + ":" + d.Name
	}
	f, ok := c.functionSignature(typ)
	if !ok {
		return ""
	}
	return "runtime:func:" + c.signatureIdentity(f)
}

func (c *graphCtx) signatureIdentity(f loader.Callable) string {
	sig := struct {
		Async  bool
		Params []string
		Result string
	}{Async: f.Async, Result: c.sourceTypeIdentity(syntax.TypeAt(f.ResultType, f.File))}
	for _, p := range f.Params {
		sig.Params = append(sig.Params, c.sourceTypeIdentity(syntax.SourceType{Text: p.Type, File: f.File, Node: p.TypeNode}))
	}
	key, _ := json.Marshal(sig)
	return string(key)
}

func (c *graphCtx) sourceTypeIdentity(typ syntax.SourceType) string {
	if family, key, value, ok := typ.Collection(); ok {
		return family + "<" + c.sourceTypeIdentity(key) + "," + c.sourceTypeIdentity(value) + ">"
	}
	for _, kind := range []string{"type", "enum", "component", "tuple", "alias", "funcpoint"} {
		if d, ok := c.visibleDeclAt(typ.File, kind, typ.Text); ok {
			return kind + ":" + d.File + ":" + d.Name
		}
	}
	if f, ok := c.functionSignature(typ); ok {
		return c.signatureIdentity(f)
	}
	return typ.Text
}

func (c *graphCtx) bindFunctionValue(qualifier, name string, receiver *irpkg.TypedOperand, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	file := c.idx.Files[c.file]
	if file == nil {
		return irpkg.TypedOperand{}, false
	}
	var graph *syntax.Decl
	var id string
	if qualifier == "" || qualifier == c.owner && receiver != nil {
		for i := range file.Decls {
			d := &file.Decls[i]
			if d.Kind == "graph" && (d.IsStatic || receiver != nil) {
				graph = d
				break
			}
		}
		id, _ = candidateGraphID(c.file, c.editor)
	} else {
		var ok bool
		file, graph, id, ok = c.graphProjection(qualifier, receiver)
		if !ok {
			return irpkg.TypedOperand{}, false
		}
	}
	if graph == nil || id == "" {
		return irpkg.TypedOperand{}, false
	}
	slot := 0
	var result irpkg.TypedOperand
	for _, m := range graph.Members {
		if m.Kind != "func" {
			continue
		}
		if m.Name == name {
			text := "func("
			if m.IsAsync {
				text = "async" + text
			}
			for i, p := range m.Params {
				if i > 0 {
					text += ","
				}
				text += p.Type
			}
			actual := syntax.SourceType{Text: text + ")" + m.Result, File: file.Path, Node: m.FuncHeader}
			if _, typed := c.functionSignature(expected); typed {
				if !c.sameFunctionType(expected, actual) {
					slot++
					continue
				}
				actual = expected
			}
			if result.FunctionValue != nil {
				return irpkg.TypedOperand{}, false
			}
			value := &irpkg.FunctionValue{Graph: id, Slot: slot, Receiver: receiver}
			result = irpkg.TypedOperand{Typ: actual.Text, Source: actual, FunctionValue: value}
		}
		slot++
	}
	if result.FunctionValue == nil {
		return irpkg.TypedOperand{}, false
	}
	return result, true
}
