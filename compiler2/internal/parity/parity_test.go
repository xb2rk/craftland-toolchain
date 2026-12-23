package parity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler2/internal/compwire"
)

func testCodec(t *testing.T) *compwire.Codec {
	t.Helper()
	c, err := compwire.New(compwire.OB56WireSchemaID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func assemblyBytes(t *testing.T, c *compwire.Codec, typeName string, typeID uint64) []byte {
	t.Helper()
	ut := compwire.NewMessage("UgcType")
	ut.SetVar(compwire.UgcTypeFieldDeclare, 1)
	ut.SetVar(compwire.UgcTypeFieldID, typeID)
	ut.SetStr(compwire.UgcTypeFieldName, typeName)
	tree := compwire.NewMessage("TypeTree")
	tree.AddMsg(compwire.TypeTreeFieldTypeMap, ut)
	asm := compwire.NewMessage("Assembly")
	asm.SetMsg(compwire.AssemblyFieldCustomTypeMap, tree)
	data, err := c.Encode(asm)
	if err != nil {
		t.Fatal(err)
	}
	return c.WrapBlob(data)
}

func graphBytes(t *testing.T, c *compwire.Codec, name string) []byte {
	t.Helper()
	g := compwire.NewMessage("Graph")
	g.SetStr(compwire.GraphFieldID, "blob-"+name)
	g.SetStr(compwire.GraphFieldName, name)
	fn := compwire.NewMessage("FuncCaller")
	fn.SetStr(compwire.FuncCallerFieldName, "Invoke Tick")
	g.AddMsg(compwire.GraphFieldFunctions, fn)
	data, err := c.Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	return c.WrapBlob(data)
}

func manifestBytes(t *testing.T, graphPath string) []byte {
	t.Helper()
	m := map[string]any{
		"GraphID2Path": map[string]string{"gid-1": graphPath},
		"ScriptDepend": map[string]any{},
		"ModuleDepend": []string{},
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeStockDir(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCompareEqualDespiteDifferentIDs(t *testing.T) {
	c := testCodec(t)
	// Same logical bundle, different numeric IDs on each side.
	stock := map[string][]byte{
		"asm1.fccb":           assemblyBytes(t, c, "Widget", 7001),
		"graph1":              graphBytes(t, c, "Probe"),
		"ScriptManifest.json": manifestBytes(t, "./Assets/Probe.fcg"),
	}
	cand := map[string][]byte{
		"asm1.fccb":           assemblyBytes(t, c, "Widget", 424242),
		"graph1":              graphBytes(t, c, "Probe"),
		"ScriptManifest.json": manifestBytes(t, "./Assets/Probe.fcg"),
	}
	rep, err := Compare(Request{StockDir: writeStockDir(t, stock), Candidate: cand, Codec: c})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Equal() {
		t.Fatalf("expected equal, got %s: %+v", rep.Summary(), rep)
	}
}

func TestCompareDetectsTypeAndManifestDiffs(t *testing.T) {
	c := testCodec(t)
	stock := map[string][]byte{
		"asm1.fccb":           assemblyBytes(t, c, "Widget", 7001),
		"ScriptManifest.json": manifestBytes(t, "./Assets/Probe.fcg"),
	}
	cand := map[string][]byte{
		"asm1.fccb":           assemblyBytes(t, c, "Gadget", 424242),
		"ScriptManifest.json": manifestBytes(t, "./Assets/Other.fcg"),
		"extra.bin":           []byte("x"),
	}
	rep, err := Compare(Request{StockDir: writeStockDir(t, stock), Candidate: cand, Codec: c})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Equal() {
		t.Fatal("expected inequality")
	}
	if len(rep.Extra) != 1 || rep.Extra[0] != "extra.bin" {
		t.Fatalf("extra = %v", rep.Extra)
	}
	if len(rep.Diffs) == 0 {
		t.Fatalf("expected diffs, got %+v", rep)
	}
}
