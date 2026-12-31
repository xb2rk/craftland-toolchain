package parity_test

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/parity"
	"craftland/compiler-v2/wire"
)

func testLookup(t *testing.T) *dialect.Lookup {
	t.Helper()
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	return lk
}

func fieldNo(t *testing.T, lk *dialect.Lookup, schema, name string) contract.FieldNo {
	t.Helper()
	no, ok := lk.FieldNo(schema, name)
	if !ok {
		t.Fatalf("field %s.%s missing from descriptor", schema, name)
	}
	return no
}

func schemaID(t *testing.T, lk *dialect.Lookup, name string) contract.SchemaID {
	t.Helper()
	s, ok := lk.SchemaByName(name)
	if !ok {
		t.Fatalf("schema %s missing from descriptor", name)
	}
	return s.ID
}

type varSpec struct {
	span   string
	name   string
	typeID uint64
}

func varDefMsg(t *testing.T, lk *dialect.Lookup, v varSpec) contract.WireMessage {
	t.Helper()
	return contract.WireMessage{Schema: schemaID(t, lk, "VarDef"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "VarDef", "ID"), Value: contract.StrVal(v.span)},
		{No: fieldNo(t, lk, "VarDef", "Name"), Value: contract.StrVal(v.name)},
		{No: fieldNo(t, lk, "VarDef", "TypeID"), Value: contract.IntVal(int64(v.typeID))},
	}}
}

func graphInner(t *testing.T, lk *dialect.Lookup, graphID, name string, vars []varSpec) []byte {
	t.Helper()
	msg := contract.WireMessage{Schema: schemaID(t, lk, "Graph"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "Graph", "ID"), Value: contract.StrVal(graphID)},
		{No: fieldNo(t, lk, "Graph", "Name"), Value: contract.StrVal(name)},
	}}
	for _, v := range vars {
		msg.Fields = append(msg.Fields, contract.Field{
			No: fieldNo(t, lk, "Graph", "Variables"), Value: contract.MsgVal(varDefMsg(t, lk, v)),
		})
	}
	inner, err := wire.Encode(msg, lk)
	if err != nil {
		t.Fatal(err)
	}
	return inner
}

func graphBlob(t *testing.T, lk *dialect.Lookup, graphID, name string, vars []varSpec) []byte {
	t.Helper()
	return wire.WrapBlob(graphInner(t, lk, graphID, name, vars), lk.ABI().GraphEnvelopeNo)
}

