package validate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/contract"
	engine "craftland/compiler/internal/compiler"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/testenv"
	"craftland/compiler/internal/validate"
)

const testManifest = "ScriptManifest.json"

type validState struct {
	files     map[string][]byte
	identity  contract.BundleIdentity
	proof     contract.Proof
	ctx       *generation.Context
	editorGen string
}

// setupValid builds a fully hermetic bundle from the committed fixture
// toolchain. It never reads the stock compiler, so validator controls run
// in T1 CI.
func setupValid(t *testing.T) validState {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tc, err := testenv.NewToolchain(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	in, genCtx, err := testenv.Load(repoRoot, "mini", editorGen, tc)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := engine.NewBackendWithRegistry(tc.Registry).Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("compile fixture: %v", err)
	}
	return validState{
		files: bundle.Files, identity: bundle.Identity, proof: bundle.Proof,
		ctx: genCtx, editorGen: editorGen,
	}
}

func cloneFiles(in map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(in))
	for k, v := range in {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

func optionsFor(s validState, files map[string][]byte) validate.Options {
	return validate.Options{
		Files: files, Identity: s.identity, Proof: contract.ProofFor(s.identity, files),
		Context: s.ctx, EditorGenDir: s.editorGen,
		Opcodes: map[string]uint64{
			"InvokeGraphFunc": 1012, "StartGraphFunc": 1013,
			"SetGraphField": 2002, "GetGraphField": 2003, "GlobalEntity": 10002,
		},
	}
}

func decodeManifest(t *testing.T, files map[string][]byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(files[testManifest], &doc); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	return doc
}

func writeManifest(t *testing.T, files map[string][]byte, doc map[string]any) {
	t.Helper()
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files[testManifest] = append(data, '\n')
}

func sqlDepend(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	dep, ok := doc["ScriptDepend"].(map[string]any)
	if !ok || len(dep) == 0 {
		t.Fatal("missing ScriptDepend")
	}
	return dep
}

func graphIDForPath(t *testing.T, doc map[string]any, suffix string) string {
	t.Helper()
	inventory, _ := doc["GraphID2Path"].(map[string]any)
	for id, raw := range inventory {
		if path, _ := raw.(string); strings.HasSuffix(path, suffix) {
			return id
		}
	}
	t.Fatalf("no graph for %s", suffix)
	return ""
}

func TestValidBundlePassesIndependentValidator(t *testing.T) {
	s := setupValid(t)
	if err := validate.ValidateErr(optionsFor(s, cloneFiles(s.files))); err != nil {
		t.Fatalf("valid bundle rejected: %v", err)
	}
	res := validate.Validate(optionsFor(s, cloneFiles(s.files)))
	if !res.Valid || len(res.Errors) != 0 {
		t.Fatalf("result = %+v", res)
	}
}

func TestNegativeControls(t *testing.T) {
	s := setupValid(t)

	t.Run("proof tamper", func(t *testing.T) {
		files := cloneFiles(s.files)
		opts := optionsFor(s, files)
		opts.Proof.ManifestDigest = "deadbeef"
		if err := validate.ValidateErr(opts); err == nil || !strings.Contains(err.Error(), "proof") {
			t.Fatalf("error = %v, want proof failure", err)
		}
	})
	t.Run("identity tamper", func(t *testing.T) {
		files := cloneFiles(s.files)
		opts := optionsFor(s, files)
		opts.Identity.Key = strings.Repeat("0", 64)
		if err := validate.ValidateErr(opts); err == nil || !strings.Contains(err.Error(), "identity") {
			t.Fatalf("error = %v, want identity failure", err)
		}
	})
	t.Run("file content tamper", func(t *testing.T) {
		files := cloneFiles(s.files)
		opts := optionsFor(s, files)
		for name := range files {
			if name != testManifest {
				files[name] = append(files[name], 0)
				break
			}
		}
		if err := validate.ValidateErr(opts); err == nil {
			t.Fatal("file tamper accepted")
		}
	})
	t.Run("owner PropID mismatch", func(t *testing.T) {
		files := cloneFiles(s.files)
		// Find a declared component property from the emitted assembly.
		var propID, ownerID uint64
		for name, data := range files {
			if !strings.HasSuffix(name, ".fccb") {
				continue
			}
			asm := wire.DecodeMsg(wire.UnwrapBlob(data), "Assembly")
			if wire.MsgStr(asm, 5) != "./Assets/Comp.fcc" {
				continue
			}
			tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
			for _, comp := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
				ownerID, _ = wire.MsgVar(comp, wire.TypeCompFieldID)
				if ids := wire.MsgPacked(comp, wire.TypeCompFieldProps); len(ids) > 0 {
					propID = ids[0]
				}
			}
		}
		if propID == 0 || ownerID == 0 {
			t.Fatal("fixture assembly has no component property")
		}
		doc := decodeManifest(t, files)
		dep := sqlDepend(t, doc)
		var row map[string]any
		for _, raw := range dep {
			row, _ = raw.(map[string]any)
			break
		}
		wrongOwner := ownerID + 777777
		row["PartialPropItems"] = map[string]any{
			fmt.Sprint(wrongOwner): []any{float64(propID)},
		}
		writeManifest(t, files, doc)
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "PropID") {
			t.Fatalf("error = %v, want owner/PropID failure", err)
		}
	})
	t.Run("unresolved event declaration", func(t *testing.T) {
		files := cloneFiles(s.files)
		doc := decodeManifest(t, files)
		dep := sqlDepend(t, doc)
		var row map[string]any
		for _, raw := range dep {
			row, _ = raw.(map[string]any)
			break
		}
		unused := uint64(0)
		for id := s.ctx.Profile.Floor - 1; id > 1; id-- {
			if !s.ctx.StableOperand("event", id) {
				unused = id
				break
			}
		}
		if unused == 0 {
			t.Fatal("cannot find unused reserved event ID")
		}
		row["EventItems"] = []any{float64(unused)}
		writeManifest(t, files, doc)
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "EventItems") {
			t.Fatalf("error = %v, want event resolution failure", err)
		}
	})
	t.Run("unresolved return type", func(t *testing.T) {
		files := cloneFiles(s.files)
		doc := decodeManifest(t, files)
		gid := graphIDForPath(t, doc, "Main.fcg")
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), "Graph")
		fns := wire.MsgList(g, wire.GraphFieldFunctions)
		if len(fns) == 0 {
			t.Fatal("Main graph has no function")
		}
		unused := uint64(0)
		for id := s.ctx.Profile.Floor - 1; id > 1; id-- {
			if s.ctx.ScalarNames()[id] == "" && len(s.ctx.Registry.TypeAliases[id]) == 0 && s.ctx.Registry.Enums[id] == "" {
				unused = id
				break
			}
		}
		if unused == 0 {
			t.Fatal("cannot find unused reserved type ID")
		}
		fns[0].V[wire.FuncCallerFieldReturnType] = []any{unused}
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g, "Graph"))
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "unresolved return type") {
			t.Fatalf("error = %v, want signature failure", err)
		}
	})
	t.Run("missing graph link dependency", func(t *testing.T) {
		files := cloneFiles(s.files)
		doc := decodeManifest(t, files)
		gid := graphIDForPath(t, doc, "Main.fcg")
		dep := sqlDepend(t, doc)
		row, ok := dep[gid].(map[string]any)
		if !ok {
			t.Fatalf("missing ScriptDepend row for Main (%s)", gid)
		}
		delete(row, "Scripts")
		writeManifest(t, files, doc)
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "graph link") {
			t.Fatalf("error = %v, want graph link failure", err)
		}
	})
	t.Run("unknown wire field", func(t *testing.T) {
		files := cloneFiles(s.files)
		doc := decodeManifest(t, files)
		gid := graphIDForPath(t, doc, "Main.fcg")
		inner := wire.UnwrapBlob(files[gid])
		tampered := append(append([]byte(nil), inner...),
			wire.EncodeFields([]wire.RawField{{Num: 99, Wire: 0, Var: 1}})...)
		files[gid] = wire.WrapBlob(tampered)
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "unknown Graph") {
			t.Fatalf("error = %v, want unknown-field failure", err)
		}
	})
	t.Run("missing graph blob", func(t *testing.T) {
		files := cloneFiles(s.files)
		doc := decodeManifest(t, files)
		gid := graphIDForPath(t, doc, "Uses.fcg")
		delete(files, gid)
		err := validate.ValidateErr(optionsFor(s, files))
		if err == nil || !strings.Contains(err.Error(), "missing graph blob") {
			t.Fatalf("error = %v, want missing graph failure", err)
		}
	})
}

