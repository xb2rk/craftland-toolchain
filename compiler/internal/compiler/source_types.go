package compiler

import (
	"encoding/json"
	"strings"
)

// Keep the type syntax and declaration module together. A rendered spelling
// alone loses parameter boundaries in inline function types.
type sourceType struct {
	text, file string
	node       *gnode
}

func typeAt(n *gnode, file string) sourceType {
	return sourceType{text: tokTextJoined(n), file: file, node: n}
}

func (t sourceType) collection() (string, sourceType, sourceType, bool) {
	if fields := findChildren(unwrapTo(t.node, "mapT"), "domainType"); len(fields) == 2 {
		return "Map", typeAt(fields[0], t.file), typeAt(fields[1], t.file), true
	}
	if item := findChild(unwrapTo(t.node, "listT"), "domainType"); item != nil {
		return "List", sourceType{text: "int", file: t.file}, typeAt(item, t.file), true
	}
	family, key, value, ok := collectionTypes(t.text)
	return family, sourceType{text: key, file: t.file}, sourceType{text: value, file: t.file}, ok
}

func (c *graphCtx) bindTypedValue(expr *gnode, expected sourceType) (typedOperand, bool) {
	value, ok := c.bindExpectedType(expr, expected)
	return value, ok && c.assignmentCompatibleAt(expected.file, expected.text, value)
}

func (c *graphCtx) assignmentCompatible(typ string, value typedOperand) bool {
	return c.assignmentCompatibleAt(c.file, typ, value)
}

