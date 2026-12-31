package crafttool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Patchmods sync (Phase 11.6): Go port of the v1 loader sync
// (asar/v1/src/loader/sync.ts). The installer path must not depend
// on a built asar/v1 dist, so crafttool — the single install-path
// owner — now owns syncing the _patchmods runtime layout
// (manifest.json + modules/*.js) with the same semantics: dry-run
// by default, explicit --allow-live for live Studio installs,
// unknown destination files preserved, nothing ever deleted, and
// SHA-256 verification of every copied file.

type patchmodManifest struct {
	version      int64
	stockPackage *string
	moduleFiles  []string // normalized modules/<name>.js, manifest order
	listedNames  []string // sorted unique basenames
}

func cmdPatchmods(root string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, `usage: crafttool patchmods sync --source <runtime-dir> --dest <_patchmods-dir> [--apply] [--allow-live] [--live-install <studio-dir>]

Syncs manifest.json + modules/*.js from the runtime layout to the
_patchmods destination (dry-run unless --apply). Refuses live
Studio destinations unless --allow-live is given.
`)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "sync" {
		fmt.Fprintf(stderr, "patchmods: unknown command %q\n", args[0])
		return 2
	}
	return cmdPatchmodsSync(root, args[1:], stdout, stderr)
}

func cmdPatchmodsSync(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("patchmods sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("source", "", "runtime layout root holding manifest.json + modules/ (default asar/v2/runtime)")
	dest := fs.String("dest", "", "_patchmods destination directory (required)")
	liveInstall := fs.String("live-install", "", "live Studio install dir for the guard (default: auto-detected)")
	allowLive := fs.Bool("allow-live", false, "allow writing inside the live Studio install")
	apply := fs.Bool("apply", false, "write files (default is dry-run)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "patchmods sync: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	if *dest == "" {
		fmt.Fprintln(stderr, "patchmods sync: --dest is required")
		return 2
	}
	src := *source
	if src == "" {
		src = filepath.Join(root, "asar", "v2", "runtime")
	}
	live := *liveInstall
	if live == "" {
		live = detectStudioInstall()
	}
	code, err := syncPatchmods(src, *dest, live, *allowLive, *apply, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "patchmods sync: %v\n", err)
		return code
	}
	return code
}

// detectStudioInstall returns the first existing standard Studio
// install dir, or "" when none is found (guard then never fires).
func detectStudioInstall() string {
	if v := os.Getenv("CRAFTLAND_STUDIO_DIR"); v != "" {
		if st, err := os.Stat(v); err == nil && st.IsDir() {
			return v
		}
	}
	candidates := []string{}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		candidates = append(candidates, filepath.Join(v, "Programs", "Craftland Studio"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(env); v != "" {
			candidates = append(candidates, filepath.Join(v, "Craftland Studio"))
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

func isInsidePath(path, parent string) bool {
	if parent == "" {
		return false
	}
	target, err1 := filepath.Abs(path)
	root, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func parsePatchmodManifest(data []byte, source string) (*patchmodManifest, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", source, err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: manifest top level must be an object", source)
	}
	var errs []string
	m := &patchmodManifest{}
	if v, present := obj["version"]; present {
		if num, ok := v.(json.Number); ok {
			if iv, err := num.Int64(); err == nil && iv >= 1 {
				m.version = iv
				goto versionOK
			}
		}
	}
	errs = append(errs, "manifest 'version' must be an integer >= 1")
versionOK:
	if v, present := obj["stockPackage"]; present {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			m.stockPackage = &s
		} else {
			errs = append(errs, "manifest 'stockPackage' must be a non-empty string when present")
		}
	}
	modsRaw, ok := obj["modules"].([]any)
	if !ok {
		errs = append(errs, "manifest 'modules' must be a list")
		return nil, fmt.Errorf("%s:\n  %s", source, strings.Join(errs, "\n  "))
	}
	seenIDs := map[string]bool{}
	listedSet := map[string]bool{}
	contexts := map[string]bool{"main": true, "renderer": true}
	for i, mv := range modsRaw {
		where := fmt.Sprintf("modules[%d]", i)
		mod, ok := mv.(map[string]any)
		if !ok {
			errs = append(errs, where+": must be an object")
			continue
		}
		var idStr string
		if v, present := mod["id"]; present {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				idStr = s
			} else {
				errs = append(errs, where+": 'id' must be a non-empty string when present")
			}
		}
		var fileStr string
		if v, present := mod["file"]; present {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				fileStr = strings.ReplaceAll(s, "\\", "/")
				if !strings.HasPrefix(fileStr, "modules/") || strings.Contains(fileStr, "..") || !strings.HasSuffix(fileStr, ".js") {
					errs = append(errs, fmt.Sprintf("%s: 'file' must be modules/<name>.js (got %q)", where, s))
				}
			} else {
				errs = append(errs, where+": missing or empty 'file'")
			}
		} else {
			errs = append(errs, where+": missing or empty 'file'")
		}
		if cv, present := mod["contexts"]; present {
			ctxs, ok := cv.([]any)
			if !ok || len(ctxs) == 0 {
				errs = append(errs, where+": 'contexts' must be a non-empty list")
			} else {
				for _, c := range ctxs {
					s, ok := c.(string)
					if !ok || !contexts[s] {
						errs = append(errs, fmt.Sprintf("%s: unknown context %v", where, c))
					}
				}
			}
		} else {
			errs = append(errs, where+": 'contexts' must be a non-empty list")
		}
		if v, present := mod["options"]; present {
			if _, ok := v.(map[string]any); !ok {
				errs = append(errs, where+": 'options' must be an object when present")
			}
		}
		key := idStr
		if key == "" {
			key = fileStr
		}
		if key != "" {
			if seenIDs[key] {
				errs = append(errs, fmt.Sprintf("%s: duplicate module id %q", where, key))
			}
			seenIDs[key] = true
		}
		if fileStr != "" && !strings.Contains(fileStr, "..") {
			m.moduleFiles = append(m.moduleFiles, fileStr)
			parts := strings.Split(fileStr, "/")
			listedSet[parts[len(parts)-1]] = true
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s:\n  %s", source, strings.Join(errs, "\n  "))
	}
	for name := range listedSet {
		m.listedNames = append(m.listedNames, name)
	}
	sort.Strings(m.listedNames)
	return m, nil
}

type patchmodPlanEntry struct {
	rel, action string
	data        []byte
	sha         string
}

func syncPatchmods(sourceRoot, destRoot, liveInstall string, allowLive, apply bool, out io.Writer) (int, error) {
	srcAbs, err := filepath.Abs(sourceRoot)
	if err != nil {
		return 2, err
	}
	dstAbs, err := filepath.Abs(destRoot)
	if err != nil {
		return 2, err
	}
	liveAbs := ""
	if liveInstall != "" {
		if liveAbs, err = filepath.Abs(liveInstall); err != nil {
			return 2, err
		}
	}
	if isInsidePath(dstAbs, liveAbs) && !allowLive {
		return 2, fmt.Errorf("refusing destination inside the live Craftland Studio install: %s (pass --allow-live only for an explicit parent-approved live sync; the default is a staging/throwaway dest such as staging/_patchmods)", dstAbs)
	}
	manifestSrc := filepath.Join(srcAbs, "manifest.json")
	manifestData, err := os.ReadFile(manifestSrc)
	if err != nil {
		return 2, fmt.Errorf("source manifest not found: %s: %w", manifestSrc, err)
	}
	manifest, err := parsePatchmodManifest(manifestData, manifestSrc)
	if err != nil {
		return 2, fmt.Errorf("source manifest unparseable (%s): %w", manifestSrc, err)
	}
	modulesDir := filepath.Join(srcAbs, "modules")
	if st, err := os.Stat(modulesDir); err != nil || !st.IsDir() {
		return 2, fmt.Errorf("source modules dir not found: %s", modulesDir)
	}
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return 2, err
	}
	var jsNames []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".js") {
			jsNames = append(jsNames, e.Name())
		}
	}
	sort.Strings(jsNames)
	jsSet := map[string]bool{}
	for _, n := range jsNames {
		jsSet[n] = true
	}
	for _, file := range manifest.moduleFiles {
		name := file[strings.LastIndex(file, "/")+1:]
		if "modules/"+name != file || !jsSet[name] {
			return 2, fmt.Errorf("manifest module file %q has no matching modules/%s in source", file, name)
		}
	}
	listedSet := map[string]bool{}
	for _, n := range manifest.listedNames {
		listedSet[n] = true
	}
	var orphans []string
	for _, n := range jsNames {
		if !listedSet[n] {
			orphans = append(orphans, n)
		}
	}
	if len(orphans) > 0 {
		fmt.Fprintf(out, "NOTE: modules/*.js not listed in manifest (will still sync, loader will ignore them): %s\n", strings.Join(orphans, ", "))
	}
	if dstAbs == srcAbs {
		return 2, fmt.Errorf("refusing --dest equal to the source layout root: %s", dstAbs)
	}
	managedRel := []string{"manifest.json"}
	for _, n := range jsNames {
		managedRel = append(managedRel, "modules/"+n)
	}
	var plan []patchmodPlanEntry
	for _, rel := range managedRel {
		src := filepath.Join(srcAbs, filepath.FromSlash(rel))
		data, err := os.ReadFile(src)
		if err != nil {
			return 2, fmt.Errorf("managed source file missing: %s: %w", src, err)
		}
		sha := sha256Hex(data)
		dst := filepath.Join(dstAbs, filepath.FromSlash(rel))
		action := "create"
		if existing, err := os.ReadFile(dst); err == nil {
			if sha256Hex(existing) == sha {
				action = "unchanged"
			} else {
				action = "overwrite"
			}
		} else if _, statErr := os.Stat(dst); statErr == nil {
			action = "overwrite"
		}
		plan = append(plan, patchmodPlanEntry{rel: rel, action: action, data: data, sha: sha})
	}
	stockPkg := "(none)"
	if manifest.stockPackage != nil {
		stockPkg = *manifest.stockPackage
	}
	fmt.Fprintln(out, "sync_patchmods plan")
	fmt.Fprintf(out, "  source:      %s (manifest version=%d stockPackage=%s modules=%s)\n", srcAbs, manifest.version, stockPkg, strings.Join(manifest.listedNames, ", "))
	fmt.Fprintf(out, "  destination: %s\n", dstAbs)
	liveSuffix := ""
	if isInsidePath(dstAbs, liveAbs) {
		liveSuffix = "  <-- destination IS inside live install (--allow-live given)"
	}
	fmt.Fprintf(out, "  live install dir: %s%s\n", liveAbs, liveSuffix)
	if apply {
		fmt.Fprintln(out, "  mode: APPLY (will write)")
	} else {
		fmt.Fprintln(out, "  mode: DRY-RUN (no writes; pass --apply to write)")
	}
	for _, e := range plan {
		fmt.Fprintf(out, "  %-28s -> %-28s %8d bytes sha256=%s... %s\n", e.rel, e.rel, len(e.data), e.sha[:16], strings.ToUpper(e.action))
	}
	managedSet := map[string]bool{}
	for _, rel := range managedRel {
		managedSet[rel] = true
	}
	var preserved, staleManaged []string
	if st, err := os.Stat(dstAbs); err == nil && st.IsDir() {
		_ = filepath.WalkDir(dstAbs, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, relErr := filepath.Rel(dstAbs, p)
			if relErr != nil {
				return nil
			}
			posix := filepath.ToSlash(rel)
			if managedSet[posix] {
				return nil
			}
			if strings.HasPrefix(posix, "modules/") && strings.HasSuffix(posix, ".js") {
				staleManaged = append(staleManaged, posix)
			} else {
				preserved = append(preserved, posix)
			}
			return nil
		})
	}
	sort.Strings(preserved)
	sort.Strings(staleManaged)
	for _, rel := range preserved {
		fmt.Fprintf(out, "  PRESERVE (unknown file, untouched): %s\n", rel)
	}
	for _, rel := range staleManaged {
		fmt.Fprintf(out, "  PRESERVE (modules/*.js not in source/manifest, untouched): %s\n", rel)
	}
	if !apply {
		fmt.Fprintln(out, "DRY-RUN: no files written. Re-run with --apply to copy + SHA256-verify.")
		return 0, nil
	}
	for _, e := range plan {
		if e.action == "unchanged" {
			continue
		}
		dst := filepath.Join(dstAbs, filepath.FromSlash(e.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return 1, err
		}
		if err := os.WriteFile(dst, e.data, 0o644); err != nil {
			return 1, err
		}
	}
	var failures []string
	for _, e := range plan {
		dst := filepath.Join(dstAbs, filepath.FromSlash(e.rel))
		got, err := os.ReadFile(dst)
		if err != nil {
			fmt.Fprintf(out, "  VERIFY FAIL %s sha256=missing\n", e.rel)
			failures = append(failures, e.rel+": missing after copy")
			continue
		}
		gotSHA := sha256Hex(got)
		ok := gotSHA == e.sha
		mark := "OK  "
		if !ok {
			mark = "FAIL"
			failures = append(failures, fmt.Sprintf("%s: sha256 mismatch source=%s dest=%s", e.rel, e.sha, gotSHA))
		}
		fmt.Fprintf(out, "  VERIFY %s %s sha256=%s\n", mark, e.rel, gotSHA)
	}
	if len(failures) > 0 {
		fmt.Fprintln(out, "SYNC FAILED (hash verification):")
		for _, f := range failures {
			fmt.Fprintf(out, "  - %s\n", f)
		}
		return 1, errors.New("sync hash verification failed")
	}
	fmt.Fprintf(out, "SYNC OK: %d file(s) in %s hash-verified against %s (nothing deleted)\n", len(plan), dstAbs, srcAbs)
	return 0, nil
}
