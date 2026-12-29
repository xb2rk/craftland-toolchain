package studiowrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// telemetryEvent is one JSONL record per wrapper invocation.
// Status values: ok (editor compile published), equal/diff
// (shadow comparison verdict), stock-failed, emitter-failed,
// stock-direct (delegated), error.
type telemetryEvent struct {
	Time    string `json:"time"`
	Kind    string `json:"kind,omitempty"` // FCC_BUILD_KIND as seen
	Mode    string `json:"mode,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Warning string `json:"warning,omitempty"`
	Project string `json:"project,omitempty"`
	Exit    int    `json:"exit"`
	StockMS int64  `json:"stockMs,omitempty"`
	EmitMS  int64  `json:"emitMs,omitempty"`
	// Shadow comparison summary (capped samples).
	Shadow string   `json:"shadowStatus,omitempty"`
	Diffs  int      `json:"diffs,omitempty"`
	Sample []string `json:"sample,omitempty"`
	// Dangerous records publish-replacement invocations.
	Dangerous bool `json:"dangerous,omitempty"`
}

func newEvent(kind, mode, project string) telemetryEvent {
	return telemetryEvent{
		Time:    time.Now().UTC().Format(time.RFC3339),
		Kind:    kind,
		Mode:    mode,
		Project: project,
	}
}

// appendTelemetry appends one JSON line; failures are returned
// for the caller to warn on stderr (telemetry never fails a
// build).
func appendTelemetry(path string, ev telemetryEvent) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}
