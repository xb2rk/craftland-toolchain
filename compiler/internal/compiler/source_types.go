package compiler

import (
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"encoding/json"
	"strings"
)

// Keep the type syntax and declaration module together. A rendered spelling
// alone loses parameter boundaries in inline function types.
type sourceType struct {
	text, file string
	node       *syntax.Node
}

func typeAt(n *syntax.Node, file string) sourceType {
	return sourceType{text: tokTextJoined(n), file: file, node: n}
}

func (t sourceType) collection() (string, sourceType, sourceType, bool) {
	if fields := findChildren(unwrapTo(t.node, syntax.KindMapT), syntax.KindDomainType); len(fields) == 2 {
		return "Map", typeAt(fields[0], t.file), typeAt(fields[1], t.file), true
	}
	if item := findChild(unwrapTo(t.node, syntax.KindListT), syntax.KindDomainType); item != nil {
		return "List", sourceType{text: "int", file: t.file}, typeAt(item, t.file), true
	}
	family, key, value, ok := collectionTypes(t.text)
	return family, sourceType{text: key, file: t.file}, sourceType{text: value, file: t.file}, ok
}

func (c *graphCtx) bindTypedValue(expr *syntax.Node, expected sourceType) (typedOperand, bool) {
	value, ok := c.bindExpectedType(expr, expected)
	return value, ok && c.assignmentCompatibleAt(expected.file, expected.text, value)
}

func (c *graphCtx) assignmentCompatible(typ string, value typedOperand) bool {
	return c.assignmentCompatibleAt(c.file, typ, value)
}

func (c *graphCtx) assignmentCompatibleAt(file, typ string, value typedOperand) bool {
	return c.assignmentCompatibleAtMode(file, typ, value, false)
}

// assignmentCheckWithContext in stock accepts a small set of ID-pair
// conversions beyond same-type assignment (audit E-020): BigFloat (69)
// accepts int/int64/float, float and int64 accept int, int accepts Type
// (1027), and ScriptID/GraphID (286) accept StaticScriptID/StaticGraphID
// (287). Inside a container comparison the BigFloat pair is blocked by
// containerAssignmentCheckWithContext, so it only applies at scalar level.
func (c *graphCtx) assignmentCompatibleAtMode(file, typ string, value typedOperand, inContainer bool) bool {
	if operandAssignable(typ, value) || typ == "string" && value.typ != "" ||
		c.declarationValueAssignable(sourceType{text: typ, file: file}, value) ||
		c.aliasAccepts(file, typ, value) || c.strictIDPair(file, typ, value, inContainer) {
		return true
	}
	if c.componentTypeAssignable(value.source.file, typ, value.typ) {
		return true
	}
	if c.enumAcceptsValue(file, typ, value) {
		return true
	}
	if scalar := c.enumScalar(value.source.file, value.typ); scalar != "" && scalar == typ {
		return true
	}
	if value.call != nil && collectionConstructorFits(typ, value.call.target) {
		return true
	}
	if c.collectionAssignable(file, typ, value) {
		return true
	}
	return value.isNil && !value.nilCast && c.nullableDeclaration(file, typ)
}

func (c *graphCtx) strictIDPair(file, typ string, value typedOperand, inContainer bool) bool {
	expectedID, ok := c.namedTypeID(file, typ)
	if !ok {
		return false
	}
	actualFile := value.source.file
	if actualFile == "" {
		actualFile = c.file
	}
	actualID, ok := c.namedTypeID(actualFile, value.typ)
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
	if _, ok := c.functionSignature(sourceType{text: typ, file: file}); ok {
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
	for _, origin := range [...]declarationOrigin{editorDeclaration, builtinDeclaration} {
		if d, ok := registry.external(file, origin, "type", typ, true); ok {
			return !d.NotNull
		}
		if _, ok := registry.external(file, origin, "component", typ, true); ok {
			return true
		}
	}
	return false
}

// A declaration and an enum's declared carrier obey the same identity and
// inheritance checks. Runtime scalar encoding is independent of those checks.
func (c *graphCtx) declarationValueAssignable(want sourceType, value typedOperand) bool {
	actual := sourceType{text: value.typ, file: value.source.file}
	if actual.file == "" {
		actual.file = c.file
	}
	return c.declarationAssignable(want, actual) ||
		c.declarationAssignable(want, c.enumElementType(actual.file, actual.text))
}

func (c *graphCtx) declarationAssignable(want, actual sourceType) bool {
	return want.text != "" && actual.text != "" &&
		(c.sameSourceType(want, actual) || c.nominalAssignable(actual.file, want.text, actual.text))
}

func (c *graphCtx) sameBuiltinType(want, actual sourceType) bool {
	_, left := qualifiedDeclaration(want.text)
	_, right := qualifiedDeclaration(actual.text)
	typeID := c.bs.TypesByName[left]
	enumID := c.bs.EnumsByName[left]
	sameType := typeID != 0 && typeID == c.bs.TypesByName[right]
	sameEnum := enumID != 0 && enumID == c.bs.EnumsByName[right]
	// Component/type and enum mirror IDs live in separate name indexes.
	if !sameType && !sameEnum {
		return false
	}
	wantID, wok := c.namedTypeID(want.file, want.text)
	actualID, aok := c.namedTypeID(actual.file, actual.text)
	return wok && aok && wantID == actualID && (sameType && wantID == typeID || sameEnum && wantID == enumID)
}
func (c *graphCtx) collectionAssignable(file, typ string, value typedOperand) bool {
	want, wantKey, wantItem, expected := collectionTypes(typ)
	actual, actualKey, actualItem, found := collectionTypes(value.typ)
	if !expected || !found || want != actual {
		return false
	}
	ref := func(name string) typedOperand {
		return typedOperand{typ: name, source: sourceType{text: name, file: value.source.file}}
	}
	return c.assignmentCompatibleAtMode(file, wantKey, ref(actualKey), true) &&
		c.assignmentCompatibleAtMode(file, wantItem, ref(actualItem), true)
}

func (c *graphCtx) componentTypeAssignable(file, want, actual string) bool {
	if c.entityComponentAssignable(file, want, actual) {
		return true
	}
	wantFamily, _, wantValue, wantList := collectionTypes(want)
	actualFamily, _, actualValue, actualList := collectionTypes(actual)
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
				sourceType{text: a[i].Type, file: aFile, node: a[i].TypeNode},
				sourceType{text: b[i].Type, file: bFile, node: b[i].TypeNode},
			) {
			return false
		}
	}
	return true
}

