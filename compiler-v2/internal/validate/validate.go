package validate

import (
	"fmt"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/model"
	"craftland/compiler-v2/internal/wire"
)

// Validator checks an emitted artifact against the model and basic invariants.
//
// Why independent: a validator that reuses emitter internals would agree with
// emitter bugs. This validator decodes bytes via the schema and then checks
// structural invariants from the outside.
type Validator struct {
	reg model.SchemaRegistry
}

func New(reg model.SchemaRegistry) *Validator {
	return &Validator{reg: reg}
}

// Validate decodes and checks a program artifact.
// It fails closed: any decode error or invariant violation is an error diagnostic.
func (v *Validator) Validate(artifact []byte, schemaName string) diag.Diagnostics {
	if v.reg == nil {
		return diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: nil schema registry"}}
	}
	if schemaName == "" {
		schemaName = model.SchemaProgram
	}

	msg, err := wire.DecodeMessage(artifact, schemaName, v.reg)
	if err != nil {
		return diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: decode: " + err.Error()}}
	}

	var diags diag.Diagnostics
	v.checkProgram(msg, &diags)
	return diags
}

func (v *Validator) checkProgram(msg *wire.Message, diags *diag.Diagnostics) {
	if msg == nil || msg.Name != model.SchemaProgram {
		v.err(diags, "root message must be Program")
		return
	}
	graphs := repeated(msg, fieldNum(v.reg, model.SchemaProgram, "graphs"))
	if len(graphs) == 0 {
		v.err(diags, "program has no graphs")
	}
	for i, g := range graphs {
		if g.Msg == nil {
			v.errf(diags, "graph[%d]: nil message", i)
			continue
		}
		v.checkGraph(g.Msg, i, diags)
	}
}

func (v *Validator) checkGraph(msg *wire.Message, idx int, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaGraph {
		v.errf(diags, "graph[%d]: wrong schema %q", idx, msg.Name)
		return
	}
	id := u32Field(msg, fieldNum(v.reg, model.SchemaGraph, "id"))
	name := strField(msg, fieldNum(v.reg, model.SchemaGraph, "name"))
	if id == 0 {
		v.errf(diags, "graph[%d]: id must be non-zero", idx)
	}
	if name == "" {
		v.errf(diags, "graph[%d]: name must not be empty", idx)
	}

	fields := repeated(msg, fieldNum(v.reg, model.SchemaGraph, "fields"))
	for i, f := range fields {
		if f.Msg == nil {
			v.errf(diags, "graph %q field[%d]: nil", name, i)
			continue
		}
		v.checkField(f.Msg, name, i, diags)
	}

	funcs := repeated(msg, fieldNum(v.reg, model.SchemaGraph, "funcs"))
	for i, f := range funcs {
		if f.Msg == nil {
			v.errf(diags, "graph %q func[%d]: nil", name, i)
			continue
		}
		v.checkFunc(f.Msg, name, i, diags)
	}
}

func (v *Validator) checkField(msg *wire.Message, graph string, idx int, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaField {
		v.errf(diags, "graph %q field[%d]: wrong schema %q", graph, idx, msg.Name)
		return
	}
	slot := u32Field(msg, fieldNum(v.reg, model.SchemaField, "slot"))
	name := strField(msg, fieldNum(v.reg, model.SchemaField, "name"))
	if slot == 0 {
		v.errf(diags, "graph %q field[%d] %q: slot must be non-zero", graph, idx, name)
	}
	if name == "" {
		v.errf(diags, "graph %q field[%d]: name must not be empty", graph, idx)
	}
	if init := msgField(msg, fieldNum(v.reg, model.SchemaField, "init")); init != nil {
		v.checkValue(init, fmt.Sprintf("graph %q field %q init", graph, name), diags)
	}
}

