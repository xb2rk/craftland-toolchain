package emit_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"craftland/compiler-v3/internal/parity"
	"craftland/compiler-v3/internal/wire"
)

// TestEmitParityStock is the increment-6 exit gate: run the stock
// fccompile on the project, then canonical-compare every graph blob
// against v3 emit output. Env-gated (FC_STOCK_PARITY=1 plus the
// usual FC_RELEASE_ROOT/FC_PROJECT_ROOT/FC_EDITOR_ROOT).
func TestEmitParityStock(t *testing.T) {
	if os.Getenv("FC_STOCK_PARITY") == "" {
		t.Skip("FC_STOCK_PARITY not set")
	}
	projAssets := os.Getenv("FC_PROJECT_ROOT")
	editorRoot := os.Getenv("FC_EDITOR_ROOT")
	if projAssets == "" || editorRoot == "" {
		t.Skip("FC_PROJECT_ROOT/FC_EDITOR_ROOT not set")
	}
	stock := os.Getenv("FC_STOCK_EXE")
	if stock == "" {
		stock = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release", "fccompile.exe")
	}
	if _, err := os.Stat(stock); err != nil {
		t.Skipf("stock fccompile not found: %v", err)
	}
	out := emitRealProject(t)
	projectRoot := filepath.Dir(projAssets)
	stockOut := filepath.Join(t.TempDir(), "stock-out")
	if err := os.MkdirAll(stockOut, 0o755); err != nil {
		t.Fatal(err)
	}
	// Stock resolves -s relative to the parent of -i: stage a temp
	// project root with a copy of Assets + EditorGenSymbol.json
	// (same arrangement as lab/stock-oracle/run.sh). The real
	// project tree is never written to.
	_ = projectRoot
	workDir := t.TempDir()
	assetsCopy := filepath.Join(workDir, "Assets")
	if err := copyTree(projAssets, assetsCopy); err != nil {
		t.Fatal(err)
	}
	symBytes, err := os.ReadFile(filepath.Join(editorRoot, "EditorGenSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "EditorGenSymbol.json"), symBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, stock, "-i", assetsCopy, "-o", stockOut, "-e", editorRoot, "-s", "EditorGenSymbol.json", "-g")
	cmd.Dir = workDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("stock compile failed: %v\n%s", err, truncate(string(output), 3000))
	}
	manifestBytes, err := os.ReadFile(filepath.Join(stockOut, "ScriptManifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		GraphID2Path map[string]string `json:"GraphID2Path"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	stockByPath := map[string]string{}
	shownPaths := 0
	for id, p := range manifest.GraphID2Path {
		if shownPaths < 3 {
			t.Logf("manifest %q -> %q", id, p)
			shownPaths++
		}
		stockByPath[normStockPath(p)] = id
	}
	// Stock graph IDs embed the absolute staging path; map them to
	// our editor BlobIDs (same relative graph) for string fields.
	gen, _ := loadRealProject(t)
	stockIDToOurs := map[string]string{}
	for rel, id := range stockByPath {
		stockIDToOurs[id] = gen.GraphID(rel)
	}
	equal, diff, missing := 0, 0, 0
	shown := 0
	for _, g := range out.Graphs {
		id, ok := stockByPath[normStockPath(g.Path)]
		if !ok {
			missing++
			if shown < 10 {
				t.Logf("missing stock blob for %s", g.Path)
				shown++
			}
			continue
		}
		stockBytes, err := os.ReadFile(filepath.Join(stockOut, id))
		if err != nil {
			missing++
			t.Logf("read stock blob %s: %v", g.Path, err)
			continue
		}
		ours := wire.WrapBlob(wire.EncodeMsg(stripGraphID(g.Msg), "Graph"))
		ok, diffStr := parity.CompareBlobs(normalizeStockPaths(stockBytes, assetsCopy, stockIDToOurs), ours, "Graph")
		if ok {
			equal++
		} else {
			diff++
			if shown < 1000 {
				t.Logf("diff %s: %s", g.Path, truncate(diffStr, 400))
				shown++
			}
		}
	}
	t.Logf("parity equal=%d diff=%d missing=%d of %d graphs", equal, diff, missing, len(out.Graphs))
	if diff+missing > 0 {
		t.Fatalf("parity: %d diff, %d missing (see log)", diff, missing)
	}
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// normalizeGraphID drops the Graph registration ID field: stock
// derives it from the absolute staging path, while v3 derives it
// from the real project path (editor BlobID) — a staging artifact,
// not graph semantics. Stock blobs arrive wrapped (envelope field
// 2); unwrap, strip, re-wrap so CompareBlobs sees bare Graph bytes.
func normalizeGraphID(blob []byte) []byte {
	m := wire.DecodeMsg(wire.UnwrapBlob(blob), "Graph")
	if m == nil {
		return blob
	}
	return wire.WrapBlob(wire.EncodeMsg(stripGraphID(m), "Graph"))
}

func stripGraphID(m *wire.Msg) *wire.Msg {
	if m == nil {
		return m
	}
	out := &wire.Msg{V: map[int][]any{}}
	for k, v := range m.V {
		if k != wire.GraphFieldID {
			out.V[k] = v
		}
	}
	for _, f := range m.U {
		if f.Num != wire.GraphFieldID {
			out.U = append(out.U, f)
		}
	}
	return out
}

// normalizeStockPaths rewrites the absolute staging prefix in
// stock position strings to the display form ./Assets/... and
// strips the Graph registration ID (see normalizeGraphID).
func normalizeStockPaths(blob []byte, assetsCopy string, idMap map[string]string) []byte {
	m := wire.DecodeMsg(wire.UnwrapBlob(blob), "Graph")
	if m == nil {
		return blob
	}
	prefix := filepath.ToSlash(assetsCopy) + "/"
	var walk func(msg *wire.Msg)
	walk = func(msg *wire.Msg) {
		for f, vals := range msg.V {
			for i, v := range vals {
				switch t := v.(type) {
				case string:
					s := strings.ReplaceAll(t, prefix, "./Assets/")
					if mapped, ok := idMap[s]; ok {
						s = mapped
					}
					msg.V[f][i] = s
				case *wire.Msg:
					walk(t)
				}
			}
		}
	}
	walk(m)
	return wire.WrapBlob(wire.EncodeMsg(stripGraphID(m), "Graph"))
}

func normStockPath(p string) string {
	p = filepath.ToSlash(p)
	if i := strings.Index(p, "/Assets/"); i >= 0 {
		return p[i+len("/Assets/"):]
	}
	p = strings.TrimPrefix(p, "./Assets/")
	p = strings.TrimPrefix(p, "Assets/")
	return p
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
