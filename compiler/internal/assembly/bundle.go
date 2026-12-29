package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// ScriptManifestFileName is the Studio-visible manifest name
// (V1 emit/files.go).
const ScriptManifestFileName = "ScriptManifest.json"

// Bundle is the materialized output tree: file name -> bytes.
// Names are editor BlobIDs (graphs), BlobID+".fccb"
// (assemblies), and ScriptManifestFileName.
type Bundle struct {
	Files map[string][]byte
}

// Names returns the bundle file names sorted (deterministic
// write order, V3 Bundle.Names).
func (b Bundle) Names() []string {
	out := make([]string, 0, len(b.Files))
	for k := range b.Files {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// BundleInput carries everything Materialize needs. Editor is
// required to name blobs; Manifest may be nil (no manifest file
// materialized), matching V3's mode optionality.
type BundleInput struct {
	Graphs     []emit.EmittedGraph
	Assemblies []emit.EmittedAssembly
	Manifest   *ScriptManifest
	Editor     *toolchain.EditorSnapshot
}

// Materialize encodes graphs/assemblies/manifest into the
// in-memory output tree (V1 MaterializeFiles + V3 Materialize
// guards combined): fail-closed before naming anything when
// diags carries errors, on an empty graph inventory, on a nil
// editor, or on any duplicate output name. Encoding uses the
// typed wire codec (EncodeMsg); a nil Msg encodes empty rather
// than panicking (producers diagnose upstream).
func Materialize(in BundleInput, diags *contract.Bag) (Bundle, *contract.Bag) {
	bag := &contract.Bag{}
	fail := func(rule contract.RuleID, format string, args ...any) (Bundle, *contract.Bag) {
		bag.Errorf(rule, contract.PhaseAssembly, contract.Span{}, format, args...)
		return Bundle{}, bag
	}
	if diags != nil && diags.HasErrors() {
		return fail(RuleAssemblyInvalid, "refusing to materialize bundle with unresolved diagnostics")
	}
	if len(in.Graphs) == 0 {
		return fail(RuleAssemblyInvalid, "empty graph inventory")
	}
	if in.Editor == nil {
		return fail(RuleAssemblyInvalid, "materializing bundle needs an editor snapshot")
	}
	files := make(map[string][]byte, len(in.Graphs)+len(in.Assemblies)+1)
	put := func(name string, payload []byte, path string) bool {
		if name == "" || filepath.Base(name) != name || !filepath.IsLocal(name) {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: path}, "unusable bundle file name %q for %s", name, path)
			return false
		}
		if _, dup := files[name]; dup {
			bag.Errorf(RuleAssemblyDuplicate, contract.PhaseAssembly, contract.Span{Path: path}, "duplicate bundle file name %q for %s", name, path)
			return false
		}
		files[name] = wire.WrapBlob(payload)
		return true
	}
	for _, g := range in.Graphs {
		id, err := EditorBlobID(in.Editor, g.Path)
		if err != nil {
			return fail(RuleAssemblyInvalid, "graph %s: %v", g.Path, err)
		}
		// V1 bundle identity check: a graph message carrying an
		// ID must carry this file's ID (hand-built hermetic
		// messages with no ID field pass; a wrong ID fails).
		if g.Msg != nil {
			if got := g.Msg.GetString(wire.Graph_ID); got != "" && got != id {
				return fail(RuleAssemblyInvalid, "graph identity %q does not bind to path %s", got, g.Path)
			}
		}
		if !put(id, wire.EncodeMsg(g.Msg), g.Path) {
			return Bundle{}, bag
		}
	}
	for _, a := range in.Assemblies {
		id, err := EditorBlobID(in.Editor, a.Path)
		if err != nil {
			return fail(RuleAssemblyInvalid, "assembly %s: %v", a.Path, err)
		}
		if !put(id+".fccb", wire.EncodeMsg(a.Msg), a.Path) {
			return Bundle{}, bag
		}
	}
	if in.Manifest != nil {
		data, err := json.MarshalIndent(in.Manifest, "", "  ")
		if err != nil {
			return fail(RuleAssemblyInvalid, "manifest encode: %v", err)
		}
		if _, dup := files[ScriptManifestFileName]; dup {
			return fail(RuleAssemblyDuplicate, "duplicate bundle file name %q", ScriptManifestFileName)
		}
		// Stock manifests end at the closing brace with no
		// trailing newline (18/18 lab/stock-oracle outputs;
		// Phase 6 probe). V1 appended one; stock wins.
		files[ScriptManifestFileName] = data
	}
	return Bundle{Files: files}, bag
}

// WriteBundle publishes b to outDir atomically (transplanted
// from V3 session.WriteBundle, the safer shape V1 evaluated
// against): files are written sorted into a staged sibling
// temp directory, the previous tree (if any) moves to a unique
// backup name, the staged tree renames into place, and the
// backup is restored if the swap rename fails. Readers never
// observe a half-written tree; a failed write leaves the
// previous tree intact and no stage/backup litter behind.
func WriteBundle(outDir string, b Bundle) error {
	if len(b.Files) == 0 {
		return fmt.Errorf("assembly: refusing to write empty bundle")
	}
	for name := range b.Files {
		if name == "" || filepath.Base(name) != name || !filepath.IsLocal(name) {
			return fmt.Errorf("assembly: unusable bundle file name %q", name)
		}
	}
	parent := filepath.Dir(filepath.Clean(outDir))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, "."+filepath.Base(filepath.Clean(outDir))+".stage-*")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	// File writes are independent (distinct paths in the staged
	// tree): run them on the pool and report the first failure
	// in sorted-name order, so the error is deterministic.
	names := b.Names()
	errs := make([]error, len(names))
	parallel.ForContext(context.Background(), parallel.DefaultWorkers(), len(names), func(_, i int) {
		errs[i] = os.WriteFile(filepath.Join(stage, names[i]), b.Files[names[i]], 0o644)
	})
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	backup := ""
	if _, err := os.Stat(outDir); err == nil {
		tmp, err := os.MkdirTemp(parent, "."+filepath.Base(filepath.Clean(outDir))+".old-")
		if err != nil {
			return err
		}
		// MkdirTemp created the directory; remove it so Rename
		// can take the name.
		if err := os.Remove(tmp); err != nil {
			return err
		}
		backup = tmp
		if err := os.Rename(outDir, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, outDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, outDir)
		}
		return err
	}
	cleanup = false
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}
