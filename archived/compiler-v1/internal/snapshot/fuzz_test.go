package snapshot

import (
	"testing"

	"craftland/compiler/internal/generation"
)

func FuzzEditorGenSymbolFingerprint(f *testing.F) {
	f.Add([]byte(`{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"FileSpaces":[]}`))
	f.Add([]byte(`{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"reg":"reg:abc123"}`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 8192 {
			t.Skip("keep fingerprint fuzz inputs bounded")
		}
		stable, volatile := generation.SymbolFingerprintParts(data)
		stable2, volatile2 := generation.SymbolFingerprintParts(append([]byte(nil), data...))
		if stable != stable2 || volatile != volatile2 {
			t.Fatal("fingerprint is not deterministic")
		}
		_ = generation.SymbolPartsParseable(stable, volatile)
	})
}
