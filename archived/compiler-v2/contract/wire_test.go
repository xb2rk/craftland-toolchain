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
	canon, err := msg.Canonical()
	if err != nil {
		t.Fatal(err)
	}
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

func TestWireCanonicalRejectsDuplicateFieldAndNilValue(t *testing.T) {
	cases := []struct {
		name string
		msg  WireMessage
	}{
		{"duplicate field", WireMessage{Fields: []Field{{No: 1, Value: IntVal(1)}, {No: 1, Value: IntVal(2)}}}},
		{"nil value", WireMessage{Fields: []Field{{No: 1, Value: nil}}}},
		{"nested duplicate", WireMessage{Fields: []Field{{No: 3, Value: MsgVal{Schema: 2, Fields: []Field{{No: 1, Value: BoolVal(true)}, {No: 1, Value: BoolVal(false)}}}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.msg.Canonical(); err == nil {
				t.Fatalf("Canonical accepted %s", tc.name)
			}
		})
	}
}

func TestDiagnosticHasTypedCodeAndSpan(t *testing.T) {
	d := Diagnostic{
		Rule:     RuleIdentifierUndefined,
		Severity: SeverityError,
		Phase:    PhaseBind,
		Span:     Span{File: FileID(3), Start: 10, End: 19},
		Message:  "unresolved symbol",
	}
	if !d.Rule.IsKnown() || d.Phase != PhaseBind || d.Span.File != 3 {
		t.Fatalf("invalid typed diagnostic: %+v", d)
	}
	if RuleID(9999).IsKnown() {
		t.Fatal("unknown diagnostic rule considered known")
	}
	if d.Rule.StockCode() != "Error_IdentifierUndefined" {
		t.Fatalf("stock code = %q", d.Rule.StockCode())
	}
}
