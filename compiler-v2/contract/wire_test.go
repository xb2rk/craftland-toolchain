package contract

import (
	"testing"
)

func TestWireMessageFieldOrderStableAndUnknownPreserved(t *testing.T) {
	msg := WireMessage{
		Schema: 7,
		Fields: []Field{
			{No: 17, Value: StrVal("late")},
			{No: 3, Value: IntVal(-42)},
			{No: 9, Value: MsgVal{Schema: 2, Fields: []Field{{No: 1, Value: BoolVal(true)}}}},
		},
	}
	canon := msg.Canonical()
	if canon.Fields[0].No != 3 || canon.Fields[1].No != 9 || canon.Fields[2].No != 17 {
		t.Fatalf("fields not sorted: %v", canon.Fields)
	}
	if len(canon.Fields) != 3 {
		t.Fatalf("unknown fields dropped: %v", canon.Fields)
	}
	inner, ok := canon.Fields[1].Value.(MsgVal)
	if !ok || inner.Fields[0].No != 1 {
		t.Fatalf("nested message lost: %#v", canon.Fields[1].Value)
	}
}

func TestDiagnosticHasTypedCodeAndSpan(t *testing.T) {
	d := Diagnostic{
		Code:     DiagUnresolvedSymbol,
		Severity: SeverityError,
		Phase:    PhaseBind,
		Span:     Span{File: FileID(3), Start: 10, End: 19},
		Message:  "unresolved symbol",
	}
	if !d.Code.IsKnown() || d.Phase != PhaseBind || d.Span.File != 3 {
		t.Fatalf("invalid typed diagnostic: %+v", d)
	}
	if DiagCode(9999).IsKnown() {
		t.Fatal("unknown diagnostic code considered known")
	}
}
