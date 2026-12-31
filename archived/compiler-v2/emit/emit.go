package emit

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
	"craftland/compiler-v2/wire"
)

type emitter struct {
	lookup     *dialect.Lookup
	abi        dialect.ABIPins
	diags      *diag.Collector
	fieldSpans map[string]string
	fieldSlots map[ir.SlotID]string
	localDecls map[ir.SlotID]string
	retType    ir.TypeID
}

// Emit encodes the first graph of prog (compat wrapper; prefer EmitAll).
func Emit(prog *ir.Program, lookup *dialect.Lookup) ([]byte, []contract.Diagnostic) {
	blobs, diags := EmitAll(prog, lookup)
	if len(blobs) == 0 {
		return nil, diags
	}
	return blobs[0], diags
}

// EmitAll encodes every graph in prog into envelope-wrapped OB56 blobs,
// aligned with prog.Graphs.
func EmitAll(prog *ir.Program, lookup *dialect.Lookup) ([][]byte, []contract.Diagnostic) {
	c := &diag.Collector{}
	if lookup == nil {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: nil dialect lookup",
		})
		return nil, c.Sorted()
	}
	if prog == nil || len(prog.Graphs) == 0 {
		_ = c.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: empty program",
		})
		return nil, c.Sorted()
	}
	e := &emitter{lookup: lookup, abi: lookup.ABI(), diags: c,
		fieldSpans: map[string]string{}, fieldSlots: map[ir.SlotID]string{}}
	blobs := make([][]byte, 0, len(prog.Graphs))
	for gi := range prog.Graphs {
		blob, diags := e.emitGraph(&prog.Graphs[gi])
		for _, d := range diags {
			_ = c.Add(d)
		}
		if blob != nil {
			blobs = append(blobs, blob)
		}
	}
	return blobs, c.Sorted()
}

func (e *emitter) emitGraph(g *ir.Graph) ([]byte, []contract.Diagnostic) {
	e.fieldSpans = map[string]string{}
	e.fieldSlots = map[ir.SlotID]string{}
	for _, f := range g.Fields {
		e.fieldSpans[f.Name] = f.Span
		e.fieldSlots[f.Slot] = f.Span
	}
	graph := contract.WireMessage{Schema: e.schemaID("Graph")}
	asset := "./Assets/" + strings.TrimSuffix(filepath.Base(g.SourceName), filepath.Ext(g.SourceName)) + ".fcg"
	if g.SourceName == "" {
		asset = "./Assets/" + g.Name + ".fcg"
	}
	e.set(&graph, "Graph", "ID", contract.StrVal(GraphIDFromPath(asset, e.abi.GraphIDPrefixHex)))
	e.set(&graph, "Graph", "Name", contract.StrVal(g.Name))
	e.set(&graph, "Graph", "declare", contract.IntVal(int64(e.abi.GraphDeclareVarint)))
	for _, f := range g.Fields {
		vd := e.varDef(f)
		graph.Fields = append(graph.Fields, contract.Field{
			No: e.no("Graph", "Variables"), Value: contract.MsgVal(vd),
		})
	}
	for _, fn := range g.Funcs {
		fc := e.funcCaller(fn)
		if fn.IsEvent {
			// Event listeners live in Graph.Rules as
			// Rule{1:EventID, 2:CallerData}, never in Functions
			// (V1 lowerFunction event wrapper).
			if fn.EventID == 0 {
				_ = e.diags.Add(contract.Diagnostic{
					Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
					Phase: contract.PhaseEmit, Message: "emit: event listener " + fn.Name + " without event ID",
				})
			}
			rule := contract.WireMessage{Schema: e.schemaID("Rule")}
			e.set(&rule, "Rule", "EventType", contract.IntVal(int64(fn.EventID)))
			e.set(&rule, "Rule", "CallerData", contract.MsgVal(fc))
			graph.Fields = append(graph.Fields, contract.Field{
				No: e.no("Graph", "Rules"), Value: contract.MsgVal(rule),
			})
			continue
		}
		graph.Fields = append(graph.Fields, contract.Field{
			No: e.no("Graph", "Functions"), Value: contract.MsgVal(fc),
		})
	}
	inner, err := wire.Encode(graph, e.lookup)
	if err != nil {
		_ = e.diags.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: encode graph: " + err.Error(),
		})
		return nil, e.diags.Sorted()
	}
	return wire.WrapBlob(inner, e.abi.GraphEnvelopeNo), nil
}

func (e *emitter) schemaID(name string) contract.SchemaID {
	s, _ := e.lookup.SchemaByName(name)
	return s.ID
}

func (e *emitter) no(schema, field string) contract.FieldNo {
	no, _ := e.lookup.FieldNo(schema, field)
	return no
}

func (e *emitter) opcode(name dialect.OpcodeName) int64 {
	op, ok := e.lookup.OpcodeByName(name)
	if !ok {
		_ = e.diags.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: unknown opcode " + string(name),
		})
		return 0
	}
	return int64(op.Code)
}

func (e *emitter) set(msg *contract.WireMessage, schema, field string, v contract.FieldValue) {
	no := e.no(schema, field)
	if no == 0 {
		_ = e.diags.Add(contract.Diagnostic{
			Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: fmt.Sprintf("emit: unknown field %s.%s", schema, field),
		})
		return
	}
	msg.Fields = append(msg.Fields, contract.Field{No: no, Value: v})
}
