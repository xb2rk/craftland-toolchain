package studiowrap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"craftland/compiler/contract"
)

type telemetryEvent struct {
	Time               string                     `json:"ts"`
	Route              string                     `json:"route"`
	Reason             string                     `json:"reason,omitempty"`
	Mode               string                     `json:"mode,omitempty"`
	Kind               string                     `json:"kind,omitempty"`
	Purpose            string                     `json:"purpose,omitempty"`
	CacheHit           bool                       `json:"cacheHit"`
	IdentityKey        string                     `json:"identityKey,omitempty"`
	Producer           string                     `json:"producer,omitempty"`
	ProducerVersion    string                     `json:"producerVersion,omitempty"`
	SourcesDigest      string                     `json:"sourcesDigest,omitempty"`
	EditorGenDigest    string                     `json:"editorGenDigest,omitempty"`
	EditorGenRawDigest string                     `json:"editorGenRawDigest,omitempty"`
	EditorStable       string                     `json:"editorStable,omitempty"`
	EditorVolatile     string                     `json:"editorVolatile,omitempty"`
	SourceCount        int                        `json:"sourceCount,omitempty"`
	EditorGenCount     int                        `json:"editorGenFileCount,omitempty"`
	Debug              bool                       `json:"debug,omitempty"`
	Optimize           bool                       `json:"optimize,omitempty"`
	Files              int                        `json:"files"`
	Bytes              int64                      `json:"bytes"`
	ShadowStatus       string                     `json:"shadowStatus,omitempty"`
	ShadowEqual        bool                       `json:"shadowEqual,omitempty"`
	ShadowDiff         int                        `json:"shadowDiff,omitempty"`
	Exit               int                        `json:"exit"`
	ElapsedMS          int64                      `json:"elapsedMs"`
	Warning            string                     `json:"warning,omitempty"`
	Diagnostics        int                        `json:"diagnostics,omitempty"`
	Validation         *contract.ValidationResult `json:"validation,omitempty"`
	IdentityChanged    []string                   `json:"identityChanged,omitempty"`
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

type identitySnapshot struct {
	Key                string `json:"key"`
	SourcesDigest      string `json:"sourcesDigest"`
	EditorGenDigest    string `json:"editorGenDigest"`
	EditorGenRawDigest string `json:"editorGenRawDigest,omitempty"`
	EditorStable       string `json:"editorStable"`
	EditorVolatile     string `json:"editorVolatile"`
	CompilerHash       string `json:"compilerHash"`
	LibrariesHash      string `json:"librariesHash"`
	ProfileHash        string `json:"profileHash"`
	Debug              bool   `json:"debug"`
	Optimize           bool   `json:"optimize"`
}

func identityDiff(cacheRoot string, id contract.BundleIdentity) []string {
	path := filepath.Join(cacheRoot, "last_identity.json")
	cur := identitySnapshot{
		Key: id.Key, SourcesDigest: id.SourcesDigest, EditorGenDigest: id.EditorGenDigest, EditorGenRawDigest: id.EditorGenRawDigest,
		EditorStable: id.EditorStable, EditorVolatile: id.EditorVolatile,
		CompilerHash: id.CompilerHash, LibrariesHash: id.LibrariesHash, ProfileHash: id.ProfileHash,
		Debug: id.Debug, Optimize: id.Optimize,
	}
	var prev identitySnapshot
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &prev)
	}
	var changed []string
	if prev.Key == "" {
		changed = append(changed, "first_seen")
	} else {
		if prev.SourcesDigest != cur.SourcesDigest {
			changed = append(changed, "sources")
		}
		if prev.EditorGenDigest != cur.EditorGenDigest {
			changed = append(changed, "editorGen")
		}
		if prev.EditorGenRawDigest != cur.EditorGenRawDigest {
			changed = append(changed, "editorGenRaw")
		}
		if prev.EditorStable != cur.EditorStable {
			changed = append(changed, "editorStable")
		}
		if prev.EditorVolatile != cur.EditorVolatile {
			changed = append(changed, "editorVolatile")
		}
		if prev.CompilerHash != cur.CompilerHash {
			changed = append(changed, "compiler")
		}
		if prev.LibrariesHash != cur.LibrariesHash {
			changed = append(changed, "libraries")
		}
		if prev.ProfileHash != cur.ProfileHash {
			changed = append(changed, "profile")
		}
		if prev.Debug != cur.Debug {
			changed = append(changed, "debug")
		}
		if prev.Optimize != cur.Optimize {
			changed = append(changed, "optimize")
		}
		if len(changed) == 0 && prev.Key != cur.Key {
			changed = append(changed, "other")
		}
	}
	if b, err := json.Marshal(cur); err == nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, b, 0o644)
	}
	return changed
}
