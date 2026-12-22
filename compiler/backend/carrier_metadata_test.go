package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/testenv"
)

type nominalCarrierProbe struct {
	name, module, base, scalar string
	id                         uint64
}

// Use the declarations for nominal type and storage information, and the
// pinned mirror for identity. The oracle still decides whether each compiled
// probe accepts and how it encodes the operand.
func TestParityCarrierMetadataWithStock(t *testing.T) {
	stock, libraries := testenv.TestToolchain(t)
	bs, err := emit.LoadBuiltinSymbol(filepath.Join(libraries, "BuiltinSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := loader.LoadCallables(libraries, bs); err != nil {
		t.Fatal(err)
	}

	var carriers []nominalCarrierProbe
	modules := map[string]bool{}
	for _, module := range slices.Sorted(maps.Keys(bs.DeclarationFiles)) {
		for _, decl := range bs.DeclarationFiles[module].Decls {
			if decl.Kind != "type" || decl.NominalBase == "" {
				continue
			}
			id := bs.ComponentMirror[module][decl.Name].ID
			if id == 0 {
				continue
			}
			root, seen := decl.NominalBase, map[string]bool{decl.Name: true}
			for bs.NominalBases[root] != "" && !seen[root] {
				seen[root] = true
				root = bs.NominalBases[root]
			}
			if root == "int" || root == "string" {
				carriers = append(carriers, nominalCarrierProbe{decl.Name, module, decl.NominalBase, root, id})
			}
		}
	}

	type pair struct{ from, to nominalCarrierProbe }
	var accepted, rejected []pair
	for _, from := range carriers {
		for _, to := range carriers {
			if from.id == to.id && from.name != to.name && from.scalar == to.scalar {
				accepted = append(accepted, pair{from, to})
				modules[from.module], modules[to.module] = true, true
			}
		}
	}
	// Choose a distinct sibling at the same base for each source alias. A
	// common scalar encoding or immediate base must not confer identity.
	seen := map[string]bool{}
	for _, p := range accepted {
		if seen[p.from.name] {
			continue
		}
		seen[p.from.name] = true
		for _, sibling := range carriers {
			if sibling.id != p.from.id && sibling.base == p.from.base && sibling.scalar == p.from.scalar {
				rejected = append(rejected, pair{p.from, sibling})
				modules[sibling.module] = true
				break
			}
		}
	}
	if len(accepted) == 0 || len(rejected) == 0 {
		t.Fatalf("incomplete OB56 carrier matrix: %d alias directions, %d distinct siblings", len(accepted), len(rejected))
	}

	var imports, editor, graph strings.Builder
	for _, module := range slices.Sorted(maps.Keys(modules)) {
		fmt.Fprintf(&imports, "import %q as %s\n", module, strings.TrimSuffix(module, ".fcc"))
	}
	editor.WriteString(imports.String())
	graph.WriteString(imports.String())
	graph.WriteString("import \"EditorGenLib.fcc\" as Editor\n[platform_client]\nstatic graph Probe {\n")

	type item struct {
		Name  string
		Value any
	}
	type enum struct {
		ID    int
		Name  string
		Items []item
	}
	var enums []enum
	enumNames := map[nominalCarrierProbe]string{}
	for i, p := range accepted {
		name := enumNames[p.from]
		if name == "" {
			name = fmt.Sprintf("EResCarrier%d", len(enums))
			var value any = len(enums) + 901
			if p.from.scalar == "string" {
				value = fmt.Sprintf("carrier-probe-%d", len(enums))
			}
			fmt.Fprintf(&editor, "[element %s]\nenum %s { First }\n", p.from.name, name)
			enums = append(enums, enum{-201 - len(enums), name, []item{{"First", value}}})
			enumNames[p.from] = name
		}
		fmt.Fprintf(&graph, "  func Accept%d(direct %s) %s {\n    var items = List<%s>{direct, %s.First}\n    return %s.First\n  }\n",
			i, p.from.name, p.to.name, p.to.name, name, name)
	}
	graph.WriteString("}\n")
	symbols, err := json.Marshal(map[string]any{
		"NameSpace": map[string]any{"Name": "AAAA", "ID": 0, "UIDSeed": 100017},
		"FileSpaces": []any{map[string]any{
			"Path": loader.EditorGenLibrary, "Symbol": map[string]any{"Enums": enums},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	stage := func(t *testing.T, source string) string {
		t.Helper()
		work := t.TempDir()
		for path, data := range map[string][]byte{
			"Assets/Probe.fcg":               []byte(source),
			"EditorGen/EditorGenLib.fcc":     []byte(editor.String()),
			"EditorGen/EditorGenSymbol.json": symbols,
		} {
			path = filepath.Join(work, path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return work
	}
	t.Logf("generated %d alias directions and %d distinct-sibling controls from OB56 metadata", len(accepted), len(rejected))
	t.Run("aliases", func(t *testing.T) {
		assertParityWithStock(t, stage(t, graph.String()), stock, libraries)
	})
	for _, p := range rejected {
		t.Run("reject/"+p.from.name+"-to-"+p.to.name, func(t *testing.T) {
			source := imports.String() + fmt.Sprintf("import \"EditorGenLib.fcc\" as Editor\n[platform_client]\nstatic graph Probe {\n  func Run() {\n    var values = List<%s>{%s.First}\n  }\n}\n", p.to.name, enumNames[p.from])
			work := stage(t, source)
			line := strings.Count(imports.String(), "\n") + 5
			out, err := testenv.RunStockCompiler(t, work, stock)
			if err == nil || !bytes.Contains(out, []byte("Error_GenericMissmatch")) ||
				!bytes.Contains(out, []byte(fmt.Sprintf("Probe.fcg:%d:", line))) {
				t.Fatalf("expected stock generic rejection at Probe.fcg:%d: %v\n%s", line, err, out)
			}
			in := testenv.LoadInputsAt(t, work, filepath.Join(work, "EditorGen"), stock, libraries)
			bundle, err := New().Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
			if err != nil && !bundle.Validation.Valid {
				for _, d := range bundle.Diagnostics {
					if d.File == "Probe.fcg" && d.Line == line && d.Code == "local-value" {
						return
					}
				}
			}
			t.Fatalf("expected candidate generic initializer rejection at Probe.fcg:%d: %v, %+v", line, err, bundle.Diagnostics)
		})
	}
}
