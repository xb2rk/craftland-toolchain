package editorgen_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/editorgen"
	"craftland/compiler/internal/source"
)

// Field-diff harness for the headless editorGen generator
// (slice 1): generates each real project's root snapshot
// and compares the implemented sections (custom enums,
// components, events, tuples, aliases) byte-for-byte
// against the Studio-generated snapshot, plus symbol
// name->ID maps for those kinds. Deferred sections
// (ECAD declare graphs, resource ERes*/Res, special enums,
// per-package files) are counted and reported, not asserted.
//
// Env-gated like the real-project tests: needs
// CRAFTLAND_PROJECTS_ROOT and a description.ecad
// (CRAFTLAND_ECA_DESCRIPTION or the recon extract path).

var specialEnumNames = map[string]bool{
	"ECustomShop": true, "EPhase": true, "ETag": true,
	"EPhysicalLayer": true, "EVisibilityLayer": true, "EDataTable": true,
	"Economy.MoneyType": true,
}

func isDeferredLibDecl(kind, name string) bool {
	if kind == "graph" && name == "Res" {
		return true
	}
	if strings.HasPrefix(name, "ERes") || strings.HasPrefix(name, "EACState") {
		return true
	}
	if specialEnumNames[name] {
		return true
	}
	return false
}

type libBlock struct {
	kind string
	name string
	text string
}

var declStartRe = regexp.MustCompile(`^(?:declare\s+)?(?:partial\s+)?(component|enum|tuple|alias|event|graph)\s+([A-Za-z0-9_.]+)`)

func parseLibBlocks(text string) []libBlock {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	var blocks []libBlock
	for i := 0; i < len(lines); i++ {
		m := declStartRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		kind, name := m[1], m[2]
		start := i
		// Pull in preceding comment/decorator lines.
		for start > 0 {
			prev := lines[start-1]
			if strings.HasPrefix(prev, "//") || strings.HasPrefix(prev, "[") {
				start--
				continue
			}
			break
		}
		var end int
		if kind == "event" || kind == "alias" {
			end = i
		} else {
			end = i
			for end < len(lines) && lines[end] != "}" {
				end++
			}
			if end >= len(lines) {
				end = len(lines) - 1
			}
		}
		blocks = append(blocks, libBlock{kind: kind, name: name, text: strings.Join(lines[start:end+1], "\n")})
		i = end
	}
	return blocks
}

func blocksByKey(blocks []libBlock) map[string]libBlock {
	out := map[string]libBlock{}
	for _, b := range blocks {
		out[b.kind+":"+b.name] = b
	}
	return out
}

func descriptionPath(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("CRAFTLAND_ECA_DESCRIPTION"); v != "" {
		return v
	}
	if v := os.Getenv("CRAFTLAND_STOCK_RELEASE"); v != "" {
		p := filepath.Join(v, "ECA", "description.ecad")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
		p := filepath.Join(lad, "Temp", "opencode", "editor-recon", "stock", "ECA", "description.ecad")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no description.ecad: set CRAFTLAND_ECA_DESCRIPTION")
	return ""
}

func collectProjectFcc(assetsDir string) ([]source.File, error) {
	var files []source.File
	err := filepath.WalkDir(assetsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".fcc") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(assetsDir), path)
		if err != nil {
			return err
		}
		files = append(files, source.File{Path: filepath.ToSlash(rel), Bytes: data})
		return nil
	})
	return files, err
}

func graphEntries(doc map[string]any) []map[string]any {
	var out []map[string]any
	spaces, _ := doc["FileSpaces"].([]any)
	for _, sp := range spaces {
		space, _ := sp.(map[string]any)
		sym, _ := space["Symbol"].(map[string]any)
		items, _ := sym["Graphs"].([]any)
		for _, it := range items {
			if entry, ok := it.(map[string]any); ok {
				out = append(out, entry)
			}
		}
	}
	return out
}

// rootGraphEntries returns Graphs from the EditorGenLib.fcc
// FileSpace only (per-package FileSpaces are deferred).
func rootGraphEntries(doc map[string]any) []map[string]any {
	var out []map[string]any
	spaces, _ := doc["FileSpaces"].([]any)
	for _, sp := range spaces {
		space, _ := sp.(map[string]any)
		if space["Path"] != "EditorGenLib.fcc" {
			continue
		}
		sym, _ := space["Symbol"].(map[string]any)
		items, _ := sym["Graphs"].([]any)
		for _, it := range items {
			if entry, ok := it.(map[string]any); ok {
				out = append(out, entry)
			}
		}
	}
	return out
}

