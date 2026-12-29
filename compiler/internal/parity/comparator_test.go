package parity_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/parity"
	"craftland/compiler/internal/wire"
)

// bundleWithIDs builds a one-assembly + one-graph bundle
// whose allocated IDs are the given base offsets. Two bundles
// built with different offsets must compare equal: alpha-
// renaming through each side's own assembly declarations is
// the whole contract.
func bundleWithIDs(t *testing.T, base uint64, graphIDPrefix string) map[string][]byte {
	t.Helper()
	typeID, propID, eventID := base+1, base+201, base+301
	ty := wire.NewMsg(wire.MsgUgcType)
	ty.Set(wire.UgcType_ID, wire.VarintValue(typeID))
	ty.Set(wire.UgcType_Name, wire.StringValue("Comp"))
	prop := wire.NewMsg(wire.MsgTypeProp)
	prop.Set(wire.TypeProp_ID, wire.VarintValue(propID))
	prop.Set(wire.TypeProp_Name, wire.StringValue("Hp"))
	comp := wire.NewMsg(wire.MsgTypeComp)
	comp.Set(wire.TypeComp_ID, wire.VarintValue(typeID))
	comp.Set(wire.TypeComp_Props, wire.PackedValue{propID})
	tree := wire.NewMsg(wire.MsgTypeTree)
	tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: ty})
	tree.Add(wire.TypeTree_CmpProps, wire.MessageValue{Msg: prop})
	tree.Add(wire.TypeTree_Components, wire.MessageValue{Msg: comp})
	ev := wire.NewMsg(wire.MsgCustomEvent)
	ev.Set(wire.CustomEvent_ID, wire.VarintValue(eventID))
	ev.Set(wire.CustomEvent_Name, wire.StringValue("MyEvent"))
	asm := wire.NewMsg(wire.MsgAssembly)
	asm.Set(wire.Assembly_OriginalScriptPath, wire.StringValue("./Assets/Comp.fcc"))
	asm.Add(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	asm.Add(wire.Assembly_CustomEventData, wire.MessageValue{Msg: ev})

	gid, err := assembly.BlobID(nil, "Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	varDef := wire.NewMsg(wire.MsgVarDef)
	varDef.Set(wire.VarDef_ID, wire.StringValue("v1"))
	varDef.Set(wire.VarDef_Name, wire.StringValue("thing"))
	varDef.Set(wire.VarDef_TypeID, wire.VarintValue(typeID))
	rule := wire.NewMsg(wire.MsgRule)
	rule.Set(wire.Rule_EventType, wire.VarintValue(eventID))
	g := wire.NewMsg(wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue(gid))
	g.Set(wire.Graph_Name, wire.StringValue("Main"))
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: varDef})
	g.Add(wire.Graph_Rules, wire.MessageValue{Msg: rule})

	manifest := map[string]any{
		"ScriptDepend": map[string]any{gid: map[string]any{
			"Scripts":          []any{},
			"ComponentItems":   []any{float64(typeID)},
			"PartialPropItems": map[string]any{fmt.Sprint(typeID): []any{float64(propID)}},
			"EnumItems":        []any{},
			"EventItems":       []any{float64(eventID)},
		}},
		"ModuleDepend":        []any{},
		"ForceExportScripts":  map[string]any{},
		"GraphID2Path":        map[string]any{gid: "./Assets/Main.fcg"},
		"ElementEnumValueIDs": map[string]any{},
	}
	manData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	compKey, err := assembly.BlobID(nil, "Comp.fcc")
	if err != nil {
		t.Fatal(err)
	}
	_ = graphIDPrefix
	return map[string][]byte{
		assembly.ScriptManifestFileName: manData,
		compKey + ".fccb":               wire.WrapBlob(wire.EncodeMsg(asm)),
		gid:                             wire.WrapBlob(wire.EncodeMsg(g)),
	}
}

func TestAlphaRenamingEqualAcrossAllocations(t *testing.T) {
	stock := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")
	cand := bundleWithIDs(t, dialect.IDFloor.Uint64()*5, "")
	rep := parity.Compare(stock, cand, nil)
	if !rep.Equal() {
		t.Fatalf("alpha-renamed bundles must compare equal:\n%s", rep.Summary())
	}
}

