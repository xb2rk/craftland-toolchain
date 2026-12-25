package ob56

import (
	"fmt"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/model"
	"craftland/compiler-v2/internal/wire"
)

// Emitter renders a lowered IR unit into target bytes using a schema registry.
//
// Boundary: the backend owns encoding/byte layout and nothing else. It consumes
// typed IR + model descriptors; it must not reach back into syntax/sema or read
// source files. Field numbers and kinds come from the model, not from here.
type Emitter struct {
	reg model.SchemaRegistry
}

// NewEmitter creates an emitter bound to a schema registry.
func NewEmitter(reg model.SchemaRegistry) *Emitter {
	return &Emitter{reg: reg}
}

// Emit encodes a lowered program into deterministic bytes.
// The same program + same registry must produce the same bytes.
func (e *Emitter) Emit(prog *ir.Program) ([]byte, diag.Diagnostics) {
	if e.reg == nil {
		return nil, diag.Diagnostics{{
			Severity: diag.SeverityError,
			Code:     diag.CodeInvariantError,
			Message:  "ob56 emit: nil schema registry",
		}}
	}

	msg, err := e.buildProgram(prog)
	if err != nil {
		return nil, diag.Diagnostics{{
			Severity: diag.SeverityError,
			Code:     diag.CodeInvariantError,
			Message:  err.Error(),
		}}
	}

	b, err := wire.EncodeMessage(msg, e.reg)
	if err != nil {
		return nil, diag.Diagnostics{{
			Severity: diag.SeverityError,
			Code:     diag.CodeInvariantError,
			Message:  err.Error(),
		}}
	}
	return b, nil
}

func (e *Emitter) buildProgram(prog *ir.Program) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaProgram}
	graphs, err := e.field(model.SchemaProgram, "graphs")
	if err != nil {
		return nil, err
	}
	for i := range prog.Graphs {
		gm, err := e.buildGraph(&prog.Graphs[i])
		if err != nil {
			return nil, err
		}
		graphs.Repeated = append(graphs.Repeated, wire.FieldValue{Number: graphs.Number, Kind: graphs.Kind, Msg: gm})
	}
	if len(graphs.Repeated) > 0 {
		m.Fields = append(m.Fields, graphs)
	}
	return m, nil
}

func (e *Emitter) buildGraph(g *ir.Graph) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaGraph}
	idF, err := e.field(model.SchemaGraph, "id")
	if err != nil { return nil, err }
	nameF, err := e.field(model.SchemaGraph, "name")
	if err != nil { return nil, err }
	fieldsF, err := e.field(model.SchemaGraph, "fields")
	if err != nil { return nil, err }
	funcsF, err := e.field(model.SchemaGraph, "funcs")
	if err != nil { return nil, err }

	idF.U32 = uint32(g.ID)
	nameF.Str = g.Name
	m.Fields = append(m.Fields, idF, nameF)

	for i := range g.Fields {
		fm, err := e.buildField(&g.Fields[i])
		if err != nil {
			return nil, err
		}
		fieldsF.Repeated = append(fieldsF.Repeated, wire.FieldValue{Number: fieldsF.Number, Kind: fieldsF.Kind, Msg: fm})
	}
	if len(fieldsF.Repeated) > 0 {
		m.Fields = append(m.Fields, fieldsF)
	}

	for i := range g.Funcs {
		fn, err := e.buildFunc(&g.Funcs[i])
		if err != nil {
			return nil, err
		}
		funcsF.Repeated = append(funcsF.Repeated, wire.FieldValue{Number: funcsF.Number, Kind: funcsF.Kind, Msg: fn})
	}
	if len(funcsF.Repeated) > 0 {
		m.Fields = append(m.Fields, funcsF)
	}
	return m, nil
}

func (e *Emitter) buildField(f *ir.Field) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaField}
	slotF, err := e.field(model.SchemaField, "slot")
	if err != nil { return nil, err }
	nameF, err := e.field(model.SchemaField, "name")
	if err != nil { return nil, err }
	typeF, err := e.field(model.SchemaField, "type_id")
	if err != nil { return nil, err }
	initF, err := e.field(model.SchemaField, "init")
	if err != nil { return nil, err }

	slotF.U32 = uint32(f.Slot)
	nameF.Str = f.Name
	typeF.U32 = uint32(f.Type)
	m.Fields = append(m.Fields, slotF, nameF, typeF)

	if f.Init != nil {
		vm, err := e.buildValue(f.Init)
		if err != nil {
			return nil, err
		}
		initF.Msg = vm
		m.Fields = append(m.Fields, initF)
	}
	return m, nil
}

