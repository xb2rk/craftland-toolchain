package parser_test

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/testenv"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite corpus AST golden file")

// serializeFile renders an AST into a canonical text form (no spans)
// for golden comparison. It is the v2-side structural fingerprint:
// any parser change that alters tree shape on stock-valid input
// changes this text and fails TestCorpusASTGolden until the golden
// is deliberately regenerated and reviewed.
func serializeFile(f *ast.File) string {
	var sb strings.Builder
	for _, imp := range f.Imports {
		fmt.Fprintf(&sb, "import target=%q member=%q alias=%q\n", imp.Target, imp.Member, imp.Alias)
	}
	for _, d := range f.Decls {
		serializeDecl(&sb, d, "")
	}
	return sb.String()
}

func typeStr(t *ast.TypeExpr) string {
	if t == nil {
		return "-"
	}
	return t.String()
}

func serializeParams(ps []ast.Param) string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		def := "-"
		if p.Default != nil {
			def = serializeExpr(p.Default)
		}
		parts[i] = fmt.Sprintf("%s:%s:out=%v:def=%s", p.Name, typeStr(p.Type), p.Out, def)
	}
	return strings.Join(parts, ",")
}

func serializeDecorators(decs []ast.Decorator) string {
	parts := make([]string, len(decs))
	for i, d := range decs {
		args := make([]string, len(d.Types))
		for j, t := range d.Types {
			args[j] = typeStr(t)
		}
		parts[i] = d.Name + "(" + strings.Join(args, ",") + ")"
	}
	return strings.Join(parts, " ")
}

func serializeDecl(sb *strings.Builder, d *ast.Decl, indent string) {
	fmt.Fprintf(sb, "%sdecl %s %s static=%v abstract=%v partial=%v async=%v platform=%s target=%s dec=%s params=%s result=%s\n",
		indent, d.Kind, d.Name, d.Static, d.Abstract, d.Partial, d.Async, d.Platform(), typeStr(d.Target),
		serializeDecorators(d.Decorators), serializeParams(d.Params), typeStr(d.Result))
	for _, m := range d.Members {
		serializeMember(sb, m, indent+"  ")
	}
	for i := range d.Body {
		serializeStmt(sb, &d.Body[i], indent+"  ")
	}
}

func serializeMember(sb *strings.Builder, m *ast.Member, indent string) {
	fmt.Fprintf(sb, "%smember %s %s type=%s init=%s result=%s async=%v dec=%s params=%s\n",
		indent, m.Kind, m.Name, typeStr(m.Type), serializeExpr(m.Init), typeStr(m.Result), m.Async,
		serializeDecorators(m.Decorators), serializeParams(m.Params))
	for i := range m.Body {
		serializeStmt(sb, &m.Body[i], indent+"  ")
	}
}

func serializeStmt(sb *strings.Builder, s *ast.Stmt, indent string) {
	fmt.Fprintf(sb, "%sstmt %s name=%s type=%s op=%s target=%s expr=%s init=%s idx=%s item=%s coll=%s start=%s end=%s step=%s\n",
		indent, s.Kind, s.Name, typeStr(s.Type), s.Op,
		serializeExpr(s.Target), serializeExpr(s.Expr), serializeExpr(s.Init),
		s.IndexName, s.ItemName, serializeExpr(s.Coll), serializeExpr(s.Start), serializeExpr(s.End), serializeExpr(s.Step))
	for i := range s.Body {
		serializeStmt(sb, &s.Body[i], indent+"  ")
	}
	for i := range s.ElseBody {
		serializeStmt(sb, &s.ElseBody[i], indent+"  ")
	}
}

func serializeExpr(e *ast.Expr) string {
	if e == nil {
		return "-"
	}
	switch e.Kind {
	case ast.ExprLit:
		return fmt.Sprintf("lit%d:%s", e.Lit, e.Text)
	case ast.ExprIdent:
		return "id:" + e.Name
	case ast.ExprMember:
		return fmt.Sprintf("mem(%s,%s)", serializeExpr(e.Target), e.Name)
	case ast.ExprGeneric:
		args := make([]string, len(e.GenArgs))
		for i, a := range e.GenArgs {
			args[i] = typeStr(a)
		}
		return fmt.Sprintf("gen(%s,%s)", serializeExpr(e.Target), strings.Join(args, ","))
	case ast.ExprCall:
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = serializeExpr(a)
		}
		return fmt.Sprintf("call(%s,%s)", serializeExpr(e.Func), strings.Join(args, ";"))
	case ast.ExprIndex:
		return fmt.Sprintf("idx(%s,%s)", serializeExpr(e.Target), serializeExpr(e.Index))
	case ast.ExprComposite:
		parts := make([]string, len(e.Elems))
		for i, el := range e.Elems {
			parts[i] = serializeExpr(el.Key) + "=" + serializeExpr(el.Value)
		}
		return fmt.Sprintf("comp(%s,%s)", typeStr(e.Type), strings.Join(parts, ";"))
	case ast.ExprUnary:
		return fmt.Sprintf("un(%s,%v,%s)", e.Op, e.Postfix, serializeExpr(e.Operand))
	case ast.ExprBinary:
		if e.Op == "as" {
			return fmt.Sprintf("cast(%s,%s)", serializeExpr(e.Left), typeStr(e.Type))
		}
		return fmt.Sprintf("bin(%s,%s,%s)", e.Op, serializeExpr(e.Left), serializeExpr(e.Right))
	case ast.ExprTypeOf:
		return "typeof(" + typeStr(e.Type) + ")"
	case ast.ExprFuncLit:
		var body strings.Builder
		for i := range e.Body {
			serializeStmt(&body, &e.Body[i], "")
		}
		return fmt.Sprintf("funclit(%s,%s,%s)", serializeParams(e.Params), typeStr(e.Result), body.String())
	case ast.ExprOutVar:
		return "outvar:" + e.Name
	}
	return fmt.Sprintf("expr%d", e.Kind)
}

func TestCorpusASTGolden(t *testing.T) {
	corpus := testenv.CorpusRoot(t)
	goldenPath := filepath.Join("testdata", "corpus_ast_golden.json")

	var files []string
	err := filepath.WalkDir(corpus, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".fcg" || ext == ".fcc" || ext == ".fcgt" {
			rel, _ := filepath.Rel(corpus, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)

	golden := map[string]string{}
	if raw, err := os.ReadFile(goldenPath); err == nil {
		if err := json.Unmarshal(raw, &golden); err != nil {
			t.Fatalf("decode golden: %v", err)
		}
	} else if !*updateGolden {
		t.Fatalf("golden missing (%v); regenerate with -update-golden", err)
	}

	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(corpus, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		f, diags := parser.Parse(rel, string(raw))
		if len(diags) != 0 {
			t.Fatalf("%s: unexpected diagnostics %v", rel, diags[:min(2, len(diags))])
		}
		got := serializeFile(f)
		if *updateGolden {
			golden[rel] = got
			continue
		}
		want, ok := golden[rel]
		if !ok {
			t.Errorf("%s: no golden entry (run -update-golden)", rel)
			continue
		}
		if got != want {
			at := firstDiff(got, want)
			t.Errorf("%s: AST golden mismatch at byte %d:\n got: %q\nwant: %q", rel, at, window(got, at), window(want, at))
		}
	}
	if *updateGolden {
		out, err := json.MarshalIndent(golden, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s (%d files)", goldenPath, len(golden))
	}
}

func firstDiff(a, b string) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func window(s string, at int) string {
	lo := max(0, at-80)
	hi := min(len(s), at+120)
	return s[lo:hi]
}