func (c *graphCtx) assignmentCompatibleAt(file, typ string, value typedOperand) bool {
	if typ != "" && value.typ != "" {
		valueFile := value.source.file
		if valueFile == "" {
			valueFile = c.file
		}
		if c.sameSourceType(sourceType{text: typ, file: file}, sourceType{text: value.typ, file: valueFile}) {
			return true
		}
	}
	if operandAssignable(typ, value) || c.aliasAccepts(file, typ, value) || typ == "string" && value.typ != "" {
		return true
	}
	if c.sameBuiltinType(typ, value.typ) {
		return true
	}
	if c.componentTypeAssignable(value.source.file, typ, value.typ) {
		return true
	}
	if base := c.enumElement(value.source.file, value.typ); base != "" && (base == typ || c.nominalAssignable(file, typ, base)) {
		return true
	}
	if c.enumAcceptsValue(file, typ, value) {
		return true
	}
	if c.nominalAssignable(value.source.file, typ, value.typ) {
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
	if value.isNil {
		if c.nominalAssignable(file, "object", typ) || len(c.visibleAliasTypes(file, typ)) != 0 {
			return true
		}
		if _, ok := c.functionSignature(sourceType{text: typ, file: file}); ok {
			return true
		}
		_, tuple := c.tupleDeclarationAt(file, typ)
		return tuple
	}
	return false
}

func (c *graphCtx) sameBuiltinType(want, actual string) bool {
	if id := c.bs.TypesByName[want]; id != 0 && id == c.bs.TypesByName[actual] {
		return true
	}
	id := c.bs.EnumsByName[want]
	return id != 0 && id == c.bs.EnumsByName[actual]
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
	return c.assignmentCompatibleAt(file, wantKey, ref(actualKey)) &&
		c.assignmentCompatibleAt(file, wantItem, ref(actualItem))
}

// Comparisons consider scalar/nominal carriers and union membership.
// The wire retains the values bound on each side.
func (c *graphCtx) comparableTypes(a, b typedOperand) bool {
	if c.aliasAccepts(c.file, a.typ, b) || c.aliasAccepts(c.file, b.typ, a) {
		return true
	}
	carrier := func(v typedOperand) string {
		file := v.source.file
		if file == "" {
			file = c.file
		}
		if base := c.enumScalar(file, v.typ); base != "" {
			return base
		}
		if base := c.enumElement(file, v.typ); base != "" {
			v.typ = base
		}
		if parents := c.nominalParents(file, v.typ); len(parents) != 0 {
			return parents[len(parents)-1]
		}
		return v.typ
	}
	left, right := carrier(a), carrier(b)
	return left == right || left == "object" || right == "object"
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
		if base := c.bs.nominalBases[typ]; base != "" {
			typ = base
		} else if d, ok := c.visibleDeclAt(file, "type", typ); ok && d.nominalBase != "" {
			file, typ = d.file, d.nominalBase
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

func (c *graphCtx) sameParamTypes(a []Param, aFile string, b []Param, bFile string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].IsOut != b[i].IsOut ||
			!c.sameSourceType(
				sourceType{text: a[i].Type, file: aFile, node: a[i].typeNode},
				sourceType{text: b[i].Type, file: bFile, node: b[i].typeNode},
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
	return a.text == b.text
}

func (c *graphCtx) sameFunctionParameters(actual, expected []Param, actualFile, expectedFile string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i, a := range actual {
		b := expected[i]
		if a.IsOut != b.IsOut || !c.sameSourceType(typeAt(a.typeNode, actualFile), typeAt(b.typeNode, expectedFile)) {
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

func (c *graphCtx) functionSignature(typ sourceType) (callable, bool) {
	header := unwrapTo(typ.node, "anonFuncHeaderDecl")
	if header == nil && typ.node != nil && typ.node.Rule == "funcHeaderDecl" {
		header = typ.node
	}
	if header == nil && typ.text != "" {
		if d, ok := c.visibleDeclAt(typ.file, "funcpoint", typ.text); ok {
			header, typ.file = d.functionHeader, d.file
		}
	}
	if header == nil {
		return callable{}, false
	}
	signature := findChild(header, "signature")
	f := callable{
		file: typ.file, params: paramsOf(signature), async: tokAt(header).Tok == "async",
		resultType: findChild(findChild(signature, "result"), "domainType"),
	}
	f.result = tokTextJoined(f.resultType)
	names := make([]string, 0, len(f.params))
	for _, p := range f.params {
		names = append(names, p.Type)
	}
	f.name = "Func(" + strings.Join(names, ",") + ")" + f.result
	if f.async {
		f.name = "async " + f.name
	}
	return f, true
}

func (c *graphCtx) sameFunctionType(expected, actual sourceType) bool {
	a, aOK := c.functionSignature(expected)
	b, bOK := c.functionSignature(actual)
	return aOK && bOK && a.async == b.async &&
		c.sameSourceType(typeAt(a.resultType, a.file), typeAt(b.resultType, b.file)) &&
		c.sameFunctionParameters(b.params, a.params, b.file, a.file)
}

// Named function types use their declaration ID. Inline return signatures
// use the compiler's interned shape, with out flags encoded on parameters.
func (c *graphCtx) functionResultClass(typ sourceType) string {
	if d, named := c.visibleDeclAt(typ.file, "funcpoint", typ.text); named {
		return "runtime:func-declaration:" + d.file + ":" + d.Name
	}
	f, ok := c.functionSignature(typ)
	if !ok {
		return ""
	}
	return "runtime:func:" + c.signatureIdentity(f)
}

func (c *graphCtx) signatureIdentity(f callable) string {
	sig := struct {
		Async  bool
		Params []string
		Result string
	}{Async: f.async, Result: c.sourceTypeIdentity(typeAt(f.resultType, f.file))}
	for _, p := range f.params {
		sig.Params = append(sig.Params, c.sourceTypeIdentity(sourceType{p.Type, f.file, p.typeNode}))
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
			return kind + ":" + d.file + ":" + d.Name
		}
	}
	if f, ok := c.functionSignature(typ); ok {
		return c.signatureIdentity(f)
	}
	return typ.text
}

func (c *graphCtx) bindFunctionValue(qualifier, name string, receiver *typedOperand, expected sourceType) (typedOperand, bool) {
	file := c.idx.Files[c.file]
	if file == nil || c.alloc.editor == nil {
		return typedOperand{}, false
	}
	var graph *Decl
	var id string
	if qualifier == "" || qualifier == c.owner && receiver != nil {
		for i := range file.Decls {
			d := &file.Decls[i]
			if d.Kind == "graph" && (d.IsStatic || receiver != nil) {
				graph = d
				break
			}
		}
		id, _ = candidateGraphID(c.file, c.alloc.editor)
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
			actual := sourceType{text: text + ")" + m.Result, file: file.Path, node: m.funcHeader}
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
