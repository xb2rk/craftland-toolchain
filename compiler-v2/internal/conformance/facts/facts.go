package facts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// FactRecord is a confirmed, evidence-backed stock behavior fact.
//
// Why this shape: a parity diff detects mismatch but does not explain mechanism.
// A fact record makes the mechanism explicit and auditable so we can encode it
// into model/tests without guessing.
type FactRecord struct {
	ID         string    `json:"id"`
	Question   string    `json:"question"`
	Method     string    `json:"method"`      // e.g. "rea+ghidra", "stock-run+hash", "source"
	Tool       string    `json:"tool"`        // tool/version
	Budget     string    `json:"budget"`      // e.g. "25m"
	Input      string    `json:"input"`       // what was inspected/run
	Evidence   string    `json:"evidence"`    // observed evidence (hash, output, REA finding)
	Conclusion string    `json:"conclusion"`  // the confirmed mechanism/rule
	SchemaImpact string  `json:"schemaImpact,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
}

// SaveJSON writes a fact record as indented JSON.
func SaveJSON(path string, rec FactRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

func LoadJSON(path string) (FactRecord, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return FactRecord{}, err
	}
	var rec FactRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return FactRecord{}, err
	}
	return rec, nil
}
