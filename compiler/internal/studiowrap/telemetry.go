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
// compile-failed (our diagnostics reported, exit 1),
// stock-direct (delegated), error.
type telemetryEvent struct {
	Time string `json:"time"`
	Kind string `json:"kind,omitempty"` // FCC_BUILD_KIND as seen
	// Purpose is FCC_COMPILE_PURPOSE as derived by asar-v2
	// compile-dedupe (editor/preview/build/publish or caller-set);
	// recording only, routing is unchanged (join key only).
	Purpose string `json:"purpose,omitempty"`
	// TraceID is FCC_TRACE_ID as threaded by publish-route, when
	// present; joins one editor action across dedupe/wrapper logs.
	TraceID string `json:"traceId,omitempty"`
	// EditorDigest is FCC_EDITORGEN_DIGEST: SHA-256 (hex) of the
	// registration-normalized EditorGenSymbol.json as computed by
	// compile-dedupe (one of its key parts). Replaces the old
	// boolean FCC_EDITORGEN_READY assertion with a joinable
	// digest (pairing contract); recording only.
	EditorDigest string `json:"editorDigest,omitempty"`
	// Cache is the L3 exact-bundle outcome of our compile:
	// "hit" | "miss" | "disabled" (omitted when not applicable,
	// e.g. stock-direct rows). A recorded fact since 11.5, no
	// longer inferred from emitMs.
	Cache string `json:"cache,omitempty"`
	// Sources is the prepared input file count (changed-inputs
	// proxy for the pairing join; the exact identity lives in
	// the bundle identity, not duplicated here).
	Sources int `json:"sources,omitempty"`
	// DiagErrors is the compile error-diagnostic count when our
	// compile ran (structured diagnostics summary; full texts
	// stay on stderr/stdout of the invocation).
	DiagErrors int    `json:"diagErrors,omitempty"`
	Mode       string `json:"mode,omitempty"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	Warning    string `json:"warning,omitempty"`
	Project    string `json:"project,omitempty"`
	Exit       int    `json:"exit"`
	StockMS    int64  `json:"stockMs,omitempty"`
	EmitMS     int64  `json:"emitMs,omitempty"`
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
