package emit

import (
	"fmt"
	"strconv"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/ir"
)

// BinaryOpSpec is one binary operator's wire encoding (mirrors the
// descriptor's per-generation data).
type BinaryOpSpec struct {
	Opcode       string
	Selector     int64
	SelectorLast bool
}

// Input is everything graph/assembly encoding needs from the
// Generation, as plain data: emit stays a pure encoder with no
// toolchain dependency. A Session adapter builds it once from the
// Generation descriptor + mirror + frozen allocator.
type Input struct {
	// Opcodes maps descriptor opcode names to wire Type values.
	Opcodes map[string]uint64
	// BinaryOps maps operator tokens to their wire specs.
	BinaryOps map[string]BinaryOpSpec
	// Intrinsics maps purpose keys ("collection.list.read",
	// "replication.get", "string.concat", ...) to mirror API names.
	Intrinsics map[string]string
	// CarrierPins maps carrier names to pinned mirror IDs.
	CarrierPins map[string]uint64
	// GenericsTags maps generic family names to UgcType tags.
	GenericsTags map[string]uint64
	// LibraryAPIs maps library basename -> API name -> mirror ID
	// (the mirror's per-file API tables, passed through).
	LibraryAPIs map[string]map[string]uint64
	// DerivedIDs maps allocator derived keys to IDs for the few
	// runtime-interned types emit references directly
	// ("runtime:thisEntity", "runtime:globalEntity").
	DerivedIDs map[string]uint64
	// Debug disables the release call omission (Log* in
	// non-debug builds), matching stock's slot behavior.
	Debug bool
}

// retSub is the ReturnType marker stock stamps on statement
// callers (the -2 sentinel as uint64).
const retSub = ^uint64(0) - 1

type emitter struct {
	in      Input
	display string // "./Assets/..." prefix for position strings
	file    string // current graph source path
}

func (e *emitter) opcode(name string) (uint64, error) {
	id, ok := e.in.Opcodes[name]
	if !ok || id == 0 {
		return 0, fmt.Errorf("emit: descriptor has no opcode %q", name)
	}
	return id, nil
}

func (e *emitter) pin(name string) uint64 {
	return e.in.CarrierPins[name]
}

func (e *emitter) pos(span contract.Span) string {
	col := span.Col - 1 // wire positions are 0-based (stock columns)
	if col < 0 {
		col = 0
	}
	return e.display + ":" + strconv.Itoa(span.Line) + ":" + strconv.Itoa(col)
}

// opPos is the FuncCaller ID position for an operand: its wire
// token span (operator/bracket/dot/callee name) when recorded.
func (e *emitter) opPos(op *ir.Operand) string {
	return e.pos(e.tokSpan(op))
}

// tokSpan returns the operand's wire token span, falling back to
// its overall span.
func (e *emitter) tokSpan(op *ir.Operand) contract.Span {
	if op.TokSpan.Line != 0 {
		return op.TokSpan
	}
	return op.Span
}

// storageID returns the wire storage ID for a type.
func storageID(t ir.TypeRef) uint64 {
	if t.HasStorage {
		return t.StorageID
	}
	return t.ID()
}

// Graph encodes one bound graph file to its Graph wire message.
// Anonymous functions, methods and generic-access operands have
// no encoding yet (V4.4 owns them, with its parity fixtures):
// they fail closed with an error instead of guessing a shape.
func Graph(in Input, gf *ir.GraphFile) (*compwire.Message, error) {
	if gf == nil || gf.Graph == nil {
		return nil, fmt.Errorf("emit: nil graph file")
	}
	g := gf.Graph
	e := &emitter{in: in, display: DisplayPath(g.File), file: g.File}

	m := compwire.NewMessage("Graph")
	m.SetStr(compwire.GraphFieldID, g.ID)
	m.SetStr(compwire.GraphFieldName, g.Name)
	m.SetVar(compwire.GraphFieldDeclare, graphDeclare(g))

	vars, err := e.lowerFields(g)
	if err != nil {
		return nil, err
	}
	for _, v := range vars {
		m.AddMsg(compwire.GraphFieldVariables, v)
	}
	for _, fn := range g.Functions {
		fc, err := e.lowerFunction(fn)
		if err != nil {
			return nil, err
		}
		m.AddMsg(compwire.GraphFieldFunctions, fc)
	}
	for _, fn := range g.Listeners {
		fc, err := e.lowerFunction(fn)
		if err != nil {
			return nil, err
		}
		rule := compwire.NewMessage("Rule")
		if fn.EventID == 0 {
			return nil, fmt.Errorf("emit: listener %s has no event ID", fn.Name)
		}
		rule.SetVar(compwire.RuleFieldEventType, fn.EventID)
		rule.SetMsg(compwire.RuleFieldCallerData, fc)
		m.AddMsg(compwire.GraphFieldRules, rule)
	}
	return m, nil
}

func graphDeclare(g *ir.GraphIR) uint64 {
	v := uint64(12)
	if g.Static {
		v++
	}
	if g.Platform != "client" {
		v += 8
	}
	return v
}

