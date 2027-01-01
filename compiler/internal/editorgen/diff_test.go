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

// Field-diff harness for the headless editorGen generator:
// generates each real project's root + per-package
// snapshots and compares the implemented sections (custom
// enums, components, events, tuples, aliases, ECAD declare
// graphs, resource ERes*/Res, special enums) byte-for-byte
// against the Studio-generated snapshots, plus symbol
// name->ID maps for the deterministic kinds. Resource enum
// IDs and the Res graph ID are per-process random in
// stock, so ERes* entries compare by name set + Items
// (with the normalizations noted below). Still deferred:
// EACState (no sampled project registers animation
// controllers) and package description.ecad sections.
//
// Env-gated like the real-project tests: needs
// CRAFTLAND_PROJECTS_ROOT and a description.ecad
// (CRAFTLAND_ECA_DESCRIPTION or the recon extract path).

func isDeferredLibDecl(kind, name string) bool {
	// EACState sections depend on registered animation
	// controllers; no sampled project registers any, so
	// the path stays unverified by this harness.
	if strings.HasPrefix(name, "EACState") {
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

func enumEntriesByName(doc map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	spaces, _ := doc["FileSpaces"].([]any)
	for _, sp := range spaces {
		space, _ := sp.(map[string]any)
		if space["Path"] != "EditorGenLib.fcc" {
			continue
		}
		sym, _ := space["Symbol"].(map[string]any)
		items, _ := sym["Enums"].([]any)
		for _, it := range items {
			if entry, ok := it.(map[string]any); ok {
				if name, _ := entry["Name"].(string); name != "" {
					out[name] = entry
				}
			}
		}
	}
	return out
}

var spriteAtlasValueRe = regexp.MustCompile(`^[^.]+\.[^/]+/(Sp\d+)$`)

func normalizeResValue(enumName string, v any) string {
	s := fmt.Sprint(v)
	if enumName == "EResSprite" {
		if m := spriteAtlasValueRe.FindStringSubmatch(s); m != nil {
			return "*/" + m[1]
		}
	}
	return s
}

// compareResItems compares ERes* Items by member name; the
// returned count is the number of mismatching members (or
// 1 for a name-set-only comparison failure).
func compareResItems(enumName string, got, want map[string]any) (int, []string) {
	gItems, _ := got["Items"].([]any)
	wItems, _ := want["Items"].([]any)
	namesOnly := enumName == "EResUI" || (strings.HasPrefix(enumName, "EResUI") && enumName != "EResUI")
	if enumName == "EResUI" {
		// Context-less snapshots carry "" (or 0 for a
		// missing file) for every UI.
		allEmpty := true
		for _, wit := range wItems {
			we, _ := wit.(map[string]any)
			if s := fmt.Sprint(we["Value"]); s != "" && s != "0" && s != "<nil>" {
				allEmpty = false
				break
			}
		}
		namesOnly = allEmpty
	}
	gotByName := map[string]any{}
	for _, git := range gItems {
		ge, _ := git.(map[string]any)
		gotByName[fmt.Sprint(ge["Name"])] = ge["Value"]
	}
	diff := 0
	var sample []string
	seen := map[string]bool{}
	for _, wit := range wItems {
		we, _ := wit.(map[string]any)
		name := fmt.Sprint(we["Name"])
		seen[name] = true
		gv, ok := gotByName[name]
		if !ok {
			diff++
			if len(sample) < 3 {
				sample = append(sample, fmt.Sprintf("%s missing item %s", enumName, name))
			}
			continue
		}
		if namesOnly {
			continue
		}
		// Sprite atlas cache can lag the snapshot (packed
		// in session, not yet in Cache/Atlas): when one
		// side is the unpacked plain id, compare names
		// only for that member.
		if enumName == "EResSprite" {
			gAtlas := spriteAtlasValueRe.MatchString(fmt.Sprint(gv))
			wAtlas := spriteAtlasValueRe.MatchString(fmt.Sprint(we["Value"]))
			if gAtlas != wAtlas {
				continue
			}
		}
		g, w := normalizeResValue(enumName, gv), normalizeResValue(enumName, we["Value"])
		if g != w {
			diff++
			if len(sample) < 3 {
				sample = append(sample, fmt.Sprintf("%s %s got=%q want=%q", enumName, name, g, w))
			}
		}
	}
	for name := range gotByName {
		if !seen[name] {
			diff++
			if len(sample) < 3 {
				sample = append(sample, fmt.Sprintf("%s extra item %s", enumName, name))
			}
		}
	}
	return diff, sample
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
					if strings.HasPrefix(name, "ERes") || strings.HasPrefix(name, "EACState") {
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
			// Resource enums (slice 3): IDs are per-process
			// random in stock (negative static / positive
			// key), so compare the name SET plus Items.
			// Normalizations, by evidence:
			//   - EResSprite values: the atlas segment is
			//     editor-cache state (repacks rename it);
			//     compare the SpN suffix only.
			//   - EResUI values: snapshots generated without
			//     an export context hold "" for every UI;
			//     then compare names only.
			//   - EResUI<detail> widget values: assigned by
			//     a session-scoped UniqueIDMapper during
			//     compile; compare names only.
			{
				gotEnums := enumEntriesByName(gotDoc)
				wantEnums := enumEntriesByName(wantDoc)
				diff := 0
				var sample []string
				for name, we := range wantEnums {
					if !strings.HasPrefix(name, "ERes") {
						continue
					}
					ge, ok := gotEnums[name]
					if !ok {
						diff++
						if len(sample) < 3 {
							sample = append(sample, fmt.Sprintf("missing enum %s", name))
						}
						continue
					}
					if d, s := compareResItems(name, ge, we); d > 0 {
						diff += d
						if len(sample) < 3 {
							sample = append(sample, s...)
						}
					}
				}
				for name := range gotEnums {
					if strings.HasPrefix(name, "ERes") {
						if _, ok := wantEnums[name]; !ok {
							diff++
							if len(sample) < 3 {
								sample = append(sample, fmt.Sprintf("extra enum %s", name))
							}
						}
					}
				}
				if diff > 0 {
					t.Errorf("symbol ERes* diffs: %d %v", diff, sample)
				}
			}
			// Tuples: IDs are assigned by the same probing
			// simulation (settings order), asserted like the
			// other kinds.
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
			// compare fully (ID, Props, Funcs). Res compares
			// Props/Funcs exactly; its ID is per-session
			// random in stock (prefix-checked only).
			// Per-package FileSpace graphs stay deferred.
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
						gb, ok := gotGraphs[name]
						if !ok {
							graphDiffs++
							sample = append(sample, "missing Res graph")
							continue
						}
						gid, _ := gb["ID"].(string)
						wid, _ := wb["ID"].(string)
						if !strings.HasPrefix(gid, "EDITOR_GEN_RESOURCE_REGISTERATION_ID") ||
							!strings.HasPrefix(wid, "EDITOR_GEN_RESOURCE_REGISTERATION_ID") {
							graphDiffs++
							sample = append(sample, fmt.Sprintf("Res graph ID prefix got=%q want=%q", gid, wid))
						}
						if fmt.Sprint(gb["Props"]) != fmt.Sprint(wb["Props"]) || fmt.Sprint(gb["Funcs"]) != fmt.Sprint(wb["Funcs"]) {
							graphDiffs++
							if len(sample) < 3 {
								sample = append(sample, fmt.Sprintf("Res props/funcs diff got=%v want=%v", gb, wb))
							}
						}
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
				t.Logf("symbol tuples exact=%d graphs checked=%d (incl. Res)", len(gotKinds["Tuples"]), gi)
			}
			// Per-package files (slice 4): lib text blocks
			// and FileSpace symbols compare fully (package
			// specials share the root named IDs).
			{
				for _, wsp := range fileSpaces(wantDoc) {
					path, _ := wsp["Path"].(string)
					if path == "EditorGenLib.fcc" {
						continue
					}
					wantLib, err := os.ReadFile(filepath.Join(egDir, path))
					if err != nil {
						t.Errorf("package lib %s: %v", path, err)
						continue
					}
					gotLib, ok := res.Files[path]
					if !ok {
						t.Errorf("missing package file %s", path)
						continue
					}
					wb := blocksByKey(parseLibBlocks(string(wantLib)))
					gb := blocksByKey(parseLibBlocks(gotLib))
					pkgDiffs := 0
					var psample []string
					for key, wblk := range wb {
						if isDeferredLibDecl(wblk.kind, wblk.name) {
							continue
						}
						gblk, ok := gb[key]
						if !ok || gblk.text != wblk.text {
							pkgDiffs++
							if len(psample) < 3 {
								psample = append(psample, fmt.Sprintf("%s got=%q want=%q", key, gblk.text, wblk.text))
							}
						}
					}
					for key := range gb {
						if _, ok := wb[key]; !ok {
							pkgDiffs++
							if len(psample) < 3 {
								psample = append(psample, fmt.Sprintf("extra %s", key))
							}
						}
					}
					if pkgDiffs > 0 {
						t.Errorf("package %s lib diffs: %d %v", path, pkgDiffs, psample)
					}
					// Symbol FileSpace compare (whole-entry).
					gsp := findFileSpace(gotDoc, path)
					if gsp == nil {
						t.Errorf("missing FileSpace %s", path)
						continue
					}
					wsym, _ := wsp["Symbol"].(map[string]any)
					gsym, _ := gsp["Symbol"].(map[string]any)
					for _, kind := range []string{"Components", "Events", "Graphs", "Enums", "Tuples"} {
						if fmt.Sprint(gsym[kind]) != fmt.Sprint(wsym[kind]) {
							t.Errorf("package %s symbol %s diff:\ngot=%v\nwant=%v", path, kind, gsym[kind], wsym[kind])
						}
					}
				}
				// No unexpected package files.
				known := map[string]bool{}
				for _, wsp := range fileSpaces(wantDoc) {
					known[wsp["Path"].(string)] = true
				}
				for name := range res.Files {
					if !known[name] {
						t.Errorf("extra package file %s", name)
					}
				}
			}
		})
	}
}

func fileSpaces(doc map[string]any) []map[string]any {
	var out []map[string]any
	spaces, _ := doc["FileSpaces"].([]any)
	for _, sp := range spaces {
		if space, ok := sp.(map[string]any); ok {
			out = append(out, space)
		}
	}
	return out
}

func findFileSpace(doc map[string]any, path string) map[string]any {
	for _, sp := range fileSpaces(doc) {
		if sp["Path"] == path {
			return sp
		}
	}
	return nil
}