func TestParallelValidationDeterministic(t *testing.T) {
	s := setupValid(t)
	for _, workers := range []int{0, 1, 2, 4, 8} {
		opts := optionsFor(s, cloneFiles(s.files))
		opts.Workers = workers
		if err := validate.ValidateErr(opts); err != nil {
			t.Fatalf("valid bundle rejected with workers=%d: %v", workers, err)
		}
	}

	files := cloneFiles(s.files)
	doc := decodeManifest(t, files)
	inventory, _ := doc["GraphID2Path"].(map[string]any)
	unused := uint64(0)
	for id := s.ctx.Profile.Floor - 1; id > 1; id-- {
		if s.ctx.ScalarNames()[id] == "" && len(s.ctx.Registry.TypeAliases[id]) == 0 && s.ctx.Registry.Enums[id] == "" {
			unused = id
			break
		}
	}
	if unused == 0 {
		t.Fatal("cannot find unused reserved type ID")
	}
	corrupted := 0
	for gid := range inventory {
		g := wire.DecodeMsg(wire.UnwrapBlob(files[gid]), "Graph")
		fns := wire.MsgList(g, wire.GraphFieldFunctions)
		if len(fns) == 0 {
			continue
		}
		fns[0].V[wire.FuncCallerFieldReturnType] = []any{unused}
		files[gid] = wire.WrapBlob(wire.EncodeMsg(g, "Graph"))
		corrupted++
	}
	if corrupted == 0 {
		t.Fatal("fixture has no graph functions to corrupt")
	}
	want := ""
	for _, workers := range []int{1, 2, 4, 8} {
		opts := optionsFor(s, cloneFiles(files))
		opts.Workers = workers
		err := validate.ValidateErr(opts)
		if err == nil {
			t.Fatalf("corrupted bundle accepted with workers=%d", workers)
		}
		if want == "" {
			want = err.Error()
			continue
		}
		if err.Error() != want {
			t.Fatalf("workers=%d error changed: got %q, want %q", workers, err.Error(), want)
		}
	}
}

func TestUnknownTopLevelFileIsReported(t *testing.T) {
	// A proof computed over an extra file still must fail structural checks:
	// the validator rejects unreferenced graph-like blobs.
	s := setupValid(t)
	files := cloneFiles(s.files)
	files["unknown-graph-blob"] = s.files[graphIDForPath(t, decodeManifest(t, files), "Main.fcg")]
	if err := validate.ValidateErr(optionsFor(s, files)); err == nil || !strings.Contains(err.Error(), "unreferenced graph blob") {
		t.Fatalf("error = %v, want unreferenced blob failure", err)
	}
	if !bytes.Equal(files[testManifest], s.files[testManifest]) {
		t.Fatal("manifest unexpectedly mutated")
	}
}
