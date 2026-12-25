package compare

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"craftland/compiler-v2/internal/wire"
)

// FCCBSummary is a partial, fact-backed semantic view of a stock .fccb.
// Confirmed: f2 envelope -> f5 display path, f1 opaque payload.
// Inner f1 schema not confirmed.
type FCCBSummary struct {
	Path      string
	F1SHA256  string
	F1Size    int
}

func ExtractFCCBSummary(data []byte) (FCCBSummary, error) {
	top, err := wire.DecodeRaw(data)
	if err != nil {
		return FCCBSummary{}, fmt.Errorf("fccb: top: %w", err)
	}
	if len(top) != 1 || top[0].Number != 2 || top[0].Wire != 2 {
		return FCCBSummary{}, fmt.Errorf("fccb: expected f2 envelope")
	}
	inner, err := wire.DecodeRaw(top[0].Bytes)
	if err != nil {
		return FCCBSummary{}, fmt.Errorf("fccb: inner: %w", err)
	}
	var s FCCBSummary
	for _, f := range inner {
		switch {
		case f.Number == 5 && f.Wire == 2:
			s.Path = string(f.Bytes)
		case f.Number == 1 && f.Wire == 2:
			sum := sha256.Sum256(f.Bytes)
			s.F1SHA256 = hex.EncodeToString(sum[:])
			s.F1Size = len(f.Bytes)
		}
	}
	return s, nil
}

func CompareFCCBSummary(a, b FCCBSummary) (equal bool, reasons []string) {
	if a.Path != b.Path {
		reasons = append(reasons, fmt.Sprintf("path: %q != %q", a.Path, b.Path))
	}
	// f1 payload hash compared as opaque bytes (semantic meaning unknown).
	if a.F1SHA256 != b.F1SHA256 {
		reasons = append(reasons, fmt.Sprintf("f1 sha256: %s != %s", a.F1SHA256, b.F1SHA256))
	}
	return len(reasons) == 0, reasons
}