func findGraphIn(entries []map[string]any, name string) (map[string]any, bool) {
	for _, e := range entries {
		if e["Name"] == name {
			return e, true
		}
	}
	return nil, false
}

func symbolMaps(doc map[string]any) (map[string]map[string]int64, map[string]any) {
	byKind := map[string]map[string]int64{}
	var ns map[string]any
	if v, ok := doc["NameSpace"].(map[string]any); ok {
		ns = v
	}
	spaces, _ := doc["FileSpaces"].([]any)
	for _, sp := range spaces {
		space, _ := sp.(map[string]any)
		sym, _ := space["Symbol"].(map[string]any)
		for kind, key := range map[string]string{
			"Components": "Components", "Enums": "Enums", "Events": "Events", "Tuples": "Tuples", "Graphs": "Graphs",
		} {
			m := byKind[kind]
			if m == nil {
				m = map[string]int64{}
				byKind[kind] = m
			}
			items, _ := sym[key].([]any)
			for _, it := range items {
				entry, _ := it.(map[string]any)
				name, _ := entry["Name"].(string)
				idf, _ := entry["ID"].(float64)
				m[name] = int64(idf)
			}
		}
	}
	return byKind, ns
}

func TestEditorgenFieldDiff(t *testing.T) {
	root := os.Getenv("CRAFTLAND_PROJECTS_ROOT")
	if root == "" {
		t.Skip("CRAFTLAND_PROJECTS_ROOT unset")
	}
	descPath := descriptionPath(t)
	projects := []struct{ key, dir string }{
		{"pvz", "PlantsVsZombiesFCC"},
		{"digapet", "DigAPet"},
		{"fishit", "fish-it"},
		{"lethalrun", "LethalRun"},
		{"plantsvspet", "plantsvspet"},
		{"stealanegg", "Steal-An-Egg"},
	}
	// StealAPet resolves to the newest *-build snapshot.
	if matched, _ := filepath.Glob(filepath.Join(root, "StealAPet*-build")); len(matched) > 0 {
		sort.Strings(matched)
		projects = append(projects, struct{ key, dir string }{"stealapet", filepath.Base(matched[len(matched)-1])})
	}
	for _, proj := range projects {
		t.Run(proj.key, func(t *testing.T) {
			projectRoot := filepath.Join(root, proj.dir)
			egDir := filepath.Join(projectRoot, "Temp", "UGCLanguage", "editorGen")
			if _, err := os.Stat(filepath.Join(egDir, "EditorGenSymbol.json")); err != nil {
				t.Skipf("snapshot unavailable: %v", err)
			}
			files, err := collectProjectFcc(filepath.Join(projectRoot, "Assets"))
			if err != nil {
				t.Fatal(err)
			}
			res, err := editorgen.Generate(editorgen.Options{
				ProjectRoot: projectRoot,
				Description: descPath,
				Files:       files,
			})
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			wantLibBytes, err := os.ReadFile(filepath.Join(egDir, "EditorGenLib.fcc"))
			if err != nil {
				t.Fatal(err)
			}
			wantBlocks := blocksByKey(parseLibBlocks(string(wantLibBytes)))
			gotBlocks := blocksByKey(parseLibBlocks(res.HeaderFile))
			deferred, mismatched := 0, 0
			var firstDiffs []string
			for key, wb := range wantBlocks {
				if isDeferredLibDecl(wb.kind, wb.name) {
					deferred++
					continue
				}
				gb, ok := gotBlocks[key]
				if !ok {
					mismatched++
					if len(firstDiffs) < 4 {
						firstDiffs = append(firstDiffs, fmt.Sprintf("missing %s", key))
					}
					continue
				}
				if gb.text != wb.text {
					mismatched++
					if len(firstDiffs) < 4 {
						firstDiffs = append(firstDiffs, fmt.Sprintf("text diff %s\n--- generated ---\n%s\n--- snapshot ---\n%s", key, gb.text, wb.text))
					}
				}
			}
			for key := range gotBlocks {
				parts := strings.SplitN(key, ":", 2)
				if !isDeferredLibDecl(parts[0], parts[1]) {
					if _, ok := wantBlocks[key]; !ok {
						mismatched++
						if len(firstDiffs) < 4 {
							firstDiffs = append(firstDiffs, fmt.Sprintf("extra %s", key))
						}
					}
				}
			}
			if mismatched > 0 {
				t.Errorf("lib section diffs: %d (deferred=%d)\n%s", mismatched, deferred, strings.Join(firstDiffs, "\n"))
			} else {
				t.Logf("lib implemented sections exact (deferred=%d decls)", deferred)
			}

			// Symbol maps for implemented kinds.
			var gotDoc, wantDoc map[string]any
			if err := json.Unmarshal([]byte(res.SymbolJSON), &gotDoc); err != nil {
				t.Fatalf("generated symbol json: %v", err)
			}
			wantBytes, err := os.ReadFile(filepath.Join(egDir, "EditorGenSymbol.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(wantBytes, &wantDoc); err != nil {
				t.Fatal(err)
			}
			gotKinds, gotNS := symbolMaps(gotDoc)
			wantKinds, wantNS := symbolMaps(wantDoc)
			t.Logf("namespace got=%v want=%v", gotNS, wantNS)
			for _, kind := range []string{"Components", "Enums", "Events"} {
				gm, wm := gotKinds[kind], wantKinds[kind]
				diff := 0
				var sample []string
				for name, wid := range wm {
					if strings.HasPrefix(name, "ERes") || strings.HasPrefix(name, "EACState") || specialEnumNames[name] {
						continue
					}
					if gm[name] != wid {
						diff++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("%s got=%d want=%d", name, gm[name], wid))
						}
					}
				}
				for name := range gm {
					if _, ok := wm[name]; !ok {
						diff++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("extra %s", name))
						}
					}
				}
				if diff > 0 {
					t.Errorf("symbol %s diffs: %d %v", kind, diff, sample)
				}
			}
			// Tuples: IDs are assigned by the same probing
			// simulation (settings order), asserted like the
			// other kinds. Graphs remain deferred (slice 2/3).
			{
				gm, wm := gotKinds["Tuples"], wantKinds["Tuples"]
				diff := 0
				var sample []string
				for name, wid := range wm {
					if gm[name] != wid {
						diff++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("%s got=%d want=%d", name, gm[name], wid))
						}
					}
				}
				for name := range gm {
					if _, ok := wm[name]; !ok {
						diff++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("extra %s", name))
						}
					}
				}
				if diff > 0 {
					t.Errorf("symbol Tuples diffs: %d %v", diff, sample)
				}
			}
			// Namespace: Name + UIDSeed must reproduce exactly
			// (ID is 0 on every sampled project).
			if fmt.Sprint(gotNS) != fmt.Sprint(wantNS) {
				t.Errorf("namespace mismatch: got=%v want=%v", gotNS, wantNS)
			}
			// Graphs: ECAD entries in the root FileSpace
			// compare fully (ID, Props, Funcs); Res and
			// per-package FileSpace graphs stay deferred.
			{
				gi := 0
				graphDiffs := 0
				var sample []string
				gotGraphs := map[string]map[string]any{}
				for _, gb := range rootGraphEntries(gotDoc) {
					gotGraphs[gb["Name"].(string)] = gb
				}
				for _, wb := range rootGraphEntries(wantDoc) {
					gi++
					name := wb["Name"].(string)
					if name == "Res" {
						continue
					}
					gb, ok := gotGraphs[name]
					if !ok || fmt.Sprint(gb) != fmt.Sprint(wb) {
						graphDiffs++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("%s got=%v want=%v", name, gb, wb))
						}
					}
				}
				for name := range gotGraphs {
					if _, checked := findGraphIn(rootGraphEntries(wantDoc), name); !checked {
						graphDiffs++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("extra graph %s", name))
						}
					}
				}
				if graphDiffs > 0 {
					t.Errorf("symbol Graphs diffs: %d %v", graphDiffs, sample)
				}
				t.Logf("symbol tuples exact=%d graphs checked=%d (Res deferred)", len(gotKinds["Tuples"]), gi)
			}
		})
	}
}
