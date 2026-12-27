package ir

// Program is the emit-ready, lowered unit of one compilation. It is pure data:
// deterministic ordering is owned by bind/lower, never by map iteration.
type Program struct {
	Graphs []Graph `json:"graphs"`
}

// Graph is one lowered graph with key-addressed IDs and 0-based local slots.
type Graph struct {
	ID         GraphID `json:"id"`
	SourceName string  `json:"sourceName"`
	Name       string  `json:"name"`
	Span       string  `json:"span,omitempty"`
	Fields     []Field `json:"fields,omitempty"`
	Funcs      []Func  `json:"funcs,omitempty"`
}

// Field is a graph property with its storage type and optional initializer.
type Field struct {
	Slot     SlotID `json:"slot"`
	Name     string `json:"name"`
	Type     TypeID `json:"type"`
	TypeName string `json:"typeName,omitempty"`
	Init     *Value `json:"init,omitempty"`
	Span     string `json:"span,omitempty"`
}

// ScopeLocal binds one name to a slot inside one lexical block scope.
type ScopeLocal struct {
	Name string `json:"name"`
	Slot SlotID `json:"slot"`
}

// Scope records the locals declared in one block scope, in order.
type Scope struct {
	Locals []ScopeLocal `json:"locals,omitempty"`
	// BaseSlot is the nextSlot value when the scope was pushed;
	// popping restores it so sibling scopes reuse slot numbers
	// (V1 bindBlockFrom frameBase semantics).
	BaseSlot SlotID `json:"baseSlot,omitempty"`
}

// Func is a lowered function (or event listener) with a 0-based local index
// space: parameters first, then local declarations (G-024..G-038).
type Func struct {
	Slot       SlotID  `json:"slot"`
	Name       string  `json:"name"`
	Params     []Param `json:"params,omitempty"`
	ReturnType TypeID  `json:"returnType"`
	Body       []Instr `json:"body,omitempty"`
	NameSpan   string  `json:"nameSpan,omitempty"`
	Span       string  `json:"span,omitempty"`
	IsEvent    bool    `json:"isEvent,omitempty"`
	// EventID is the source event ID for IsEvent funcs (Graph.Rules
	// wrapper field 1); zero for hand-built IR.
	EventID uint64  `json:"eventID,omitempty"`
	Scopes  []Scope `json:"scopes,omitempty"`
}

// Param is a function parameter or out-var at a 0-based local index.
type Param struct {
	Slot  SlotID `json:"slot"`
	Name  string `json:"name"`
	Type  TypeID `json:"type"`
	IsOut bool   `json:"isOut,omitempty"`
	Span  string `json:"span,omitempty"`
}

// ValueKind is a closed set of value shapes (no any payload).
type ValueKind uint8

const (
	ValueNone ValueKind = iota
	ValueInt
	ValueFloat
	ValueBool
	ValueString
	ValueNil
	ValueNameRef
	ValueCall
	ValueBinary
	ValueUnary
	ValueComposite
	ValueThisEntity
	ValueGlobalEntity
	ValueTypeof
	ValueProperty
	ValueCollectionRead
	ValueGraphField
	ValueVectorAxis
	ValueEnum
	ValueLocString
	ValueFuncValue
	ValueVectorLit
	ValueMapLit
)

// BinaryOp and UnaryOp are closed operator enums.
type BinaryOp uint8

const (
	BinAdd BinaryOp = iota + 1
	BinSub
	BinMul
	BinDiv
	BinMod
	BinShl
	BinShr
	BinAnd
	BinXor
	BinOr
	BinEq
	BinNeq
	BinLt
	BinLe
	BinGt
	BinGe
	BinLogAnd
	BinLogOr
)

type UnaryOp uint8

const (
	UnNot UnaryOp = iota + 1
	UnNeg
	UnBitNot
)