// TestPathStringCanonicalization pins the stock-vs-candidate
// spelling fold for path-bearing string fields: stock embeds
// the absolute -i path (Graph.ID is base64 of it,
// OriginalScriptPath carries it verbatim) where the candidate
// embeds the display path. Both must canonicalize onto the
// normalizePath key (first real captures: Increment 0
// field-diff on fish-it, 502 graph diffs purely from IDs).
func TestPathStringCanonicalization(t *testing.T) {
	stock := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")
	cand := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")
	gid, _ := assembly.BlobID(nil, "Main.fcg")
	g := wire.DecodeMsg(wire.UnwrapBlob(stock[gid]), wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue(base64.StdEncoding.EncodeToString([]byte(`D:\Craftland Projects\fish-it\Assets\Main.fcg`))))
	stock[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	compKey, _ := assembly.BlobID(nil, "Comp.fcc")
	a := wire.DecodeMsg(wire.UnwrapBlob(stock[compKey+".fccb"]), wire.MsgAssembly)
	a.Set(wire.Assembly_OriginalScriptPath, wire.StringValue("C:/tmp/work/Assets/Comp.fcc"))
	stock[compKey+".fccb"] = wire.WrapBlob(wire.EncodeMsg(a))
	// FuncCaller position strings fold the same way.
	for _, side := range []struct {
		files    map[string][]byte
		pos      string
		blobPath string
	}{{stock, "D:/Craftland Projects/fish-it/Assets/Main.fcg:33:10", `D:\Craftland Projects\fish-it\Assets\Other.fcg`}, {cand, "./Assets/Main.fcg:33:10", "./Assets/Other.fcg"}} {
		gg := wire.DecodeMsg(wire.UnwrapBlob(side.files[gid]), wire.MsgGraph)
		caller := wire.NewMsg(wire.MsgFuncCaller)
		caller.Set(wire.FuncCaller_ID, wire.StringValue(side.pos))
		// declPos params carry position strings in VarValue
		// StringValue fields and fold the same way (C2b).
		vv := wire.NewMsg(wire.MsgVarValue)
		vv.Set(wire.VarValue_StringValue, wire.StringValue(side.pos))
		caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vv})
		// Blob IDs arrive base64-encoded absolute paths and
		// fold by decode (C4).
		vv2 := wire.NewMsg(wire.MsgVarValue)
		vv2.Set(wire.VarValue_StringValue, wire.StringValue(base64.StdEncoding.EncodeToString([]byte(side.blobPath))))
		caller.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: vv2})
		gg.GetMessages(wire.Graph_Rules)[0].Set(wire.Rule_CallerData, wire.MessageValue{Msg: caller})
		side.files[gid] = wire.WrapBlob(wire.EncodeMsg(gg))
	}
	// Manifest script IDs absent from the inventory fold too.
	for _, side := range []struct {
		files map[string][]byte
		id    string
	}{{stock, base64.StdEncoding.EncodeToString([]byte(`D:\Craftland Projects\fish-it\Assets\Other.fcg`))}, {cand, ""}} {
		if side.id == "" {
			otherID, _ := assembly.BlobID(nil, "Other.fcg")
			side.id = otherID
		}
		var doc map[string]any
		if err := json.Unmarshal(side.files[assembly.ScriptManifestFileName], &doc); err != nil {
			t.Fatal(err)
		}
		doc["ScriptDepend"].(map[string]any)[gid].(map[string]any)["Scripts"] = []any{side.id}
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		side.files[assembly.ScriptManifestFileName] = data
	}
	// VarDef position IDs fold the same way (Phase 8 C0: stock
	// absolute path where the candidate spells the display path).
	for _, side := range []struct {
		files map[string][]byte
		pos   string
	}{{stock, "C:/Users/x/AppData/Local/Temp/work/Assets/Main.fcg:12:3"}, {cand, "./Assets/Main.fcg:12:3"}} {
		gg := wire.DecodeMsg(wire.UnwrapBlob(side.files[gid]), wire.MsgGraph)
		gg.GetMessages(wire.Graph_Variables)[0].Set(wire.VarDef_ID, wire.StringValue(side.pos))
		side.files[gid] = wire.WrapBlob(wire.EncodeMsg(gg))
	}
	rep := parity.Compare(stock, cand, nil)
	if !rep.Equal() {
		t.Fatalf("absolute-path spellings must canonicalize equal:\n%s", rep.Summary())
	}
}