func (e *emitter) lowerFields(g *ir.GraphIR) ([]*compwire.Message, error) {
	var out []*compwire.Message
	for _, f := range g.Fields {
		vd := compwire.NewMessage("VarDef")
		vd.SetStr(compwire.VarDefFieldID, e.pos(f.Span))
		vd.SetStr(compwire.VarDefFieldName, f.Name)
		if tid := storageID(f.Type); tid != 0 {
			vd.SetVar(compwire.VarDefFieldTypeID, tid)
		}
		var value *compwire.Message
		var err error
		if f.Init == nil {
			value = e.zeroWire(f.Type)
		} else if isNilLiteral(f.Init) {
			value = nil // nil initializers omit the Value field
		} else {
			value, err = e.operandFor(f.Init, f.Type)
			if err != nil {
				return nil, fmt.Errorf("emit: field %s default: %w", f.Name, err)
			}
		}
		if value != nil {
			vd.SetMsg(compwire.VarDefFieldValue, value)
		}
		out = append(out, vd)
	}
	return out, nil
}

func isNilLiteral(op *ir.Operand) bool {
	return op != nil && op.Kind == ir.OpLit && op.Lit == ir.LitNil
}

func (e *emitter) lowerFunction(fn *ir.FuncIR) (*compwire.Message, error) {
	body, err := e.lowerBlock(fn.Body)
	if err != nil {
		return nil, fmt.Errorf("emit: func %s: %w", fn.Name, err)
	}
	op, err := e.opcode("CodeBlock")
	if err != nil {
		return nil, err
	}
	fc := e.caller(e.pos(fn.Span), fn.Name, op, nil, body)

	// Params: position-string list plus per-param storage infos.
	keys := compwire.NewMessage("VarValue")
	keys.SetVar(compwire.VarValueFieldIsList, 1)
	var defs []*compwire.Message
	for _, p := range fn.Params {
		keys.AddMsg(compwire.VarValueFieldListValue,
			strValue(e.pos(p.Span)))
		def := compwire.NewMessage("FuncDefParam")
		tid := storageID(p.Type)
		if tid != 0 {
			def.SetVar(compwire.FuncDefParamFieldType, tid)
			def.SetVar(compwire.FuncDefParamFieldOutType, tid)
		}
		if p.Out {
			def.SetVar(compwire.FuncDefParamFieldIsUpvalue, 1)
			def.SetVar(compwire.FuncDefParamFieldType, e.pin("string"))
			fc.SetVar(compwire.FuncCallerFieldUseUpvalue, 1)
		}
		defs = append(defs, def)
	}
	fc.SetMsg(compwire.FuncCallerFieldParams, keys)
	for _, d := range defs {
		fc.AddMsg(compwire.FuncCallerFieldDefParamInfos, d)
	}
	if !fn.IsListener {
		// Void functions carry the -1 marker; typed ones their
		// storage projection.
		if fn.Result.IsZero() {
			fc.SetVar(compwire.FuncCallerFieldReturnType, ^uint64(0))
		} else {
			fc.SetVar(compwire.FuncCallerFieldReturnType, storageID(fn.Result))
		}
	}
	return fc, nil
}

func (e *emitter) lowerBlock(stmts []ir.Stmt) ([]*compwire.Message, error) {
	var out []*compwire.Message
	for i := range stmts {
		msgs, err := e.lowerStmt(&stmts[i])
		if err != nil {
			return nil, err
		}
		out = append(out, msgs...)
	}
	return out, nil
}

// caller builds a FuncCaller message. params/subs may be nil
// (fields omitted, matching stock's sparse encoding).
func (e *emitter) caller(idPos, name string, typ uint64, params, subs []*compwire.Message) *compwire.Message {
	m := compwire.NewMessage("FuncCaller")
	m.SetStr(compwire.FuncCallerFieldID, idPos)
	m.SetStr(compwire.FuncCallerFieldName, name)
	m.SetVar(compwire.FuncCallerFieldType, typ)
	for _, p := range params {
		m.AddMsg(compwire.FuncCallerFieldParams, p)
	}
	for _, s := range subs {
		m.AddMsg(compwire.FuncCallerFieldSubCallerData, s)
	}
	return m
}

// statementCaller is a caller carrying the RetSub ReturnType marker.
func (e *emitter) statementCaller(idPos, name string, typ uint64, params, subs []*compwire.Message) *compwire.Message {
	m := e.caller(idPos, name, typ, params, subs)
	m.SetVar(compwire.FuncCallerFieldReturnType, retSub)
	return m
}

func strValue(s string) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetStr(compwire.VarValueFieldStringValue, s)
	return m
}

func intValue(n int64) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetVar(compwire.VarValueFieldIntValue, uint64(n))
	return m
}

func int64Value(id uint64) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetVar(compwire.VarValueFieldIsInt64, 1)
	m.SetVar(compwire.VarValueFieldInt64Value, id)
	return m
}

// boxedTypeValue builds the boxed-int64 type operand used by
// DefLocalVar (zero omits the value field).
func boxedTypeValue(id uint64) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetVar(compwire.VarValueFieldIsInt64, 1)
	if id != 0 {
		m.SetVar(compwire.VarValueFieldInt64Value, id)
	}
	return m
}

func funcValue(caller *compwire.Message) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetMsg(compwire.VarValueFieldFuncValue, caller)
	return m
}

func listValue(items []*compwire.Message) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	m.SetVar(compwire.VarValueFieldIsList, 1)
	for _, it := range items {
		m.AddMsg(compwire.VarValueFieldListValue, it)
	}
	return m
}