func (v *Validator) checkFunc(msg *wire.Message, graph string, idx int, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaFunc {
		v.errf(diags, "graph %q func[%d]: wrong schema %q", graph, idx, msg.Name)
		return
	}
	slot := u32Field(msg, fieldNum(v.reg, model.SchemaFunc, "slot"))
	name := strField(msg, fieldNum(v.reg, model.SchemaFunc, "name"))
	if slot == 0 {
		v.errf(diags, "graph %q func[%d] %q: slot must be non-zero", graph, idx, name)
	}
	if name == "" {
		v.errf(diags, "graph %q func[%d]: name must not be empty", graph, idx)
	}

	params := repeated(msg, fieldNum(v.reg, model.SchemaFunc, "params"))
	for i, p := range params {
		if p.Msg == nil {
			v.errf(diags, "graph %q func %q param[%d]: nil", graph, name, i)
			continue
		}
		v.checkParam(p.Msg, graph, name, i, diags)
	}

	body := repeated(msg, fieldNum(v.reg, model.SchemaFunc, "body"))
	for i, ins := range body {
		if ins.Msg == nil {
			v.errf(diags, "graph %q func %q instr[%d]: nil", graph, name, i)
			continue
		}
		v.checkInstr(ins.Msg, graph, name, i, diags)
	}
}

func (v *Validator) checkParam(msg *wire.Message, graph, fn string, idx int, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaParam {
		v.errf(diags, "graph %q func %q param[%d]: wrong schema %q", graph, fn, idx, msg.Name)
		return
	}
	if u32Field(msg, fieldNum(v.reg, model.SchemaParam, "slot")) == 0 {
		v.errf(diags, "graph %q func %q param[%d]: slot must be non-zero", graph, fn, idx)
	}
	if strField(msg, fieldNum(v.reg, model.SchemaParam, "name")) == "" {
		v.errf(diags, "graph %q func %q param[%d]: name must not be empty", graph, fn, idx)
	}
}

func (v *Validator) checkInstr(msg *wire.Message, graph, fn string, idx int, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaInstr {
		v.errf(diags, "graph %q func %q instr[%d]: wrong schema %q", graph, fn, idx, msg.Name)
		return
	}
	kind := u32Field(msg, fieldNum(v.reg, model.SchemaInstr, "kind"))
	switch kind {
	case 1, 2, 3: // Return, Assign, Expr (matches ir.InstrKind values)
		// ok
	default:
		v.errf(diags, "graph %q func %q instr[%d]: unknown kind %d", graph, fn, idx, kind)
	}
	if val := msgField(msg, fieldNum(v.reg, model.SchemaInstr, "value")); val != nil {
		v.checkValue(val, fmt.Sprintf("graph %q func %q instr[%d]", graph, fn, idx), diags)
	}
}

func (v *Validator) checkValue(msg *wire.Message, ctx string, diags *diag.Diagnostics) {
	if msg.Name != model.SchemaValue {
		v.errf(diags, "%s: wrong value schema %q", ctx, msg.Name)
		return
	}
	kind := u32Field(msg, fieldNum(v.reg, model.SchemaValue, "kind"))
	switch kind {
	case 0, 1, 2, 3, 4: // None, Int, Bool, String, NameRef
		// ok
	default:
		v.errf(diags, "%s: unknown value kind %d", ctx, kind)
	}
}

func (v *Validator) err(diags *diag.Diagnostics, msg string) {
	*diags = append(*diags, diag.Diagnostic{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "validate: " + msg})
}

func (v *Validator) errf(diags *diag.Diagnostics, format string, args ...any) {
	v.err(diags, fmt.Sprintf(format, args...))
}

// --- small schema-driven accessors (no stringly-typed map lookups in caller) ---

func fieldNum(reg model.SchemaRegistry, schemaName, fieldName string) uint32 {
	desc, ok := reg.Message(schemaName)
	if !ok {
		return 0
	}
	for _, f := range desc.Fields {
		if f.Name == fieldName {
			return f.Number
		}
	}
	return 0
}

func u32Field(msg *wire.Message, num uint32) uint32 {
	for _, f := range msg.Fields {
		if f.Number == num {
			return f.U32
		}
	}
	return 0
}

func strField(msg *wire.Message, num uint32) string {
	for _, f := range msg.Fields {
		if f.Number == num {
			return f.Str
		}
	}
	return ""
}

func msgField(msg *wire.Message, num uint32) *wire.Message {
	for _, f := range msg.Fields {
		if f.Number == num {
			return f.Msg
		}
	}
	return nil
}

func repeated(msg *wire.Message, num uint32) []wire.FieldValue {
	for _, f := range msg.Fields {
		if f.Number == num {
			return f.Repeated
		}
	}
	return nil
}