func (c *graphCtx) sameSourceType(a, b sourceType) bool {
	if a.file == b.file && a.text == b.text {
		return true
	}
	af, ak, av, ac := a.collection()
	bf, bk, bv, bc := b.collection()
	if ac || bc {
		return ac && bc && af == bf && c.sameSourceType(ak, bk) && c.sameSourceType(av, bv)
	}
	for _, kind := range []string{"type", "enum", "component", "tuple", "alias", "funcpoint"} {
		left, lok := c.visibleDeclAt(a.file, kind, a.text)
		right, rok := c.visibleDeclAt(b.file, kind, b.text)
		if lok || rok {
			return lok && rok && left == right
		}
	}
	return a.text == b.text || c.sameBuiltinType(a, b)
}

func (c *graphCtx) sameFunctionParameters(actual, expected []syntax.Param, actualFile, expectedFile string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i, a := range actual {
		b := expected[i]
		if a.IsOut != b.IsOut || !c.sameSourceType(typeAt(a.TypeNode, actualFile), typeAt(b.TypeNode, expectedFile)) {
			return false
		}
	}
	return true
}

type functionValue struct {
	graph    string
	slot     int
	receiver *typedOperand
}

func (c *graphCtx) functionSignature(typ sourceType) (loader.Callable, bool) {
	header := unwrapTo(typ.node, syntax.KindAnonFuncHeaderDecl)
	if header == nil && typ.node != nil && typ.node.Kind == syntax.KindFuncHeaderDecl {
		header = typ.node
	}
	if header == nil && typ.text != "" {
		if d, ok := c.visibleDeclAt(typ.file, "funcpoint", typ.text); ok {
			header, typ.file = d.FunctionHeader, d.File
		}
	}
	if header == nil {
		return loader.Callable{}, false
	}
	signature := findChild(header, syntax.KindSignature)
	f := loader.Callable{
		File: typ.file, Params: syntax.ParamsOf(signature), Async: tokAt(header).Tok == "async",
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

func (c *graphCtx) sameFunctionType(expected, actual sourceType) bool {
	a, aOK := c.functionSignature(expected)
	b, bOK := c.functionSignature(actual)
	return aOK && bOK && a.Async == b.Async &&
		c.sameSourceType(typeAt(a.ResultType, a.File), typeAt(b.ResultType, b.File)) &&
		c.sameFunctionParameters(b.Params, a.Params, b.File, a.File)
}

// Named function types use their declaration ID. Inline return signatures
// use the compiler's interned shape, with out flags encoded on parameters.
func (c *graphCtx) functionResultClass(typ sourceType) string {
	if d, named := c.visibleDeclAt(typ.file, "funcpoint", typ.text); named {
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
	}{Async: f.Async, Result: c.sourceTypeIdentity(typeAt(f.ResultType, f.File))}
	for _, p := range f.Params {
		sig.Params = append(sig.Params, c.sourceTypeIdentity(sourceType{p.Type, f.File, p.TypeNode}))
	}
	key, _ := json.Marshal(sig)
	return string(key)
}

func (c *graphCtx) sourceTypeIdentity(typ sourceType) string {
	if family, key, value, ok := typ.collection(); ok {
		return family + "<" + c.sourceTypeIdentity(key) + "," + c.sourceTypeIdentity(value) + ">"
	}
	for _, kind := range []string{"type", "enum", "component", "tuple", "alias", "funcpoint"} {
		if d, ok := c.visibleDeclAt(typ.file, kind, typ.text); ok {
			return kind + ":" + d.File + ":" + d.Name
		}
	}
	if f, ok := c.functionSignature(typ); ok {
		return c.signatureIdentity(f)
	}
	return typ.text
}

func (c *graphCtx) bindFunctionValue(qualifier, name string, receiver *typedOperand, expected sourceType) (typedOperand, bool) {
	file := c.idx.Files[c.file]
	if file == nil {
		return typedOperand{}, false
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
			return typedOperand{}, false
		}
	}
	if graph == nil || id == "" {
		return typedOperand{}, false
	}
	slot := 0
	var result typedOperand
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
			actual := sourceType{text: text + ")" + m.Result, file: file.Path, node: m.FuncHeader}
			if _, typed := c.functionSignature(expected); typed {
				if !c.sameFunctionType(expected, actual) {
					slot++
					continue
				}
				actual = expected
			}
			if result.functionValue != nil {
				return typedOperand{}, false
			}
			value := &functionValue{graph: id, slot: slot, receiver: receiver}
			result = typedOperand{typ: actual.text, source: actual, functionValue: value}
		}
		slot++
	}
	if result.functionValue == nil {
		return typedOperand{}, false
	}
	return result, true
}
