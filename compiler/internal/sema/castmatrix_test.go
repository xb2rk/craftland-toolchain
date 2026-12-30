package sema

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// castMatrixSpec mirrors testdata/corpus_v1/sema-cast-matrix/
// matrix.json: stock-probed cast and default verdict matrices
// (fccompile dac143c3, 2026-12-30). Keys are "src|dst" /
// "param|defaultLit"; verdicts are "accept"/"reject" at the
// sema layer (decl-init cast position / default+call binding).
type castMatrixSpec struct {
	Lib        string            `json:"lib"`
	Targets    []string          `json:"targets"`
	LitSources map[string]string `json:"litSources"`
	RunSources []string          `json:"runSources"`
	Lit        map[string]string `json:"lit"`
	Run        map[string]string `json:"run"`
	DefParams  []string          `json:"defParams"`
	DefLits    map[string]string `json:"defLits"`
	Def        map[string]string `json:"def"`
	Extra      []struct {
		Name   string `json:"name"`
		Code   string `json:"code"`
		Expect string `json:"expect"`
	} `json:"extra"`
}

// TestCastMatrixStockVerdicts pins the full stock cast matrix
// (336 cells) and parameter-default matrix (112 cells) plus
// corner targets (Int64/Number/LocString/UUID/Map). Each cell
// compiles a one-func snippet against the shared lib and
// compares the sema verdict to the recorded stock verdict.
func TestCastMatrixStockVerdicts(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-cast-matrix")
	raw, err := os.ReadFile(filepath.Join(root, "matrix.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec castMatrixSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("matrix.json: %v", err)
	}
	verdict := func(main string) string {
		bag := &contract.Bag{}
		libF := parser.ParseFile(source.File{ID: contract.FileID(1), Path: "Assets/Lib.fcc", Bytes: []byte(spec.Lib)}, bag)
		mainF := parser.ParseFile(source.File{ID: contract.FileID(2), Path: "Assets/Main.fcg", Bytes: []byte(main)}, bag)
		if libF == nil || mainF == nil {
			t.Fatalf("parse nil: %v", bag.Items())
		}
		if bag.HasErrors() {
			return "reject"
		}
		reg := Build([]*ast.File{libF, mainF}, nil, nil, nil)
		res := CheckProgram(reg, []*ast.File{libF, mainF}, PlatformGate{})
		if res.Diags.HasErrors() {
			return "reject"
		}
		return "accept"
	}
	wrap := func(body string) string {
		return "import \"./Lib.fcc\" as Lib\n\n[platform_server]\ngraph Main {\n  " + body + "\n}\n"
	}
	check := func(name, main, want string) {
		t.Run(name, func(t *testing.T) {
			if got := verdict(main); got != want {
				t.Errorf("%s: verdict = %s, want stock %s", name, got, want)
			}
		})
	}
	for srcName, expr := range spec.LitSources {
		for _, dst := range spec.Targets {
			want, ok := spec.Lit[srcName+"|"+dst]
			if !ok {
				t.Fatalf("matrix.json missing lit cell %s|%s", srcName, dst)
			}
			check("lit/"+srcName+"->"+dst, wrap("func F() int { var y "+dst+" = "+expr+" as "+dst+"; return 1 }"), want)
		}
	}
	for _, src := range spec.RunSources {
		for _, dst := range spec.Targets {
			want, ok := spec.Run[src+"|"+dst]
			if !ok {
				t.Fatalf("matrix.json missing run cell %s|%s", src, dst)
			}
			check("run/"+src+"->"+dst, wrap("func F(p "+src+") int { var y "+dst+" = p as "+dst+"; return 1 }"), want)
		}
	}
	for _, pt := range spec.DefParams {
		for litName, lit := range spec.DefLits {
			want, ok := spec.Def[pt+"|"+litName]
			if !ok {
				t.Fatalf("matrix.json missing def cell %s|%s", pt, litName)
			}
			check("def/"+pt+"="+litName, wrap("func G(a "+pt+" = "+lit+") int { return 1 }\n  func F() int { return G() }"), want)
		}
	}
	for _, ex := range spec.Extra {
		check("extra/"+ex.Name, wrap(ex.Code), ex.Expect)
	}
}
