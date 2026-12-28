package sema

import (
	"fmt"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
)

// RefKind classifies one fully resolved reference. Every value-position
// Ident/Member/Call/EntityRef node the checker visits must carry
// exactly one Ref (RefNone is never a valid outcome); unresolved forms
// are diagnosed at sema and counted in CheckResult.RefMissing for the
// coverage gate. Lower copies Ref into IR; emit switches on RefKind
// exhaustively and never re-resolves names (DESIGN-BIGBANG §4).
type RefKind uint8

const (
	RefNone RefKind = iota
	RefLocalSlot
	RefSelfField
	RefGraphField
	RefPropertyRead
	RefPropertyValue
	RefTupleField
	RefVectorAxis
	RefEnumValue
	RefEventValue
	RefGraphRef
	RefFuncValue
	RefCall
	RefEntityRef
	RefTypeName
)

func (k RefKind) String() string {
	switch k {
	case RefLocalSlot:
		return "local_slot"
	case RefSelfField:
		return "self_field"
	case RefGraphField:
		return "graph_field"
	case RefPropertyRead:
		return "property_read"
	case RefPropertyValue:
		return "property_value"
	case RefTupleField:
		return "tuple_field"
	case RefVectorAxis:
		return "vector_axis"
	case RefEnumValue:
		return "enum_value"
	case RefEventValue:
		return "event_value"
	case RefGraphRef:
		return "graph_ref"
	case RefFuncValue:
		return "func_value"
	case RefCall:
		return "call"
	case RefEntityRef:
		return "entity_ref"
	case RefTypeName:
		return "type_name"
	}
	return "none"
}

// RefCallMode mirrors the wire-relevant call prefix: plain invoke,
// start (async detached), wait (await). Expression-vs-statement is
// carried by the IR node position, not the mode.
type RefCallMode uint8

const (
	RefCallPlain RefCallMode = iota
	RefCallStart
	RefCallWait
)

// Ref is one resolved reference payload. Only the fields for Kind are
// meaningful; constructors in this file are the only writers.
type Ref struct {
	Kind RefKind

	// RefSelfField / RefGraphField: declaration name-token span.
	Span contract.Span
	// RefGraphField / RefGraphRef / RefFuncValue: owning module.
	Module string
	Graph  string
	// RefFuncValue: callee name and optional receiver expression.
	FuncName string
	Receiver ast.Expr
	// RefPropertyRead / RefPropertyValue / RefEventValue: baked wire
	// ID when resolvable from mirror/editor tables.
	Component string
	ID        uint64
	HasID     bool
	// RefTupleField: declaration slot index.
	Slot int
	// RefVectorAxis: carrier head ("Vector2"/"Vector3") and axis name.
	VectorHead string
	Axis       string
	// RefEnumValue: decoded literal.
	EnumType   string
	EnumText   string
	EnumString bool
	EnumBoxed  bool
	// RefEntityRef: globalEntity when true, thisEntity otherwise.
	Global bool
	// RefCall:
	Mode       RefCallMode
	Target     SymbolID
	HasTarget  bool
	TargetSpan contract.Span
	Sig        *ast.Signature
	Result     TypeInfo
	HasResult  bool
}

func (c *checker) recordRef(node ast.Node, r Ref) {
	if c.refs == nil {
		c.refs = map[ast.Node]Ref{}
	}
	c.refs[node] = r
}

// noteRefMissing records a value node that reached the end of its
// check without a Ref (deduplicated by node identity).
func (c *checker) noteRefMissing(e ast.Expr) {
	if c.refMissingSeen == nil {
		c.refMissingSeen = map[ast.Node]bool{}
	}
	if c.refMissingSeen[e] {
		return
	}
	c.refMissingSeen[e] = true
	sp := e.Span()
	c.refMissing = append(c.refMissing, fmt.Sprintf("%s:%d:%d %T", sp.Path, sp.StartLine, sp.StartCol, e))
}

// refFromFact converts a MemberFact (existing fact channel) into a Ref.
func refFromFact(f MemberFact) Ref {
	switch f.Kind {
	case MemberFactEnum:
		return Ref{Kind: RefEnumValue, EnumType: f.EnumType, EnumText: f.EnumText, EnumString: f.EnumString, EnumBoxed: f.EnumBoxed}
	case MemberFactProperty:
		return Ref{Kind: RefPropertyRead, Component: f.Component, ID: f.ID, HasID: f.HasID}
	case MemberFactPropertyValue:
		return Ref{Kind: RefPropertyValue, Component: f.Component, ID: f.ID, HasID: f.HasID}
	case MemberFactGraphField:
		return Ref{Kind: RefGraphField, Graph: f.Graph, Module: f.GraphModule, Span: f.FieldSpan}
	case MemberFactEvent:
		return Ref{Kind: RefEventValue, ID: f.ID, HasID: f.HasID}
	case MemberFactTuple:
		return Ref{Kind: RefTupleField, Slot: f.Slot}
	case MemberFactGraphRef:
		return Ref{Kind: RefGraphRef, Graph: f.Graph, Module: f.GraphModule}
	}
	return Ref{Kind: RefNone}
}

func refCallModeOf(m callMode) RefCallMode {
	switch m {
	case callStartMode:
		return RefCallStart
	case callWaitMode:
		return RefCallWait
	default:
		return RefCallPlain
	}
}

// selfFieldSpan returns the name-token span of a graph field in the
// graph currently being checked (zero when absent/declarative).
func selfFieldSpan(g *ast.GraphDecl, name string) contract.Span {
	if g == nil {
		return contract.Span{}
	}
	for _, elem := range g.Body {
		if fd, ok := elem.(*ast.FieldDecl); ok && fd.Name == name {
			return fd.NameSpan
		}
	}
	return contract.Span{}
}
