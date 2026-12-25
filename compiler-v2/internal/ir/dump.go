package ir

import (
	"fmt"
	"strings"
)

// Dump renders a node as a stable, human-readable tree.
//
// Why this exists: golden tests need a deterministic representation that a human
// can diff. It shows structure + resolved IDs so sema changes are visible, but
// it intentionally avoids pointer addresses and map iteration.
func Dump(n Node) string {
	var b strings.Builder
	dumpNode(&b, n, 0)
	return b.String()
}

func dumpNode(b *strings.Builder, n Node, indent int) {
	if n == nil {
		writeIndent(b, indent)
		b.WriteString("<nil>\n")
		return
	}

	writeIndent(b, indent)
	fmt.Fprintf(b, "%s", n.NodeKind())

	span := n.NodeSpan()
	if span.Line != 0 {
		fmt.Fprintf(b, " @%d:%d", span.Line, span.Col)
	}

	switch v := n.(type) {
	case *File:
		b.WriteString("\n")
		for _, imp := range v.Imports {
			dumpNode(b, imp, indent+1)
		}
		for _, d := range v.Decls {
			dumpNode(b, d, indent+1)
		}
	case *ImportDecl:
		fmt.Fprintf(b, " path=%q as=%s\n", v.Path, v.Alias)
	case *GraphDecl:
		fmt.Fprintf(b, " static=%v name=%s%s\n", v.Static, v.Name, symSuffix(v.Symbol))
		for _, m := range v.Members {
			dumpNode(b, m, indent+1)
		}
	case *FieldDecl:
		fmt.Fprintf(b, " name=%s%s%s\n", v.Name, symSuffix(v.Symbol), typeSuffix(v.TypeID))
		dumpNode(b, v.Type, indent+1)
		if v.Init != nil {
			dumpNode(b, v.Init, indent+1)
		}
	case *FuncDecl:
		fmt.Fprintf(b, " name=%s%s\n", v.Name, symSuffix(v.Symbol))
		for _, p := range v.Params {
			dumpNode(b, p, indent+1)
		}
		if v.Return != nil {
			writeIndent(b, indent+1)
			b.WriteString("Return\n")
			dumpNode(b, v.Return, indent+2)
		}
		if v.Body != nil {
			dumpNode(b, v.Body, indent+1)
		}
	case *Param:
		fmt.Fprintf(b, " name=%s%s%s\n", v.Name, symSuffix(v.Symbol), typeSuffix(v.TypeID))
		dumpNode(b, v.Type, indent+1)
	case *Block:
		b.WriteString("\n")
		for _, s := range v.Stmts {
			dumpNode(b, s, indent+1)
		}
	case *VarDecl:
		fmt.Fprintf(b, " name=%s%s%s\n", v.Name, symSuffix(v.Symbol), typeSuffix(v.TypeID))
		dumpNode(b, v.Type, indent+1)
		if v.Init != nil {
			dumpNode(b, v.Init, indent+1)
		}
	case *ReturnStmt:
		b.WriteString("\n")
		if v.Value != nil {
			dumpNode(b, v.Value, indent+1)
		}
	case *AssignStmt:
		b.WriteString("\n")
		dumpNode(b, v.Target, indent+1)
		dumpNode(b, v.Value, indent+1)
	case *ExprStmt:
		b.WriteString("\n")
		dumpNode(b, v.Expr, indent+1)
	case *CallExpr:
		fmt.Fprintf(b, "%s\n", typeSuffix(v.TypeID))
		writeIndent(b, indent+1)
		b.WriteString("Callee\n")
		dumpNode(b, v.Callee, indent+2)
		if len(v.Args) > 0 {
			writeIndent(b, indent+1)
			b.WriteString("Args\n")
			for _, a := range v.Args {
				dumpNode(b, a, indent+2)
			}
		}
	case *MemberExpr:
		fmt.Fprintf(b, " name=%s%s%s\n", v.Name, symSuffix(v.Symbol), typeSuffix(v.TypeID))
		dumpNode(b, v.Object, indent+1)
	case *NameExpr:
		fmt.Fprintf(b, " name=%s%s%s\n", v.Name, symSuffix(v.Symbol), typeSuffix(v.TypeID))
	case *IntLit:
		fmt.Fprintf(b, " value=%s%s\n", v.Value, typeSuffix(v.TypeID))
	case *StringLit:
		fmt.Fprintf(b, " value=%q%s\n", v.Value, typeSuffix(v.TypeID))
	case *BoolLit:
		fmt.Fprintf(b, " value=%v%s\n", v.Value, typeSuffix(v.TypeID))
	case *BinaryExpr:
		fmt.Fprintf(b, " op=%s%s\n", v.Op, typeSuffix(v.TypeID))
		dumpNode(b, v.Left, indent+1)
		dumpNode(b, v.Right, indent+1)
	case *TypeName:
		fmt.Fprintf(b, " name=%s%s\n", v.Name, typeSuffix(v.TypeID))
	default:
		fmt.Fprintf(b, " <unknown %T>\n", n)
	}
}

func writeIndent(b *strings.Builder, n int) {
	for i := 0; i < n; i++ {
		b.WriteString("  ")
	}
}

func symSuffix(id SymbolID) string {
	if !id.IsValid() {
		return ""
	}
	return fmt.Sprintf(" sym=%d", id)
}

func typeSuffix(id TypeID) string {
	if !id.IsValid() {
		return ""
	}
	return fmt.Sprintf(" type=%d", id)
}
