package generation

import "testing"

func TestInferOperandRoleFromSignatures(t *testing.T) {
	api := APIEntry{Name: "Dispatch", Signatures: []Declaration{
		{Name: "Dispatch", Params: []string{"EventID", "entity", "List<object>"}},
	}}
	role, ok, err := inferOperandRole(api)
	if err != nil || !ok {
		t.Fatalf("inferOperandRole = %+v, %v, %v", role, ok, err)
	}
	if role.Space != "event" || role.Position != 0 {
		t.Fatalf("role = %+v, want event position 0", role)
	}
	conflict := APIEntry{Name: "Dispatch", Signatures: []Declaration{
		{Params: []string{"EventID"}},
		{Params: []string{"int", "EventID"}},
	}}
	if _, _, err := inferOperandRole(conflict); err == nil {
		t.Fatal("conflicting signature roles were accepted")
	}
	plain := APIEntry{Name: "Plain", Signatures: []Declaration{{Params: []string{"int", "string"}}}}
	if _, ok, err := inferOperandRole(plain); err != nil || ok {
		t.Fatalf("plain signature inferred role: ok=%v err=%v", ok, err)
	}
}
