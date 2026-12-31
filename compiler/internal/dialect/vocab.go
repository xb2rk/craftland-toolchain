package dialect

// Language vocabulary shared by every stage:
// the single definition of the operator/decl-kind enums that
// frontend/ast and ir previously mirrored by hand. Aliases in
// those packages re-export these types (identical types, no
// mirror conversions); archguard bans a second definition.

// DeclKind is the canonical declaration vocabulary shared
// by sema's registry symbols and the header stages. The nine
// header forms keep their historical HeaderKind numeric
// values; DeclField is the member-only addition. Sema's Kind
// and ir's HeaderKind are aliases of this type, so there is
// no second decl-kind enum to keep in sync.
type DeclKind uint8

const (
	DeclTuple DeclKind = iota + 1
	DeclComponent
	DeclEnum
	DeclType
	DeclFuncPoint
	DeclFunc
	DeclEvent
	DeclGraph
	DeclAlias
	DeclField
)

// HeaderKind is the header-file subset of DeclKind. The
// Header* spellings are retained for stage handler tables;
// HeaderDefine is DeclType and HeaderDeclareGraph is
// DeclGraph at the value level.
type HeaderKind = DeclKind

const (
	HeaderTuple        = DeclTuple
	HeaderComponent    = DeclComponent
	HeaderEnum         = DeclEnum
	HeaderDefine       = DeclType
	HeaderFuncPoint    = DeclFuncPoint
	HeaderFunc         = DeclFunc
	HeaderEvent        = DeclEvent
	HeaderDeclareGraph = DeclGraph
	HeaderAlias        = DeclAlias
)

// String returns the registry spelling of a DeclKind.
func (k DeclKind) String() string {
	switch k {
	case DeclType:
		return "type"
	case DeclEnum:
		return "enum"
	case DeclAlias:
		return "alias"
	case DeclFuncPoint:
		return "funcpoint"
	case DeclTuple:
		return "tuple"
	case DeclComponent:
		return "component"
	case DeclGraph:
		return "graph"
	case DeclFunc:
		return "func"
	case DeclEvent:
		return "event"
	case DeclField:
		return "field"
	}
	return "unknown"
}

// AllHeaderKinds lists the header subset of DeclKind in
// declaration order: the single enumeration stage handler
// tables prove exhaustiveness against.
func AllHeaderKinds() []HeaderKind {
	return []HeaderKind{
		HeaderTuple, HeaderComponent, HeaderEnum, HeaderDefine,
		HeaderFuncPoint, HeaderFunc, HeaderEvent,
		HeaderDeclareGraph, HeaderAlias,
	}
}

// UnaryOp classifies prefix unary operators (GRAMMAR §8.1 level 10).
type UnaryOp uint8

// Unary* names avoid colliding with the Opcode handles of the
// same spelling (OpNot is a wire opcode, not the ! operator).
const (
	UnaryPos UnaryOp = iota + 1
	UnaryNeg
	UnaryNot
	UnaryBitNot
)

// BinaryOp classifies binary operators (GRAMMAR §8.1 levels 1-9).
type BinaryOp uint8

const (
	OpAdd BinaryOp = iota + 1
	OpSub
	OpMul
	OpDiv
	OpMod
	OpEq
	OpNeq
	OpLt
	OpLte
	OpGt
	OpGte
	OpAnd
	OpOr
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
)

// AssignOp classifies varModify operators (GRAMMAR §7.6).
type AssignOp uint8

const (
	AssignOpEq AssignOp = iota + 1
	AssignOpAdd
	AssignOpSub
	AssignOpMul
	AssignOpDiv
	AssignOpMod
	AssignOpBitAnd
	AssignOpBitOr
	AssignOpBitXor
	AssignOpShl
	AssignOpShr
)

// Binary returns the binary operator a compound assignment
// computes with (AssignOpAdd -> OpAdd, ...). Eq has no binary
// form and reports false.
func (op AssignOp) Binary() (BinaryOp, bool) {
	switch op {
	case AssignOpAdd:
		return OpAdd, true
	case AssignOpSub:
		return OpSub, true
	case AssignOpMul:
		return OpMul, true
	case AssignOpDiv:
		return OpDiv, true
	case AssignOpMod:
		return OpMod, true
	case AssignOpBitAnd:
		return OpBitAnd, true
	case AssignOpBitOr:
		return OpBitOr, true
	case AssignOpBitXor:
		return OpBitXor, true
	case AssignOpShl:
		return OpShl, true
	case AssignOpShr:
		return OpShr, true
	}
	return 0, false
}

// GenericFamily is the typed generic base of a generic type,
// assigned by the parser from the List/Map/entity token kind so
// downstream phases compare enums, not spellings.
type GenericFamily uint8

const (
	FamilyNone GenericFamily = iota
	FamilyList
	FamilyMap
	FamilyEntity
)

func (f GenericFamily) String() string {
	switch f {
	case FamilyList:
		return "List"
	case FamilyMap:
		return "Map"
	case FamilyEntity:
		return "entity"
	}
	return ""
}

// CastLitAction is the stamped verdict for one literal cast
// : sema decides, lower stamps it into
// ir.CastPayload, emit only executes it. The zero value is
// the natural encoding through the target carrier.
type CastLitAction uint8

const (
	CastLitEncodeTarget CastLitAction = iota // re-encode the literal through the target carrier
	CastLitKeepInt                           // LitInt as int: value kept, unboxed
	CastLitKeepInt64                         // LitInt as int64: value kept, boxed
	CastLitZeroSlot                          // read the target carrier's zero slot
)

// AliasOp classifies an alias combination operator (GRAMMAR §9.4).
type AliasOp uint8

const (
	AliasOr AliasOp = iota + 1
	AliasAnd
)