// TestVarDefOrderCanonicalized pins the Graph.Variables
// canonical ordering: stock emits variables in Go-map
// iteration order (nondeterministic run-to-run, Phase 8 C2),
// so a permutation of the same variables must compare equal.
func TestVarDefOrderCanonicalized(t *testing.T) {
	base := dialect.IDFloor.Uint64()
	stock := bundleWithIDs(t, base, "")
	cand := bundleWithIDs(t, base, "")
	gid, _ := assembly.BlobID(nil, "Main.fcg")
	mk := func(name string) *wire.Msg {
		vd := wire.NewMsg(wire.MsgVarDef)
		vd.Set(wire.VarDef_ID, wire.StringValue("./Assets/Main.fcg:1:1"))
		vd.Set(wire.VarDef_Name, wire.StringValue(name))
		vd.Set(wire.VarDef_TypeID, wire.VarintValue(base+1))
		return vd
	}
	// Stock: [thing (built in), aaa appended].
	sg := wire.DecodeMsg(wire.UnwrapBlob(stock[gid]), wire.MsgGraph)
	sg.Add(wire.Graph_Variables, wire.MessageValue{Msg: mk("aaa")})
	stock[gid] = wire.WrapBlob(wire.EncodeMsg(sg))
	// Candidate: [aaa, thing] — the same set, permuted.
	cg := wire.DecodeMsg(wire.UnwrapBlob(cand[gid]), wire.MsgGraph)
	existing := cg.GetMessages(wire.Graph_Variables)[0]
	cg.V[wire.Graph_Variables] = []wire.Value{
		wire.MessageValue{Msg: mk("aaa")},
		wire.MessageValue{Msg: existing},
	}
	cand[gid] = wire.WrapBlob(wire.EncodeMsg(cg))
	rep := parity.Compare(stock, cand, nil)
	if !rep.Equal() {
		t.Fatalf("permuted VarDefs must canonicalize equal:\n%s", rep.Summary())
	}
}

// TestReceiverWitnessBinding pins the entity-receiver return
// type witness (Phase 8 C3, after V1 BindStockReceiverTypes):
// stock interns one return ID per receiver kind per generation
// and declares it in no assembly, so the comparator binds each
// kind's unique ID to its canonical name; differing numbers on
// the two sides compare equal, while a side carrying two
// different IDs for one kind stays unbound and diffs.
func TestReceiverWitnessBinding(t *testing.T) {
	base := dialect.IDFloor.Uint64()
	receiver := func(name string, op, ret uint64) *wire.Msg {
		c := wire.NewMsg(wire.MsgFuncCaller)
		c.Set(wire.FuncCaller_ID, wire.StringValue("./Assets/Main.fcg:1:1"))
		c.Set(wire.FuncCaller_Name, wire.StringValue(name))
		c.Set(wire.FuncCaller_Type, wire.VarintValue(op))
		c.Set(wire.FuncCaller_ReturnType, wire.VarintValue(ret))
		return c
	}
	withCallers := func(files map[string][]byte, callers ...*wire.Msg) {
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), wire.MsgGraph)
		for _, c := range callers {
			r := wire.NewMsg(wire.MsgRule)
			r.Set(wire.Rule_EventType, wire.VarintValue(base+301))
			r.Set(wire.Rule_CallerData, wire.MessageValue{Msg: c})
			g.Add(wire.Graph_Rules, wire.MessageValue{Msg: r})
		}
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	}

	// Same shapes, different stock/candidate receiver IDs.
	stock := bundleWithIDs(t, base, "")
	cand := bundleWithIDs(t, base, "")
	withCallers(stock, receiver("Invoke ThisEntity", 10000, 100026), receiver("Invoke GetGlobalEntity", 10002, 102737))
	withCallers(cand, receiver("Invoke ThisEntity", 10000, 700001), receiver("Invoke GetGlobalEntity", 10002, 700002))
	if rep := parity.Compare(stock, cand, nil); !rep.Equal() {
		t.Fatalf("receiver witness IDs must canonicalize equal:\n%s", rep.Summary())
	}

	// Two different global-receiver IDs on one side: the witness
	// does not authorize comparison for that kind.
	stock2 := bundleWithIDs(t, base, "")
	cand2 := bundleWithIDs(t, base, "")
	withCallers(stock2, receiver("Invoke GetGlobalEntity", 10002, 102737), receiver("Invoke GetGlobalEntity", 10002, 102738))
	withCallers(cand2, receiver("Invoke GetGlobalEntity", 10002, 700002))
	if rep := parity.Compare(stock2, cand2, nil); rep.Equal() {
		t.Fatalf("ambiguous receiver witness must not compare equal")
	}

	// Derived return IDs of ordinary callers (stock interns
	// entity<T> results per component; no assembly names
	// them) bind by semantic class through the oracle (C8:
	// the C5 ordinal fallback is retired).
	oracle := fakeRetOracle{builtin: map[uint64]string{
		75: "runtime:entity:project/Player.fcg#Player",
		76: "runtime:entity:project/Player.fcg#Player",
		77: "runtime:entity:project/Player.fcg#Other",
	}}
	stock3 := bundleWithIDs(t, base, "")
	cand3 := bundleWithIDs(t, base, "")
	withCallers(stock3, receiver("Invoke GetLocalPlayer", 75, 100029))
	withCallers(cand3, receiver("Invoke GetLocalPlayer", 75, 700001))
	if rep := parity.Compare(stock3, cand3, nil, oracle); !rep.Equal() {
		t.Fatalf("derived return IDs must canonicalize equal:\n%s", rep.Summary())
	}
	// A missing derived return on one side still diffs;
	// shape identity between present IDs is the sema
	// layer's contract, pinned by TestTypeIDsEntityReturn.
	stock4 := bundleWithIDs(t, base, "")
	cand4 := bundleWithIDs(t, base, "")
	withCallers(stock4, receiver("Invoke A", 76, 100029), receiver("Invoke B", 77, 100030))
	withCallers(cand4, receiver("Invoke A", 76, 700001))
	if rep := parity.Compare(stock4, cand4, nil, oracle); rep.Equal() {
		t.Fatalf("missing derived return ID must not compare equal")
	}
}

