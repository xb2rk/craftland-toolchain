package contract

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// ComputeIdentity returns a copy of id with Key set to the canonical digest.
// Each field is prefixed by a distinct domain tag and length, so swapping
// equal-shaped digests between fields cannot collide.
func ComputeIdentity(id Identity) Identity {
	h := sha256.New()
	writeTagged(h, 0, "craftland-compiler-v2-identity-v1")
	writeTagged(h, 1, id.Producer)
	writeTagged(h, 2, id.ProducerVersion)
	writeTagged(h, 3, id.SchemaVersion)
	writeTagged(h, 4, id.ValidatorVersion)
	writeTagged(h, 5, id.DialectID)
	writeTagged(h, 6, id.CompilerHash)
	writeTagged(h, 7, id.LibrariesHash)
	writeTagged(h, 8, id.MirrorHash)
	writeTagged(h, 9, id.ProfileHash)
	writeTagged(h, 10, id.SourcesDigest)
	writeTagged(h, 11, id.EditorDigest)
	var flags [1]byte
	if id.Flags.Debug {
		flags[0] |= 1
	}
	if id.Flags.Optimize {
		flags[0] |= 2
	}
	writeTagged(h, 12, string(flags[:]))
	id.Key = hex.EncodeToString(h.Sum(nil))
	return id
}

// VerifyIdentity fails closed when Key does not match the canonical recompute.
func VerifyIdentity(id Identity) error {
	want := ComputeIdentity(id)
	if want.Key != id.Key {
		return fmt.Errorf("contract: identity key mismatch")
	}
	return nil
}

func writeTagged(h interface{ Write([]byte) (int, error) }, tag uint8, value string) {
	var prefix [5]byte
	prefix[0] = tag
	binary.BigEndian.PutUint32(prefix[1:], uint32(len(value)))
	_, _ = h.Write(prefix[:])
	_, _ = h.Write([]byte(value))
}
