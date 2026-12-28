package sema_test

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
)

// T5 red tests for the sealed Ref union: envelope + payload per
// kind, no god-struct. Only kinds a producer actually mints in
// this increment exist (RefTypeName via the registry helper);
// later families add kind+payload+handler together.

func TestRefTypeNameEnvelope(t *testing.T) {
	target := sema.SymbolID{
		Origin: sema.OriginProject, Module: "project/Types.fcc",
		Kind: sema.KindEnum, Name: "ScoreRank",
	}
	span := contract.Span{File: 3, StartLine: 7, StartCol: 12}
	ref := sema.NewTypeNameRef(target, span)
	if ref.Kind != sema.RefTypeName {
		t.Fatalf("Kind = %v, want RefTypeName", ref.Kind)
	}
	p, ok := ref.Payload.(*sema.TypeNameRefPayload)
	if !ok {
		t.Fatalf("Payload type = %T, want *TypeNameRefPayload", ref.Payload)
	}
	if p.Target != target {
		t.Errorf("payload Target = %+v, want %+v", p.Target, target)
	}
	if p.Span != span {
		t.Errorf("payload Span = %+v, want %+v", p.Span, span)
	}
	if !ref.Validate() {
		t.Errorf("constructed RefTypeName must Validate")
	}
}

func TestRefZeroIsInvalid(t *testing.T) {
	var ref sema.Ref
	if ref.Kind != sema.RefNone || ref.Payload != nil {
		t.Fatalf("zero Ref = %+v, want RefNone/nil", ref)
	}
	if ref.Validate() {
		t.Errorf("zero Ref must not Validate (RefNone is never a valid outcome)")
	}
	bad := sema.Ref{Kind: sema.RefTypeName} // kind without payload
	if bad.Validate() {
		t.Errorf("kind/payload mismatch must not Validate")
	}
}

func TestRefKindStringForms(t *testing.T) {
	cases := map[sema.RefKind]string{
		sema.RefNone:     "none",
		sema.RefTypeName: "type_name",
		sema.RefKind(99): "unknown",
	}
	for k, want := range cases {
		if k.String() != want {
			t.Errorf("RefKind(%d).String() = %q, want %q", k, k.String(), want)
		}
	}
}

// The registry helper resolves a type-position name through
// the visible project declarations in V1 namedTypeID kind
// order (type, enum, tuple, alias, component, funcpoint);
// ambiguity in any kind stops the search instead of falling
// through to a later kind.
func TestRegistryTypeNameRef(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")
	span := contract.Span{File: 1, StartLine: 12}

	ref, res := reg.TypeNameRef(main, "ScoreRank", span, false)
	if res.Status != sema.LookupFound {
		t.Fatalf("ScoreRank = %+v, want Found", res.Status)
	}
	p, ok := ref.Payload.(*sema.TypeNameRefPayload)
	if !ok || p.Target.Kind != sema.KindEnum || p.Target.Name != "ScoreRank" ||
		p.Target.Module != "project/Types.fcc" || p.Span != span {
		t.Fatalf("ScoreRank payload = %+v", ref.Payload)
	}
	if !ref.Validate() {
		t.Fatalf("resolved TypeNameRef must Validate")
	}

	helper := reg.SourceModule("project/Helper.fcg") // imports nothing
	ref, res = reg.TypeNameRef(helper, "ScoreRank", span, false)
	if res.Status != sema.LookupNotFound || ref.Payload != nil {
		t.Fatalf("unimported ScoreRank = %+v / %T, want NotFound + zero Ref", res.Status, ref.Payload)
	}

	_, res = reg.TypeNameRef(main, "Widget", span, false)
	if res.Status != sema.LookupAmbiguous {
		t.Fatalf("ambiguous Widget = %+v, want Ambiguous (no fall-through)", res.Status)
	}
}
