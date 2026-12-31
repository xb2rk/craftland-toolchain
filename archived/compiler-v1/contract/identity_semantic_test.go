package contract

import "testing"

func TestIdentityUsesSemanticEditorDigest(t *testing.T) {
	p := PreparedInputs{
		ProjectID: "p", DialectID: "d",
		EditorGenFiles: []SourceFile{{Path: "EditorGenSymbol.json", SHA256: "raw1", Size: 1}},
	}
	idRaw := p.Identity("x", "1", "r1")
	p.EditorGenSemanticDigest = "semantic-xyz"
	idSem := p.Identity("x", "1", "r1")
	if idSem.EditorGenDigest != "semantic-xyz" {
		t.Fatalf("expected semantic digest, got %s", idSem.EditorGenDigest)
	}
	if idSem.EditorGenRawDigest != idRaw.EditorGenDigest {
		t.Fatalf("raw digest mismatch: %s vs %s", idSem.EditorGenRawDigest, idRaw.EditorGenDigest)
	}
	if idSem.Key == idRaw.Key {
		t.Fatalf("key must differ when semantic digest differs")
	}
}