// Value is a sealed tagged union. Only one payload field is meaningful for a
// given Kind; composites carry typed children rather than any values.
type Value struct {
	Kind           ValueKind
	Int            int64
	Float          float64
	Bool           bool
	Str            string
	RefSlot        SlotID
	RefName        string
	Call           *CallValue
	Binary         *BinaryValue
	Unary          *UnaryValue
	Children       []Value
	Property       *PropertyValue
	CollectionRead *CollectionReadValue
	GraphField     *GraphFieldRef
	VectorAxis     *VectorAxisValue
	Vector         *VectorLitValue
	MapLit         *MapLitValue
	Enum           *EnumValueIR
	LocString      *LocStringValue
	FuncValue      *FunctionValueIR
	// Boxed marks an int64 literal carried in boxed form
	// (VarValue IsInt64+Int64Value) instead of plain IntValue.
	Boxed bool
	Span  string
}

// PropertyValue references one declared property by owner and name.
type PropertyValue struct {
	Owner    string
	Name     string
	ID       uint64
	ReadOnly bool
}

// CollectionReadValue is an indexed collection read (ListGetElement /
// MapGetValue at emit time).
type CollectionReadValue struct {
	Target Value
	Index  Value
	IsMap  bool
	// ReadName/ReadID and WriteName/WriteID are the resolved mirror
	// collection ABI (ListGetElement/ListSetElement or
	// MapGetValue/MapSetElement) filled by lower from the pinned
	// BuiltinSymbol mirror. Empty means hand-built IR without a
	// mirror; emit then fails closed instead of inventing a shape.
	ReadName  string
	ReadID    uint64
	WriteName string
	WriteID   uint64
	// ElemType is the resolved element carrier name (List element or
	// Map value), derived during lowering from structured declared
	// types. Empty only for hand-built IR; valueTypeName then leaves
	// operator resolution to fail closed.
	ElemType string
}

// GraphFieldRef references a field of an (imported) graph.
type GraphFieldRef struct {
	Graph string
	Name  string
}

// VectorAxisValue reads one axis component of a vector value.
type VectorAxisValue struct {
	Base Value
	Axis string
}

// VectorLitValue is a vector literal (Vector2/Vector3/Quaternion)
// with lowered component values.
type VectorLitValue struct {
	Kind  string
	Items []Value
}

// MapLitValue is a map literal with lowered key/value operands.
type MapLitValue struct {
	Keys   []Value
	Values []Value
}

// EnumValueIR is one enum member value with its element witness.
type EnumValueIR struct {
	Enum      string
	Member    string
	Value     ElementScalar
	LocalType uint64
}

// ElementScalar carries an enum member's scalar payload.
type ElementScalar struct {
	Int      int64
	Float    float64
	Bool     bool
	Str      string
	IsString bool
	Literal  string
	Carrier  string
}

// LocStringValue is a LocString composite (key + format args).
type LocStringValue struct {
	Key  string
	Args []Value
}

// FunctionValueIR references a function as a value.
type FunctionValueIR struct {
	Target     CallTarget
	ResultType TypeID
}

type CallTargetKind uint8

const (
	CallLocal CallTargetKind = iota + 1
	CallGraph
	CallBuiltin
	// CallIndirect calls a function-typed value (local/property/
	// collection element); CallValue.Receiver carries the callee.
	CallIndirect
)

type CallTarget struct {
	Kind       CallTargetKind
	Name       string
	Graph      string // imported graph ID (CallGraph)
	GraphID    uint64 // imported graph numeric ID (CallGraph)
	FuncSlot   SlotID
	BuiltinID  uint64
	ReturnType TypeID
	Span       string // target function name span
}

// CallMode distinguishes ordinary calls from start/wait prefix calls
// (GRAMMAR §7.4).
type CallMode uint8

const (
	CallNormal CallMode = iota
	CallStart
	CallWait
)

