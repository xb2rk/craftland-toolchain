package editorgen

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

//go:embed assets/description.ecad
var embeddedDescriptionECAD []byte

//go:embed assets/WorkshopAudio.csv
var embeddedWorkshopAudioCSV []byte

//go:embed assets/fe_loc-en.json
var embeddedFeLocEN []byte

//go:embed assets/ff-en.json
var embeddedFfEN []byte

// Embedded stock assets (see assets/README.md for
// provenance and pinned hashes): the ECA description and
// the Config subsets (library-sound csv, en loc tables)
// the generator needs when no Studio install / asar
// extract is available. Explicit Options paths always win
// over these copies; derivation from an explicit
// description path wins next; embedded is the fallback.

func embeddedDescription() (*Description, error) {
	return parseDescription(string(embeddedDescriptionECAD))
}

func parseSoundCSV(r io.Reader) map[string]string {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil || len(rows) == 0 {
		return nil
	}
	ki, ri := -1, -1
	for i, h := range rows[0] {
		if h == "SoundKey" {
			ki = i
		}
		if h == "ResourceId" {
			ri = i
		}
	}
	if ki < 0 || ri < 0 {
		return nil
	}
	out := map[string]string{}
	for _, row := range rows[1:] {
		if ki < len(row) && ri < len(row) && row[ki] != "" {
			out[row[ki]] = row[ri]
		}
	}
	return out
}

func mergeLocJSON(out map[string]string, data []byte) {
	var m map[string]string
	if json.Unmarshal(data, &m) == nil {
		for k, v := range m {
			out[k] = v
		}
	}
}

// resolveLocMaps: disk Config (derived from an explicit
// description path) when present, else the embedded en
// tables.
func resolveLocMaps(opts Options) map[string]string {
	if cfgDir := stockConfigDir(opts); cfgDir != "" {
		if m := loadLocMaps(cfgDir); len(m) > 0 {
			return m
		}
	}
	out := map[string]string{}
	mergeLocJSON(out, embeddedFeLocEN)
	mergeLocJSON(out, embeddedFfEN)
	return out
}

// resolveSoundMap: disk csv when readable, else embedded.
func (rg *resourceGen) resolveSoundMap() map[string]string {
	if cfgDir := stockConfigDir(rg.opts); cfgDir != "" {
		if f, err := os.Open(filepath.Join(cfgDir, "csv", "sound", "WorkshopAudio.csv")); err == nil {
			defer f.Close()
			if m := parseSoundCSV(f); m != nil {
				return m
			}
		}
	}
	return parseSoundCSV(bytes.NewReader(embeddedWorkshopAudioCSV))
}
