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

// ScriptManifestFileName is the Studio-visible manifest name.
const ScriptManifestFileName = "ScriptManifest.json"

// Bundle is the materialized output tree: file name -> bytes.
// Names are editor BlobIDs (graphs), BlobID+".fccb"
// (assemblies), and ScriptManifestFileName.
type Bundle struct {
	Files map[string][]byte
	// Msgs carries the exact messages Materialize encoded
	// into Files this run (bundle file name -> message),
	// graphs and assemblies. Nil for bundles loaded from
	// cache or hand-built in tests. Correspondence is by
	// construction (the same loop encodes and records);
	// validate may skip re-decoding entries present here.
	Msgs map[string]*wire.Msg
}

// Names returns the bundle file names sorted (deterministic write order).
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
// materialized).
type BundleInput struct {
	Graphs     []emit.EmittedGraph
	Assemblies []emit.EmittedAssembly
	Manifest   *ScriptManifest
	Editor     *toolchain.EditorSnapshot
}

// Materialize encodes graphs/assemblies/manifest into the
// in-memory output tree: fail-closed before naming anything when
// diags carries errors, on a wholly empty inventory (no graphs,
// no assemblies, no manifest — a manifest-only bundle is a
// legal header-only project output), on a nil editor, or on
// any duplicate output name. Encoding uses the typed wire
// codec (EncodeMsg); a nil Msg encodes empty rather than
// panicking (producers diagnose upstream).
func Materialize(in BundleInput, diags *contract.Bag) (Bundle, *contract.Bag) {
	bag := &contract.Bag{}
	fail := func(rule contract.RuleID, format string, args ...any) (Bundle, *contract.Bag) {
		bag.Errorf(rule, contract.PhaseAssembly, contract.Span{}, format, args...)
		return Bundle{}, bag
	}
	if diags != nil && diags.HasErrors() {
		return fail(RuleAssemblyInvalid, "refusing to materialize bundle with unresolved diagnostics")
	}
	if len(in.Graphs) == 0 && len(in.Assemblies) == 0 && in.Manifest == nil {
		return fail(RuleAssemblyInvalid, "empty graph inventory")
	}
	if in.Editor == nil {
		return fail(RuleAssemblyInvalid, "materializing bundle needs an editor snapshot")
	}
	files := make(map[string][]byte, len(in.Graphs)+len(in.Assemblies)+1)
	// Encoding is independent per item, so naming (EditorBlobID,
	// a pure editor-table lookup) and wire encoding fan out on
	// the pool into per-index slots.
	// The merge below replays the original order-sensitive
	// semantics exactly: the first failure in input order wins,
	// duplicate names are detected against earlier slots only,
	// and a failure discards the whole bundle.
	type encodedItem struct {
		name     string
		payload  []byte // wrapped blob, ready to store
		path     string
		kind     string // "graph" | "assembly" (error wording)
		msg      *wire.Msg
		blobErr  error
		identGot string // non-empty: graph identity mismatch detail
		identID  string
	}
	items := make([]encodedItem, 0, len(in.Graphs)+len(in.Assemblies))
	for _, g := range in.Graphs {
		items = append(items, encodedItem{path: g.Path, kind: "graph"})
	}
	for _, a := range in.Assemblies {
		items = append(items, encodedItem{path: a.Path, kind: "assembly"})
	}
	items = parallel.Map(context.Background(), parallel.DefaultWorkers(), len(items), func(i int) (it encodedItem) {
		it = items[i]
		id, err := EditorBlobID(in.Editor, it.path)
		if err != nil {
			it.blobErr = err
			return
		}
		var msg *wire.Msg
		var name string
		if it.kind == "graph" {
			g := in.Graphs[i]
			msg = g.Msg
			name = id
			// Bundle identity check: a graph message carrying an
			// ID must carry this file's ID (hand-built hermetic
			// messages with no ID field pass; a wrong ID fails).
			if msg != nil {
				if got := msg.GetString(wire.Graph_ID); got != "" && got != id {
					it.identGot, it.identID = got, it.path
					return
				}
			}
		} else {
			msg = in.Assemblies[i-len(in.Graphs)].Msg
			name = id + ".fccb"
		}
		it.name = name
		it.msg = msg
		it.payload = wire.WrapBlob(wire.EncodeMsg(msg))
		return
	})
	for _, it := range items {
		if it.blobErr != nil {
			return fail(RuleAssemblyInvalid, "%s %s: %v", it.kind, it.path, it.blobErr)
		}
		if it.identGot != "" {
			return fail(RuleAssemblyInvalid, "graph identity %q does not bind to path %s", it.identGot, it.identID)
		}
		if it.name == "" || filepath.Base(it.name) != it.name || !filepath.IsLocal(it.name) {
			bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{Path: it.path}, "unusable bundle file name %q for %s", it.name, it.path)
			return Bundle{}, bag
		}
		if _, dup := files[it.name]; dup {
			bag.Errorf(RuleAssemblyDuplicate, contract.PhaseAssembly, contract.Span{Path: it.path}, "duplicate bundle file name %q for %s", it.name, it.path)
			return Bundle{}, bag
		}
		files[it.name] = it.payload
	}
	msgs := make(map[string]*wire.Msg, len(items))
	for _, it := range items {
		if it.msg != nil {
			msgs[it.name] = it.msg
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
		// trailing newline (18/18 lab/stock-oracle outputs).
		// Do not append one.
		files[ScriptManifestFileName] = data
	}
	return Bundle{Files: files, Msgs: msgs}, bag
}

// WriteBundle publishes b to outDir atomically: files are
// written sorted into a staged sibling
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
	errs := parallel.Map(context.Background(), parallel.DefaultWorkers(), len(names), func(i int) error {
		return os.WriteFile(filepath.Join(stage, names[i]), b.Files[names[i]], 0o644)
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