func (e *Emitter) buildFunc(fn *ir.Func) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaFunc}
	slotF, err := e.field(model.SchemaFunc, "slot")
	if err != nil { return nil, err }
	nameF, err := e.field(model.SchemaFunc, "name")
	if err != nil { return nil, err }
	retF, err := e.field(model.SchemaFunc, "return_type")
	if err != nil { return nil, err }
	paramsF, err := e.field(model.SchemaFunc, "params")
	if err != nil { return nil, err }
	bodyF, err := e.field(model.SchemaFunc, "body")
	if err != nil { return nil, err }

	slotF.U32 = uint32(fn.Slot)
	nameF.Str = fn.Name
	retF.U32 = uint32(fn.ReturnType)
	m.Fields = append(m.Fields, slotF, nameF, retF)

	for i := range fn.Params {
		p := &fn.Params[i]
		pm, err := e.buildParam(p)
		if err != nil {
			return nil, err
		}
		paramsF.Repeated = append(paramsF.Repeated, wire.FieldValue{Number: paramsF.Number, Kind: paramsF.Kind, Msg: pm})
	}
	if len(paramsF.Repeated) > 0 {
		m.Fields = append(m.Fields, paramsF)
	}

	for i := range fn.Body {
		im, err := e.buildInstr(fn.Body[i])
		if err != nil {
			return nil, err
		}
		bodyF.Repeated = append(bodyF.Repeated, wire.FieldValue{Number: bodyF.Number, Kind: bodyF.Kind, Msg: im})
	}
	if len(bodyF.Repeated) > 0 {
		m.Fields = append(m.Fields, bodyF)
	}
	return m, nil
}

func (e *Emitter) buildParam(p *ir.ParamSlot) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaParam}
	slotF, err := e.field(model.SchemaParam, "slot")
	if err != nil { return nil, err }
	nameF, err := e.field(model.SchemaParam, "name")
	if err != nil { return nil, err }
	typeF, err := e.field(model.SchemaParam, "type_id")
	if err != nil { return nil, err }
	slotF.U32 = uint32(p.Slot)
	nameF.Str = p.Name
	typeF.U32 = uint32(p.Type)
	m.Fields = append(m.Fields, slotF, nameF, typeF)
	return m, nil
}

func (e *Emitter) buildInstr(in ir.Instr) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaInstr}
	kindF, err := e.field(model.SchemaInstr, "kind")
	if err != nil { return nil, err }
	targetF, err := e.field(model.SchemaInstr, "target_slot")
	if err != nil { return nil, err }
	valueF, err := e.field(model.SchemaInstr, "value")
	if err != nil { return nil, err }

	switch v := in.(type) {
	case *ir.ReturnInstr:
		kindF.U32 = uint32(ir.InstrReturn)
		m.Fields = append(m.Fields, kindF)
		if v.Value != nil {
			vm, err := e.buildValue(v.Value)
			if err != nil {
				return nil, err
			}
			valueF.Msg = vm
			m.Fields = append(m.Fields, valueF)
		}
	case *ir.AssignInstr:
		kindF.U32 = uint32(ir.InstrAssign)
		targetF.U32 = uint32(v.Target)
		vm, err := e.buildValue(&v.Value)
		if err != nil {
			return nil, err
		}
		valueF.Msg = vm
		m.Fields = append(m.Fields, kindF, targetF, valueF)
	case *ir.ExprInstr:
		kindF.U32 = uint32(ir.InstrExpr)
		vm, err := e.buildValue(&v.Value)
		if err != nil {
			return nil, err
		}
		valueF.Msg = vm
		m.Fields = append(m.Fields, kindF, valueF)
	default:
		return nil, fmt.Errorf("ob56 emit: unsupported instruction %T", in)
	}
	return m, nil
}

func (e *Emitter) buildValue(v *ir.Value) (*wire.Message, error) {
	m := &wire.Message{Name: model.SchemaValue}
	kindF, err := e.field(model.SchemaValue, "kind")
	if err != nil { return nil, err }
	kindF.U32 = uint32(v.Kind)
	m.Fields = append(m.Fields, kindF)

	switch v.Kind {
	case ir.ValueInt:
		f, err := e.field(model.SchemaValue, "int")
		if err != nil { return nil, err }
		f.S32 = int32(v.Int)
		m.Fields = append(m.Fields, f)
	case ir.ValueBool:
		f, err := e.field(model.SchemaValue, "bool")
		if err != nil { return nil, err }
		f.Bool = v.Bool
		m.Fields = append(m.Fields, f)
	case ir.ValueString:
		f, err := e.field(model.SchemaValue, "string")
		if err != nil { return nil, err }
		f.Str = v.String
		m.Fields = append(m.Fields, f)
	case ir.ValueNameRef:
		sf, err := e.field(model.SchemaValue, "ref_slot")
		if err != nil { return nil, err }
		nf, err := e.field(model.SchemaValue, "ref_name")
		if err != nil { return nil, err }
		sf.U32 = uint32(v.RefSlot)
		nf.Str = v.RefName
		m.Fields = append(m.Fields, sf, nf)
	case ir.ValueNone:
		// kind only
	default:
		return nil, fmt.Errorf("ob56 emit: unsupported value kind %d", v.Kind)
	}
	return m, nil
}

// field returns a zero-value wire.FieldValue pre-filled with the number/kind from
// the schema. The schema is the source of truth for numbers.
func (e *Emitter) field(schemaName, fieldName string) (wire.FieldValue, error) {
	desc, ok := e.reg.Message(schemaName)
	if !ok {
		return wire.FieldValue{}, fmt.Errorf("ob56 emit: unknown schema %q", schemaName)
	}
	for _, f := range desc.Fields {
		if f.Name == fieldName {
			return wire.FieldValue{Number: f.Number, Kind: f.Kind}, nil
		}
	}
	return wire.FieldValue{}, fmt.Errorf("ob56 emit: unknown field %q in schema %q", fieldName, schemaName)
}