type fakeRetOracle struct {
	builtin map[uint64]string
	decl    map[string]string
}

func (f fakeRetOracle) BuiltinReturnClass(op uint64) (string, bool) {
	v, ok := f.builtin[op]
	return v, ok
}

func (f fakeRetOracle) DeclaredReturnClass(fileKey, name string) (string, bool) {
	v, ok := f.decl[fileKey+"\x00"+name]
	return v, ok
}

// TestReturnClassOracleBinding pins class-based derived
// return binding (Phase 8 D2): builtin opcode classes and
// declared-func classes name their IDs semantically on both
// sides; a conflicting witness (one class, two IDs in one
// bundle) stays unbound and diffs.
func TestReturnClassOracleBinding(t *testing.T) {
	base := dialect.IDFloor.Uint64()
	receiver := func(name string, op, ret uint64) *wire.Msg {
		c := wire.NewMsg(wire.MsgFuncCaller)
		c.Set(wire.FuncCaller_ID, wire.StringValue("./Assets/Main.fcg:1:1"))
		c.Set(wire.FuncCaller_Name, wire.StringValue(name))
		c.Set(wire.FuncCaller_Type, wire.VarintValue(op))
		c.Set(wire.FuncCaller_ReturnType, wire.VarintValue(ret))
		return c
	}
	withCallers := func(files map[string][]byte, callers ...*wire.Msg) {
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), wire.MsgGraph)
		for _, c := range callers {
			r := wire.NewMsg(wire.MsgRule)
			r.Set(wire.Rule_EventType, wire.VarintValue(base+301))
			r.Set(wire.Rule_CallerData, wire.MessageValue{Msg: c})
			g.Add(wire.Graph_Rules, wire.MessageValue{Msg: r})
		}
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	}
	withFuncDecl := func(files map[string][]byte, pos, name string, ret uint64) {
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), wire.MsgGraph)
		fm := wire.NewMsg(wire.MsgFuncCaller)
		fm.Set(wire.FuncCaller_ID, wire.StringValue(pos))
		fm.Set(wire.FuncCaller_Name, wire.StringValue(name))
		fm.Set(wire.FuncCaller_ReturnType, wire.VarintValue(ret))
		g.Add(wire.Graph_Functions, wire.MessageValue{Msg: fm})
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	}
	oracle := fakeRetOracle{
		builtin: map[uint64]string{75: "runtime:entity:project/Player.fcg#Player"},
		decl:    map[string]string{"./Assets/Main.fcg\x00BossOf": "runtime:thisEntity"},
	}

	// Builtin class: differing numbers, same class -> equal.
	stock := bundleWithIDs(t, base, "")
	cand := bundleWithIDs(t, base, "")
	withCallers(stock, receiver("Invoke GetLocalPlayer", 75, 100029))
	withCallers(cand, receiver("Invoke GetLocalPlayer", 75, 700001))
	if rep := parity.Compare(stock, cand, nil, oracle); !rep.Equal() {
		t.Fatalf("builtin return class must canonicalize equal:\n%s", rep.Summary())
	}

	// Declared class: differing numbers, same class -> equal.
	stock2 := bundleWithIDs(t, base, "")
	cand2 := bundleWithIDs(t, base, "")
	withFuncDecl(stock2, "./Assets/Main.fcg:9:3", "BossOf", 100026)
	withFuncDecl(cand2, "./Assets/Main.fcg:9:3", "BossOf", 700001)
	if rep := parity.Compare(stock2, cand2, nil, oracle); !rep.Equal() {
		t.Fatalf("declared return class must canonicalize equal:\n%s", rep.Summary())
	}

	// Conflicting witness: one class, two IDs on the stock
	// side -> stays unbound and diffs.
	stock3 := bundleWithIDs(t, base, "")
	cand3 := bundleWithIDs(t, base, "")
	withCallers(stock3, receiver("Invoke GetLocalPlayer", 75, 100029), receiver("Invoke GetLocalPlayer", 75, 100030))
	withCallers(cand3, receiver("Invoke GetLocalPlayer", 75, 700001), receiver("Invoke GetLocalPlayer", 75, 700001))
	if rep := parity.Compare(stock3, cand3, nil, oracle); rep.Equal() {
		t.Fatalf("conflicting return-class witness must not compare equal")
	}
}

