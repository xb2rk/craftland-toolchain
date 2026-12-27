package contract

import (
	"crypto/sha256"
	"encoding/hex"
)

// Digest is a stable SHA-256 content digest.
type Digest [32]byte

func (d Digest) String() string { return hex.EncodeToString(d[:]) }

func (d Digest) IsZero() bool { return d == Digest{} }

// SumSHA256 computes a digest for raw bytes.
func SumSHA256(b []byte) Digest { return sha256.Sum256(b) }

// SumParts computes a deterministic digest over labeled byte parts.
// Each part is length-prefixed to avoid ambiguity.
func SumParts(parts ...[]byte) Digest {
	h := sha256.New()
	var lenbuf [8]byte
	for _, p := range parts {
		n := uint64(len(p))
		for i := 0; i < 8; i++ {
			lenbuf[7-i] = byte(n >> (8 * i))
		}
		_, _ = h.Write(lenbuf[:])
		_, _ = h.Write(p)
	}
	var out Digest
	copy(out[:], h.Sum(nil))
	return out
}
