package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
)

// tests for the sealed Ref union: envelope + payload per
// kind, no god-struct. Only kinds a producer actually mints in
// this increment exist (RefTypeName via the registry helper);
// later families add kind+payload+handler together.

func TestRefTypeNameEnvelope(t *testing.T) {
	target := SymbolID{
		Module: Module{Origin: OriginProject, Path: "project/Types.fcc"},
		Kind:   KindEnum, Name: "ScoreRank",
	}
	span := contract.Span{File: 3, StartLine: 7, StartCol: 12}
	ref := NewTypeNameRef(target, span)
	if ref.Kind != RefTypeName {
		t.Fatalf("Kind = %v, want RefTypeName", ref.Kind)
	}
	p, ok := ref.Payload.(*TypeNameRefPayload)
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
	var ref Ref
	if ref.Kind != RefNone || ref.Payload != nil {
		t.Fatalf("zero Ref = %+v, want RefNone/nil", ref)
	}
	if ref.Validate() {
		t.Errorf("zero Ref must not Validate (RefNone is never a valid outcome)")
	}
	bad := Ref{Kind: RefTypeName} // kind without payload
	if bad.Validate() {
		t.Errorf("kind/payload mismatch must not Validate")
	}
}

func TestRefKindStringForms(t *testing.T) {
	cases := map[RefKind]string{
		RefNone:     "none",
		RefTypeName: "type_name",
		RefKind(99): "unknown",
	}
	for k, want := range cases {
		if k.String() != want {
			t.Errorf("RefKind(%d).String() = %q, want %q", k, k.String(), want)
		}
	}
}

// The registry helper resolves a type-position name through
// the visible project declarations in namedTypeID kind
// order (type, enum, tuple, alias, component, funcpoint);
// ambiguity in any kind stops the search instead of falling
// through to a later kind.
func TestRegistryTypeNameRef(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")
	span := contract.Span{File: 1, StartLine: 12}

	ref, res := reg.typeNameRef(main, "ScoreRank", span, false)
	if res.Status != LookupFound {
		t.Fatalf("ScoreRank = %+v, want Found", res.Status)
	}
	p, ok := ref.Payload.(*TypeNameRefPayload)
	if !ok || p.Target.Kind != KindEnum || p.Target.Name != "ScoreRank" ||
		p.Target.Module.Path != "project/Types.fcc" || p.Span != span {
		t.Fatalf("ScoreRank payload = %+v", ref.Payload)
	}
	if !ref.Validate() {
		t.Fatalf("resolved TypeNameRef must Validate")
	}

	helper := reg.SourceModule("project/Helper.fcg") // imports nothing
	ref, res = reg.typeNameRef(helper, "ScoreRank", span, false)
	if res.Status != LookupNotFound || ref.Payload != nil {
		t.Fatalf("unimported ScoreRank = %+v / %T, want NotFound + zero Ref", res.Status, ref.Payload)
	}

	_, res = reg.typeNameRef(main, "Widget", span, false)
	if res.Status != LookupAmbiguous {
		t.Fatalf("ambiguous Widget = %+v, want Ambiguous (no fall-through)", res.Status)
	}
}