// TestEventWitnessBinding pins listener event witness
// binding (Phase 8 C8): graph-local listener IDs differ per
// side but bind by listener name; a conflicting name/id
// pairing stays unbound and diffs.
func TestEventWitnessBinding(t *testing.T) {
	base := dialect.IDFloor.Uint64()
	withListener := func(files map[string][]byte, eventID uint64, listener string) {
		gid, _ := assembly.BlobID(nil, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), wire.MsgGraph)
		caller := wire.NewMsg(wire.MsgFuncCaller)
		caller.Set(wire.FuncCaller_ID, wire.StringValue("./Assets/Main.fcg:1:1"))
		caller.Set(wire.FuncCaller_Name, wire.StringValue(listener))
		r := wire.NewMsg(wire.MsgRule)
		r.Set(wire.Rule_EventType, wire.VarintValue(eventID))
		r.Set(wire.Rule_CallerData, wire.MessageValue{Msg: caller})
		g.Add(wire.Graph_Rules, wire.MessageValue{Msg: r})
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	}
	stock := bundleWithIDs(t, base, "")
	cand := bundleWithIDs(t, base, "")
	withListener(stock, 3000, "OnAwake")
	withListener(cand, 3007, "OnAwake")
	if rep := parity.Compare(stock, cand, nil); !rep.Equal() {
		t.Fatalf("listener event witness must canonicalize equal:\n%s", rep.Summary())
	}
	stock2 := bundleWithIDs(t, base, "")
	cand2 := bundleWithIDs(t, base, "")
	withListener(stock2, 3000, "OnAwake")
	withListener(stock2, 3001, "OnAwake")
	withListener(cand2, 3007, "OnAwake")
	if rep := parity.Compare(stock2, cand2, nil); rep.Equal() {
		t.Fatalf("conflicting event witness must not compare equal")
	}
}

func TestComparatorReportsRealDiffs(t *testing.T) {
	stock := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")
	cand := bundleWithIDs(t, dialect.IDFloor.Uint64()*5, "")
	// Rename the graph variable on the candidate side only.
	gid, _ := assembly.BlobID(nil, "Main.fcg")
	g := wire.DecodeMsg(wire.UnwrapBlob(cand[gid]), wire.MsgGraph)
	vd := g.GetMessages(wire.Graph_Variables)[0]
	vd.Set(wire.VarDef_Name, wire.StringValue("renamed"))
	cand[gid] = wire.WrapBlob(wire.EncodeMsg(g))
	rep := parity.Compare(stock, cand, nil)
	if rep.Equal() || len(rep.GraphDiffs()) == 0 {
		t.Fatalf("renamed variable must diff, got: %s", rep.Summary())
	}
	// Inventory asymmetry.
	cand["extra.fcg"] = cand[gid]
	rep = parity.Compare(stock, cand, nil)
	if len(rep.MissingStock()) == 0 {
		t.Fatalf("extra candidate file must be reported, got: %s", rep.Summary())
	}
	// Manifest asymmetry.
	cand2 := bundleWithIDs(t, dialect.IDFloor.Uint64(), "")
	delete(cand2, assembly.ScriptManifestFileName)
	rep = parity.Compare(stock, cand2, nil)
	if rep.Equal() {
		t.Fatalf("missing manifest must diff: %s", rep.Summary())
	}
}

