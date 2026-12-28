package wire

import "testing"

// Regression (baseline 2026-12-28, LethalRun corpus): a nil *Msg nested in a
// repeated message field (unsupported event rule) panicked EncodeMsg.
// Encoding must be total: nil in, empty out, never a panic.
func TestEncodeMsgNilSafe(t *testing.T) {
	if got := EncodeMsg(nil, "Graph"); len(got) != 0 {
		t.Fatalf("EncodeMsg(nil) = %v, want empty", got)
	}
	g := NewMsg(map[int][]any{
		GraphFieldName:  S1("G"),
		GraphFieldRules: MsgsToAny([]*Msg{nil, NewMsg(map[int][]any{GraphFieldName: S1("r")})}),
	})
	blob := EncodeMsg(g, "Graph")
	if len(blob) == 0 {
		t.Fatal("encoded graph is empty")
	}
	dec := DecodeMsg(blob, "Graph")
	if dec == nil {
		t.Fatal("decode returned nil")
	}
	if MsgStr(dec, GraphFieldName) != "G" {
		t.Fatalf("name=%q", MsgStr(dec, GraphFieldName))
	}
}

func TestMsgsToAnySkipsNil(t *testing.T) {
	a := NewMsg(map[int][]any{GraphFieldName: S1("a")})
	out := MsgsToAny([]*Msg{nil, a, nil})
	if len(out) != 1 || out[0] != any(a) {
		t.Fatalf("out=%v, want exactly [a]", out)
	}
	if out := MsgsToAny(nil); len(out) != 0 {
		t.Fatalf("MsgsToAny(nil)=%v, want empty", out)
	}
}