// OutArg is one positional out-var argument of a call.
type OutArg struct {
	Name string
	Slot SlotID
	Type TypeID
	// Index is the position in the call's full operand list
	// (interleaved with Args in source order).
	Index int
	// Span is the formatted declaration span of the bound name
	// (stock out-operand position string).
	Span string
}

type CallValue struct {
	Target CallTarget
	Args   []Value
	Outs   []OutArg
	Mode   CallMode
	// Receiver is the callee value for CallIndirect targets.
	Receiver *Value
	// PrefixSpan is the formatted span of a start/wait prefix token;
	// stock uses it as the caller ID for indirect/builtin calls.
	PrefixSpan string
}

type BinaryValue struct {
	Op       BinaryOp
	Left     Value
	Right    Value
	Type     TypeID
	Opcode   string
	Selector int
}

type UnaryValue struct {
	Op UnaryOp
	X  Value
}

// Instr is a sealed lowered instruction.
type Instr interface {
	InstrKind() InstrKind
	sealInstr()
}

type InstrKind uint8

const (
	InstrReturn InstrKind = iota + 1
	InstrAssign
	InstrExpr
	InstrLocalDecl
	InstrIf
	InstrWhile
	InstrFor
	InstrBreak
	InstrContinue
	InstrFieldAssign
	InstrIndexedAssign
)

// InstrBase is the embedded common tag for all sealed instructions.
// NewInstr constructs it with a closed InstrKind; sealInstr remains unexported
// so only this package can implement Instr.
func NewInstr(k InstrKind) InstrBase { return InstrBase{K: k} }

type InstrBase struct{ K InstrKind }

func (b InstrBase) InstrKind() InstrKind { return b.K }
func (InstrBase) sealInstr()             {}

// ReturnSource distinguishes a bare return from a value return.
type ReturnSource uint8

const (
	ReturnBare ReturnSource = iota
	ReturnValue
)

type ReturnInstr struct {
	InstrBase
	Value  *Value
	Source ReturnSource
	Span   string
}

type AssignInstr struct {
	InstrBase
	Target SlotID
	Value  Value
	Span   string
}

type ExprInstr struct {
	InstrBase
	Value Value
	Span  string
}

type LocalDeclInstr struct {
	InstrBase
	Slot     SlotID
	Name     string
	Type     TypeID
	TypeName string
	// StorageID is the stock storage carrier ID for the boxed type
	// operand (V1 storageTypeIDFor): alias types map to 0 (object),
	// inferred nil locals to the RetSub sentinel; zero omits f17.
	StorageID uint64
	Init      *Value
	Span      string
}

type IfInstr struct {
	InstrBase
	Cond Value
	Then []Instr
	Else []Instr
	Span string
}

type WhileInstr struct {
	InstrBase
	Cond Value
	Body []Instr
	Span string
}

type ForInstr struct {
	InstrBase
	Bounds []Value
	Key    string
	Value  string
	// KeySpan/ValueSpan are formatted iterator declaration spans
	// emitted as leading string params (V1 loop Vars); empty when
	// the AST carried no spans (hand-built IR).
	KeySpan   string
	ValueSpan string
	// KeySlot/ValueSlot are the iterator local slots, registered by
	// emit so reads inside the body carry declaration-span params.
	KeySlot   SlotID
	ValueSlot SlotID
	Iter      Value
	Body      []Instr
	Span      string
}

type BreakInstr struct {
	InstrBase
	Span string
}

type ContinueInstr struct {
	InstrBase
	Span string
}

type FieldAssignInstr struct {
	InstrBase
	Object Value
	Field  string
	Value  Value
	// Op is the compound binary operator (0 = plain assignment).
	Op   BinaryOp
	Span string
}

// IndexedAssignInstr writes one collection element (plain or compound).
type IndexedAssignInstr struct {
	InstrBase
	Target CollectionReadValue
	Value  Value
	Op     BinaryOp
	Span   string
}
