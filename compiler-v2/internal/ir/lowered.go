package ir

// Lowered (target-shaped) IR.
//
// Why a separate shape from the AST: the emitter/validator should not walk
// syntax trees or re-derive meaning. Lowering normalizes resolved AST into a
// compact, explicit form with deterministic IDs/slots so encoding is mechanical.

// Program is the lowered, emit-ready unit.
type Program struct {
	Graphs []Graph
}

// Graph is one lowered graph/module.
type Graph struct {
	ID         GraphID
	Name       string
	SourceName string // source file base name (e.g. "Arith.fcg"); used for stock artifact naming
	Fields     []Field
	Funcs      []Func
}

// Field is a lowered graph field.
type Field struct {
	Slot     SlotID
	Name     string
	Type     TypeID
	TypeName string
	Init     *Value // nil when no initializer
	Span     string
}

// Func is a lowered function.
type Func struct {
	Slot       SlotID
	Name       string
	Params     []ParamSlot
	ReturnType     TypeID
	ReturnTypeName string
	Body           []Instr
	Span       string
}

// ParamSlot is a lowered function parameter.
type ParamSlot struct {
	Slot     SlotID
	Name     string
	Type     TypeID
	TypeName string
	Span     string
}

type ValueKind uint8

const (
	ValueNone ValueKind = iota
	ValueInt
	ValueFloat
	ValueBool
	ValueString
	ValueNameRef // reference to a slot/symbol by name+slot (resolved)
	ValueCall
	ValueBinary
	ValueUnary
	ValueNil
	ValueGlobalEntity
	ValueThisEntity
	ValueExternalMember
)

type BinaryOp string

const (
	OpAdd BinaryOp = "+"
	OpSub BinaryOp = "-"
	OpMul BinaryOp = "*"
	OpDiv BinaryOp = "/"
	OpEq  BinaryOp = "=="
	OpNe  BinaryOp = "!="
	OpLt  BinaryOp = "<"
	OpLe  BinaryOp = "<="
	OpGt  BinaryOp = ">"
	OpGe  BinaryOp = ">="
	OpAnd BinaryOp = "&&"
	OpOr  BinaryOp = "||"
)

type CallTargetKind uint8

const (
	CallTargetLocal CallTargetKind = iota
	CallTargetGraph
)

type CallTarget struct {
	Kind           CallTargetKind
	Name           string
	Slot           SlotID
	GraphName      string
	GraphID        string
	FuncSpan       string
	ReturnType     TypeID
	ReturnTypeName string
}

type Value struct {
	Kind    ValueKind
	Int     int64
	Float   float64
	Bool    bool
	String  string
	RefSlot SlotID
	RefName string
	Call    *CallValue
	Binary  *BinaryValue
	Unary   *UnaryValue
	External *ExternalMember
	Span    string
}

type CallValue struct {
	Target     CallTarget
	Args       []Value
	ResultType TypeID
}

type BinaryValue struct {
	Op    BinaryOp
	Left  Value
	Right Value
	Type  TypeID
}

type UnaryOp string

const (
	OpNot UnaryOp = "!"
	OpNeg UnaryOp = "-"
)

type UnaryValue struct {
	Op UnaryOp
	X  Value
}

type ExternalMember struct {
	Object string
	Member string
}

// Instr is a sealed lowered instruction.
type Instr interface {
	instrKind() InstrKind
	sealInstr()
}

type InstrKind uint8

const (
	InstrInvalid InstrKind = iota
	InstrReturn
	InstrAssign
	InstrExpr
	InstrLocalDecl
	InstrIf
	InstrWhile
	InstrBreak
	InstrContinue
	InstrFieldAssign
)

func (k InstrKind) String() string {
	switch k {
	case InstrReturn:
		return "Return"
	case InstrAssign:
		return "Assign"
	case InstrExpr:
		return "Expr"
	case InstrLocalDecl:
		return "LocalDecl"
	case InstrIf:
		return "If"
	case InstrWhile:
		return "While"
	case InstrBreak:
		return "Break"
	case InstrContinue:
		return "Continue"
	case InstrFieldAssign:
		return "FieldAssign"
	default:
		return "Instr(?)"
	}
}

type instrBase struct{ K InstrKind }

func (b instrBase) instrKind() InstrKind { return b.K }
func (b instrBase) sealInstr()           {}

// ReturnInstr returns an optional value.
type ReturnInstr struct {
	instrBase
	Value *Value
	Span  string
}

// AssignInstr assigns a value to a target slot.
type AssignInstr struct {
	instrBase
	Target SlotID
	Value  Value
	Span   string
}

// ExprInstr evaluates/stores an expression value.
type ExprInstr struct {
	instrBase
	Value Value
	Span  string
}

// LocalDeclInstr declares a local variable (DefLocalVar).
type LocalDeclInstr struct {
	instrBase
	Slot     SlotID
	Name     string
	Type     TypeID
	TypeName string
	Init     *Value
	Span     string
}

type IfInstr struct {
	instrBase
	Cond     Value
	Then     []Instr
	Else     []Instr
	Span     string
	ElseSpan string
}

type WhileInstr struct {
	instrBase
	Cond Value
	Body []Instr
	Span string
}

type BreakInstr struct { instrBase; Span string }
type ContinueInstr struct { instrBase; Span string }

type FieldAssignInstr struct {
	instrBase
	Object Value
	Field  string
	Value  Value
	Span   string
}