func manifestBytes(t *testing.T, graphID, path string, modules []string) []byte {
	t.Helper()
	m := map[string]any{
		"GraphID2Path":        map[string]string{graphID: path},
		"ModuleDepend":        modules,
		"ScriptDepend":        map[string]any{},
		"ForceExportScripts":  map[string]any{},
		"ElementEnumValueIDs": map[string]any{},
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCanonicalRelabelsIDsAndSkipsGraphID(t *testing.T) {
	lk := testLookup(t)
	vars := []varSpec{{"./Assets/G.fcg:1:1", "A", 0}, {"./Assets/G.fcg:2:1", "B", 0}}
	stockVars := []varSpec{vars[0], vars[1]}
	stockVars[0].typeID, stockVars[1].typeID = 999999, 888888
	candVars := []varSpec{vars[0], vars[1]}
	candVars[0].typeID, candVars[1].typeID = 4242, 3131
	stock, err := parity.CanonicalMessage(graphInner(t, lk, "stock-gid", "G", stockVars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := parity.CanonicalMessage(graphInner(t, lk, "cand-gid", "G", candVars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if stock != cand {
		t.Fatalf("canonical forms differ only by IDs:\nstock=%s\ncand=%s", stock, cand)
	}
	// A real structural difference must still differ.
	otherVars := []varSpec{candVars[0], {candVars[1].span, "Renamed", candVars[1].typeID}}
	other, err := parity.CanonicalMessage(graphInner(t, lk, "cand-gid", "G", otherVars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if other == cand {
		t.Fatal("canonical form ignored a var rename")
	}
}

func TestCanonicalUnorderedVariables(t *testing.T) {
	lk := testLookup(t)
	a := varSpec{"./Assets/G.fcg:1:1", "A", 10}
	b := varSpec{"./Assets/G.fcg:2:1", "B", 20}
	stock, err := parity.CanonicalMessage(graphInner(t, lk, "g", "G", []varSpec{a, b}), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	// Swap order and renumber IDs candidate-side.
	a2 := varSpec{a.span, a.name, 777}
	b2 := varSpec{b.span, b.name, 999}
	cand, err := parity.CanonicalMessage(graphInner(t, lk, "g2", "G", []varSpec{b2, a2}), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if stock != cand {
		t.Fatalf("unordered Variables order leaked:\nstock=%s\ncand=%s", stock, cand)
	}
}

func intVarValueMsg(t *testing.T, lk *dialect.Lookup, v int64) contract.WireMessage {
	t.Helper()
	return contract.WireMessage{Schema: schemaID(t, lk, "VarValue"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "VarValue", "IntValue"), Value: contract.IntVal(v)},
	}}
}

func funcCallerInner(t *testing.T, lk *dialect.Lookup, params []int64, paramTypes []uint64) []byte {
	t.Helper()
	op, ok := lk.OpcodeByName(dialect.OpInvokeLocalFunc)
	if !ok {
		t.Fatal("OpInvokeLocalFunc missing")
	}
	msg := contract.WireMessage{Schema: schemaID(t, lk, "FuncCaller"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "FuncCaller", "ID"), Value: contract.StrVal("./Assets/G.fcg:3:1")},
		{No: fieldNo(t, lk, "FuncCaller", "Name"), Value: contract.StrVal("Invoke Local")},
		{No: fieldNo(t, lk, "FuncCaller", "Type"), Value: contract.IntVal(int64(op.Code))},
	}}
	for _, p := range params {
		msg.Fields = append(msg.Fields, contract.Field{
			No: fieldNo(t, lk, "FuncCaller", "Params"), Value: contract.MsgVal(intVarValueMsg(t, lk, p)),
		})
	}
	if paramTypes != nil {
		items := make(contract.ListVal, len(paramTypes))
		for i, id := range paramTypes {
			items[i] = contract.IntVal(int64(id))
		}
		msg.Fields = append(msg.Fields, contract.Field{
			No: fieldNo(t, lk, "FuncCaller", "ParamTypes"), Value: items,
		})
	}
	inner, err := wire.Encode(msg, lk)
	if err != nil {
		t.Fatal(err)
	}
	return inner
}

func TestCanonicalOrderedParamsDiffer(t *testing.T) {
	lk := testLookup(t)
	base, err := parity.CanonicalMessage(funcCallerInner(t, lk, []int64{1, 2}, nil), "FuncCaller", lk)
	if err != nil {
		t.Fatal(err)
	}
	swapped, err := parity.CanonicalMessage(funcCallerInner(t, lk, []int64{2, 1}, nil), "FuncCaller", lk)
	if err != nil {
		t.Fatal(err)
	}
	if base == swapped {
		t.Fatal("ordered Params swap was canonicalized away")
	}
	// Packed ID lists: once the IDs are established by earlier
	// occurrences (VarDef TypeIDs under field 3, Functions under
	// field 4), a permutation must stay visible.
	build := func(paramTypes []uint64) []byte {
		op, ok := lk.OpcodeByName(dialect.OpInvokeLocalFunc)
		if !ok {
			t.Fatal("OpInvokeLocalFunc missing")
		}
		items := make(contract.ListVal, len(paramTypes))
		for i, id := range paramTypes {
			items[i] = contract.IntVal(int64(id))
		}
		fc := contract.WireMessage{Schema: schemaID(t, lk, "FuncCaller"), Fields: []contract.Field{
			{No: fieldNo(t, lk, "FuncCaller", "ID"), Value: contract.StrVal("./Assets/G.fcg:3:1")},
			{No: fieldNo(t, lk, "FuncCaller", "Name"), Value: contract.StrVal("Invoke Local")},
			{No: fieldNo(t, lk, "FuncCaller", "Type"), Value: contract.IntVal(int64(op.Code))},
			{No: fieldNo(t, lk, "FuncCaller", "ParamTypes"), Value: items},
		}}
		g := contract.WireMessage{Schema: schemaID(t, lk, "Graph"), Fields: []contract.Field{
			{No: fieldNo(t, lk, "Graph", "ID"), Value: contract.StrVal("gid")},
			{No: fieldNo(t, lk, "Graph", "Name"), Value: contract.StrVal("G")},
			{No: fieldNo(t, lk, "Graph", "Variables"), Value: contract.MsgVal(varDefMsg(t, lk, varSpec{"./Assets/G.fcg:1:1", "A", 5}))},
			{No: fieldNo(t, lk, "Graph", "Variables"), Value: contract.MsgVal(varDefMsg(t, lk, varSpec{"./Assets/G.fcg:2:1", "B", 6}))},
			{No: fieldNo(t, lk, "Graph", "Functions"), Value: contract.MsgVal(fc)},
		}}
		inner, err := wire.Encode(g, lk)
		if err != nil {
			t.Fatal(err)
		}
		return inner
	}
	packedA, err := parity.CanonicalMessage(build([]uint64{5, 6}), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	packedB, err := parity.CanonicalMessage(build([]uint64{6, 5}), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if packedA == packedB {
		t.Fatal("ordered packed ParamTypes swap was canonicalized away")
	}
}

func TestCompareBundlesAlignsByManifest(t *testing.T) {
	lk := testLookup(t)
	varsStock := []varSpec{{"./Assets/G.fcg:1:1", "A", 111}}
	varsCand := []varSpec{{"./Assets/G.fcg:1:1", "A", 222}}
	stock := parity.Bundle{
		"stockGraphID":        graphBlob(t, lk, "stockGraphID", "G", varsStock),
		"ScriptManifest.json": manifestBytes(t, "stockGraphID", "./Assets/G.fcg", []string{"StdLibrary"}),
	}
	cand := parity.Bundle{
		"candGraphID":         graphBlob(t, lk, "candGraphID", "G", varsCand),
		"ScriptManifest.json": manifestBytes(t, "candGraphID", "./Assets/G.fcg", []string{"StdLibrary"}),
	}
	diffs, err := parity.CompareBundles(stock, cand, lk)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Fatalf("aligned bundles differ: %+v", diffs)
	}
	// Structural change on candidate side surfaces under logical path.
	cand["candGraphID"] = graphBlob(t, lk, "candGraphID", "H", varsCand)
	diffs, err = parity.CompareBundles(stock, cand, lk)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 1 || diffs[0].File != "./Assets/G.fcg" {
		t.Fatalf("want one diff on logical graph path, got %+v", diffs)
	}
	// Manifest-only difference surfaces as manifest diff.
	cand["candGraphID"] = graphBlob(t, lk, "candGraphID", "G", varsCand)
	cand["ScriptManifest.json"] = manifestBytes(t, "candGraphID", "./Assets/G.fcg", []string{"Other"})
	diffs, err = parity.CompareBundles(stock, cand, lk)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range diffs {
		if d.File == "ScriptManifest.json" {
			found = true
		}
	}
	if !found {
		t.Fatalf("module difference produced no manifest diff: %+v", diffs)
	}
}

// graphIDOf replicates the stock GraphID derivation
// (base64(prefixBytes || path)) without importing emit.
func graphIDOf(t *testing.T, lk *dialect.Lookup, path string) string {
	t.Helper()
	prefix, err := hex.DecodeString(lk.ABI().GraphIDPrefixHex)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(append(prefix, path...))
}

func strVarValueMsg(t *testing.T, lk *dialect.Lookup, s string) contract.WireMessage {
	t.Helper()
	return contract.WireMessage{Schema: schemaID(t, lk, "VarValue"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "VarValue", "StringValue"), Value: contract.StrVal(s)},
	}}
}

// Graph-ID strings embedded in params (": "+graphID) embed the
// invocation directory on the stock side and the display path on the
// candidate side; canonical rendering must reduce both to the
// logical path.
func TestCanonicalNormalizesEmbeddedGraphIDs(t *testing.T) {
	lk := testLookup(t)
	callerWithParam := func(param string) []byte {
		op, ok := lk.OpcodeByName(dialect.OpInvokeGraphFunc)
		if !ok {
			t.Fatal("OpInvokeGraphFunc missing")
		}
		msg := contract.WireMessage{Schema: schemaID(t, lk, "FuncCaller"), Fields: []contract.Field{
			{No: fieldNo(t, lk, "FuncCaller", "ID"), Value: contract.StrVal("./Assets/G.fcg:3:1")},
			{No: fieldNo(t, lk, "FuncCaller", "Name"), Value: contract.StrVal("Invoke Peer")},
			{No: fieldNo(t, lk, "FuncCaller", "Type"), Value: contract.IntVal(int64(op.Code))},
			{No: fieldNo(t, lk, "FuncCaller", "Params"), Value: contract.MsgVal(strVarValueMsg(t, lk, param))},
		}}
		inner, err := wire.Encode(msg, lk)
		if err != nil {
			t.Fatal(err)
		}
		return inner
	}
	stockParam := ": " + graphIDOf(t, lk, "C:\\tmp\\stage123\\Assets\\Lib.fcg")
	candParam := ": " + graphIDOf(t, lk, "./Assets/Lib.fcg")
	stock, err := parity.CanonicalMessage(callerWithParam(stockParam), "FuncCaller", lk)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := parity.CanonicalMessage(callerWithParam(candParam), "FuncCaller", lk)
	if err != nil {
		t.Fatal(err)
	}
	if stock != cand {
		t.Fatalf("embedded graph IDs not normalized:\nstock=%s\ncand=%s", stock, cand)
	}
}

// Pinned carrier IDs (descriptor carriers such as int=3) must render
// by their pinned identity on both sides, never by a name hint from
// an alias declaration that reuses the carrier ID candidate-side.
func TestCanonicalPinnedCarrierLabels(t *testing.T) {
	lk := testLookup(t)
	vars := []varSpec{{"./Assets/G.fcg:1:1", "A", 3}}
	rendered, err := parity.CanonicalMessage(graphInner(t, lk, "g", "G", vars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "type@int") {
		t.Fatalf("pinned int ID not rendered by carrier name: %s", rendered)
	}
}

// A UgcType declaration hints its own ID by name, so later graph
// references render type:<Name> instead of consuming alpha labels.
func TestCanonicalUgcTypeSelfHint(t *testing.T) {
	lk := testLookup(t)
	msg := contract.WireMessage{Schema: schemaID(t, lk, "UgcType"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "UgcType", "Declare"), Value: contract.IntVal(2)},
		{No: fieldNo(t, lk, "UgcType", "ID"), Value: contract.IntVal(100200)},
		{No: fieldNo(t, lk, "UgcType", "Name"), Value: contract.StrVal("Widget")},
	}}
	inner, err := wire.Encode(msg, lk)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := parity.CanonicalMessage(inner, "UgcType", lk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "type:Widget") {
		t.Fatalf("UgcType ID not self-hinted: %s", rendered)
	}
	// A subsequent VarDef referencing the same raw ID reuses the hint.
	vars := []varSpec{{"./Assets/G.fcg:1:1", "A", 100200}}
	got, err := parity.CanonicalMessage(graphInner(t, lk, "g", "G", vars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	// Fresh canonicalizers (CanonicalMessage) do not share hints, so
	// the graph alone alpha-labels; the bundle path is covered by
	// CompareBundles tests. Here just assert no panic and stability.
	again, err := parity.CanonicalMessage(graphInner(t, lk, "g", "G", vars), "Graph", lk)
	if err != nil {
		t.Fatal(err)
	}
	if got != again {
		t.Fatalf("canonical form unstable:\n%s\n%s", got, again)
	}
}

func assemblyBlob(t *testing.T, lk *dialect.Lookup, typeID uint64, path string) []byte {
	t.Helper()
	enumType := contract.WireMessage{Schema: schemaID(t, lk, "EnumType"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "EnumType", "TypeID"), Value: contract.IntVal(int64(typeID))},
		{No: fieldNo(t, lk, "EnumType", "ItemTypeID"), Value: contract.IntVal(3)},
		{No: fieldNo(t, lk, "EnumType", "Name"), Value: contract.StrVal("E")},
		{No: fieldNo(t, lk, "EnumItem", "Name"), Value: contract.StrVal("")}, // placeholder replaced below
	}}
	// Build ItemData properly (field 3 on EnumType carries EnumItem).
	enumType.Fields = enumType.Fields[:3]
	item := contract.WireMessage{Schema: schemaID(t, lk, "EnumItem"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "EnumItem", "Name"), Value: contract.StrVal("A")},
		{No: fieldNo(t, lk, "EnumItem", "Value"), Value: contract.MsgVal(intVarValueMsg(t, lk, 0))},
	}}
	enumType.Fields = append(enumType.Fields, contract.Field{
		No: fieldNo(t, lk, "EnumType", "ItemData"), Value: contract.MsgVal(item),
	})
	asm := contract.WireMessage{Schema: schemaID(t, lk, "Assembly"), Fields: []contract.Field{
		{No: fieldNo(t, lk, "Assembly", "CustomEnumData"), Value: contract.MsgVal(enumType)},
		{No: fieldNo(t, lk, "Assembly", "OriginalScriptPath"), Value: contract.StrVal(path)},
	}}
	inner, err := wire.Encode(asm, lk)
	if err != nil {
		t.Fatal(err)
	}
	return wire.WrapBlob(inner, lk.ABI().GraphEnvelopeNo)
}

func TestCompareBundlesAssemblyAlignment(t *testing.T) {
	lk := testLookup(t)
	suffix := lk.ABI().FCCBSuffix
	stock := parity.Bundle{
		"stockAsm" + suffix: assemblyBlob(t, lk, 111, "C:\\tmp\\stage\\Assets\\H.fcc"),
	}
	cand := parity.Bundle{
		"candAsm" + suffix: assemblyBlob(t, lk, 999, "./Assets/H.fcc"),
	}
	diffs, err := parity.CompareBundles(stock, cand, lk)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) != 0 {
		t.Fatalf("aligned assemblies differ: %+v", diffs)
	}
	cand["candAsm"+suffix] = assemblyBlob(t, lk, 999, "./Assets/Other.fcc")
	diffs, err = parity.CompareBundles(stock, cand, lk)
	if err != nil {
		t.Fatal(err)
	}
	if len(diffs) == 0 {
		t.Fatal("different assembly logical paths produced no diffs")
	}
	for _, d := range diffs {
		if strings.Contains(d.Detail, "missing") {
			continue
		}
		t.Fatalf("unexpected diff kind for path mismatch: %+v", diffs)
	}
}
