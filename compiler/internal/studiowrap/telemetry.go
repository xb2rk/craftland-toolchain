package studiowrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"craftland/compiler/contract"
)

type telemetryEvent struct {
	Time            string                     `json:"ts"`
	Route           string                     `json:"route"`
	Reason          string                     `json:"reason,omitempty"`
	Mode            string                     `json:"mode,omitempty"`
	Kind            string                     `json:"kind,omitempty"`
	CacheHit        bool                       `json:"cacheHit"`
	IdentityKey     string                     `json:"identityKey,omitempty"`
	Producer        string                     `json:"producer,omitempty"`
	ProducerVersion string                     `json:"producerVersion,omitempty"`
	Files           int                        `json:"files"`
	Bytes           int64                      `json:"bytes"`
	ShadowStatus    string                     `json:"shadowStatus,omitempty"`
	ShadowEqual     bool                       `json:"shadowEqual,omitempty"`
	ShadowDiff      int                        `json:"shadowDiff,omitempty"`
	Exit            int                        `json:"exit"`
	ElapsedMS       int64                      `json:"elapsedMs"`
	Warning         string                     `json:"warning,omitempty"`
	Diagnostics     int                        `json:"diagnostics,omitempty"`
	Validation      *contract.ValidationResult `json:"validation,omitempty"`
}

func appendTelemetry(path string, event telemetryEvent) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func bundleByteSize(files map[string][]byte) int64 {
	var total int64
	for _, data := range files {
		total += int64(len(data))
	}
	return total
}

func nowString(now func() time.Time) string {
	if now == nil {
		now = time.Now
	}
	return now().UTC().Format(time.RFC3339Nano)
}