// TestStockOracleSchemaCoverage is the Phase 8R Inc10 schema
// gate: every seed in lab/stock-oracle/seeds.json must have a
// materialized expected/<case>/out from the regen, and every
// decoded message in those stock outputs must be fully
// claimed by wire.Schemas (no unknown fields). A gap here is
// schema drift in wire/schema.go, not a semantic diff.
func TestStockOracleSchemaCoverage(t *testing.T) {
	root := filepath.Join("..", "..", "..", "lab", "stock-oracle")
	raw, err := os.ReadFile(filepath.Join(root, "seeds.json"))
	if err != nil {
		t.Skipf("seeds unavailable: %v", err)
	}
	var doc struct {
		Seeds []struct {
			Case string `json:"case"`
			Run  *bool  `json:"run"`
		} `json:"seeds"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// The matrix row count per case is the materialization
	// contract: an empty out dir is only legal when the
	// frozen matrix says fileCount 0 (stock rejects/panics).
	fileCounts := map[string]int{}
	if mraw, err := os.ReadFile(filepath.Join(root, "expected", "matrix.jsonl")); err == nil {
		for _, line := range strings.Split(string(mraw), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var row struct {
				Case      string `json:"case"`
				FileCount int    `json:"fileCount"`
			}
			if err := json.Unmarshal([]byte(line), &row); err != nil {
				t.Fatal(err)
			}
			fileCounts[row.Case] = row.FileCount
		}
	}
	checked := 0
	for _, s := range doc.Seeds {
		if s.Run != nil && !*s.Run {
			continue
		}
		outDir := filepath.Join(root, "expected", s.Case, "out")
		entries, err := os.ReadDir(outDir)
		if err != nil {
			// Empty out dirs are not tracked by git (stock
			// reject cases with fileCount 0), so a fresh CI
			// checkout has no directory at all: missing is
			// legal exactly when the matrix says 0 files.
			if count, ok := fileCounts[s.Case]; ok && count == 0 && os.IsNotExist(err) {
				entries = nil
			} else {
				t.Errorf("seed %s: expected output missing at %s (regenerate with lab/stock-oracle/run.sh)", s.Case, outDir)
				continue
			}
		}
		files := map[string][]byte{}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(outDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = data
		}
		if want, ok := fileCounts[s.Case]; ok && len(files) != want {
			t.Errorf("seed %s: expected output has %d files, matrix fileCount=%d (regenerate with lab/stock-oracle/run.sh)", s.Case, len(files), want)
		}
		if gaps := parity.UnknownFields(files); len(gaps) > 0 {
			for _, g := range gaps {
				t.Errorf("seed %s: %s", s.Case, g)
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no stock-oracle seeds checked (expected outputs missing?)")
	}
	t.Logf("schema gate: %d seed outputs fully claimed by wire schemas", checked)
}

// TestStockOracleSelfCompare canonicalizes the frozen stock
// outputs in lab/stock-oracle/expected (temp absolute paths
// embedded in blob names are invisible to the comparator,
// which pairs by manifest path). S005 must expose the
// BitwiseNot opcode; S008 the BitwiseCommon selector shape.
func TestStockOracleSelfCompare(t *testing.T) {
	for _, tc := range []struct{ dir, want string }{
		{"S005_unary", "BitwiseNot"},
		{"S008_bitwise", "BitwiseCommon"},
	} {
		outDir := filepath.Join("..", "..", "..", "lab", "stock-oracle", "expected", tc.dir, "out")
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Skipf("stock oracle %s unavailable: %v", tc.dir, err)
		}
		files := map[string][]byte{}
		for _, e := range entries {
			data, err := os.ReadFile(filepath.Join(outDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[e.Name()] = data
		}
		rep := parity.Compare(files, files, nil)
		if !rep.Equal() {
			t.Fatalf("%s self-compare must be equal: %s", tc.dir, rep.Summary())
		}
		bindings, _ := parity.BindingsOf(files, nil)
		found := false
		for name, data := range files {
			if strings.HasSuffix(name, ".fccb") || name == assembly.ScriptManifestFileName {
				continue
			}
			m := wire.DecodeMsg(wire.UnwrapBlob(data), wire.MsgGraph)
			if strings.Contains(parity.CanonicalMsg(m, bindings), tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s canonical graph does not contain %q", tc.dir, tc.want)
		}
	}
}
