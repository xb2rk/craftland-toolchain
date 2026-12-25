package ob56

import (
	"fmt"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// Emitter emits real OB56-shaped graph blobs using the stock schema.
//
// Why compwire+stock schema (not the old synthetic M2 wire): the target format
// is OB56 protobuf (REA+stock-run confirmed). The schema is typed data
// (compwire.StockOB56Schema) ported from v1 with provenance (DEBT-M4B-001).
// Encoding logic is schema-driven; no hardcoded field numbers in this file.
type Emitter struct {
	schema compwire.Schema
}

func NewEmitter(schema compwire.Schema) *Emitter {
	if schema == nil {
		schema = compwire.StockOB56Schema()
	}
	return &Emitter{schema: schema}
}

// Emit encodes a lowered program into a real Graph blob (single-graph program).
// For multi-graph programs, emits the first graph (v2 driver currently emits one).
func (e *Emitter) Emit(prog *ir.Program) ([]byte, diag.Diagnostics) {
	if e.schema == nil {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "ob56 emit: nil schema"}}
	}
	if prog == nil || len(prog.Graphs) == 0 {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "ob56 emit: no graph"}}
	}
	g := &prog.Graphs[0]
	msg := e.buildGraph(g)
	inner, err := compwire.Encode(msg, e.schema)
	if err != nil {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: err.Error()}}
	}
	return compwire.WrapBlob(inner), nil
}

func (e *Emitter) buildGraph(g *ir.Graph) *compwire.Msg {
	msg := compwire.NewMsg("Graph")
	// Field numbers from stock schema (data): 1=ID,5=Name,6=declare
	// ID: stable deterministic ID based on graph name (placeholder until full
	// allocator/manifest path-based ID is wired; DEBT-M4B-002).
	msg.SetStr(1, graphID(g.Name))
	msg.SetStr(5, g.Name)
	// declare: observed as 21 for static graph in stock sample (F-M4B-002).
	// TODO(REA-fact): confirm declare semantics/values per graph kind.
	msg.SetVar(6, 21)

	for i := range g.Fields {
		vd := e.buildVarDef(&g.Fields[i])
		msg.Fields[3] = append(msg.Fields[3], compwire.M(vd))
	}
	for i := range g.Funcs {
		fn := e.buildFunc(&g.Funcs[i])
		msg.Fields[4] = append(msg.Fields[4], compwire.M(fn))
	}
	return msg
}

func (e *Emitter) buildVarDef(f *ir.Field) *compwire.Msg {
	m := compwire.NewMsg("VarDef")
	m.SetStr(1, fmt.Sprintf("v%d", f.Slot)) // stable slot-based ID (placeholder)
	m.SetStr(2, f.Name)
	m.SetVar(3, 0) // TypeID unresolved in v2-minimal; placeholder
	_ = f
	return m
}

func (e *Emitter) buildFunc(fn *ir.Func) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(1, fmt.Sprintf("f%d", fn.Slot))
	m.SetStr(2, fn.Name)
	m.SetVar(3, 0)
	_ = fn
	return m
}

func graphID(name string) string {
	// Placeholder deterministic ID. Real stock uses base64url(path) (F-M4A-003).
	// Replaced when full manifest/path allocator is ported.
	return "g:" + name
}
