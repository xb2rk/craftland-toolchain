package crafttool

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Machine-state diagnostics for doctor: the references check
// verifies pinned paths, but the install state a user cares
// about ("is OUR compiler in the slot right now, is the
// stock backup intact, has Studio drifted from the pinned
// FE, is the cache about to evict?") needs its own section.
// Warnings here do not fail doctor; drift (tampered backup,
// pin mismatch on a present file, embedded-asset mismatch)
// does, matching checkReferences semantics.

// cacheQuotaBytes mirrors compiler blobstore.DefaultPolicy's
// 1 GiB budget (tools is stdlib-only and cannot import the
// compiler module; keep the two in step deliberately).
const cacheQuotaBytes int64 = 1 << 30

const cacheMaxAgeDays = 14

// studioInstallRoots lists candidate Studio install roots in
// preference order (per-user, then Program Files).
func studioInstallRoots() []string {
	var roots []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		roots = append(roots, filepath.Join(local, "Programs", "Craftland Studio"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			roots = append(roots, filepath.Join(root, "Craftland Studio"))
		}
	}
	return roots
}

// resolveStudioDir picks the Studio install root:
// $CRAFTLAND_STUDIO_DIR verbatim, else the first existing
// candidate root, else the first candidate (may not exist).
func resolveStudioDir() string {
	if studio := os.Getenv("CRAFTLAND_STUDIO_DIR"); studio != "" {
		return studio
	}
	roots := studioInstallRoots()
	for _, r := range roots {
		if st, err := os.Stat(r); err == nil && st.IsDir() {
			return r
		}
	}
	if len(roots) > 0 {
		return roots[0]
	}
	return ""
}

// stockPinFromIndex returns the pinned stock fccompile
// SHA-256 from docs/REFERENCE-INDEX.json (compiler.release),
// preferring the .real.exe backup entry.
func stockPinFromIndex(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "docs", "REFERENCE-INDEX.json"))
	if err != nil {
		return "", err
	}
	var idx referenceIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return "", err
	}
	var fallback string
	for _, ref := range idx.References {
		if ref.ID != "compiler.release" {
			continue
		}
		for _, f := range ref.Files {
			if f.SHA256 == "" {
				continue
			}
			if f.Name == "fccompile.real.exe" {
				return strings.ToLower(f.SHA256), nil
			}
			if f.Name == "fccompile.exe" {
				fallback = strings.ToLower(f.SHA256)
			}
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("no fccompile pin in REFERENCE-INDEX compiler.release")
}

// hashIfExists hashes path, returning "" (and nil error) when
// the file does not exist.
func hashIfExists(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return hashFile(path)
}

// classifySlot reports each managed slot binary's occupant
// state. stockPin is the pinned stock SHA-256 (lowercase,
// may be ""). Returns true on drift (unverified occupant
// with no verified backup, or a tampered backup).
func classifySlot(slotDir, stockPin string, stdout io.Writer) bool {
	if st, err := os.Stat(slotDir); err != nil || !st.IsDir() {
		fmt.Fprintf(stdout, "[skip]    slot: %s not found (Craftland Studio not installed?)\n", slotDir)
		return false
	}
	drift := false
	anyPresent := false
	for _, name := range slotNames {
		slotPath := filepath.Join(slotDir, name)
		backupPath := filepath.Join(slotDir, slotBackupName(name))
		backupHash, _ := hashIfExists(backupPath)
		backupOK := stockPin != "" && backupHash != "" && strings.EqualFold(backupHash, stockPin)
		if backupHash != "" && stockPin != "" && !backupOK {
			fmt.Fprintf(stdout, "[drift]   slot:%s sha256=%s (stock backup tampered; want pin %s)\n", slotBackupName(name), backupHash, stockPin)
			drift = true
		}
		sum, err := hashIfExists(slotPath)
		switch {
		case err != nil:
			fmt.Fprintf(stdout, "[warn]    slot:%s unreadable: %v\n", name, err)
		case sum == "":
			if backupOK {
				fmt.Fprintf(stdout, "[warn]    slot:%s missing; verified stock backup present — run: crafttool install --build (ours) or crafttool uninstall (restore stock)\n", name)
			} else {
				fmt.Fprintf(stdout, "[warn]    slot:%s missing (not installed)\n", name)
			}
		case stockPin != "" && strings.EqualFold(sum, stockPin):
			anyPresent = true
			fmt.Fprintf(stdout, "[ok]      slot:%s stock (pin match)\n", name)
		case backupOK:
			anyPresent = true
			fmt.Fprintf(stdout, "[warn]    slot:%s alternate occupant sha256=%s (stock backup verified; ours installed)\n", name, sum)
		default:
			anyPresent = true
			fmt.Fprintf(stdout, "[drift]   slot:%s unverified occupant sha256=%s (no verified stock backup)\n", name, sum)
			drift = true
		}
	}
	// Legacy single-name backup from the retired
	// install-compiler.ps1 slot path: crafttool uninstall
	// does not restore it, so surface it instead of hiding.
	if legacy := filepath.Join(slotDir, "fccompile.stock.exe"); fileExists(legacy) {
		fmt.Fprintf(stdout, "[warn]    slot:fccompile.stock.exe legacy backup present (restore manually: copy it over fccompile.exe)\n")
	}
	cfgPath := filepath.Join(slotDir, "fcwrap.json")
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var cfg struct {
			Mode             string `json:"mode"`
			DangerousEnabled bool   `json:"dangerousEnabled"`
		}
		if json.Unmarshal(raw, &cfg) == nil {
			fmt.Fprintf(stdout, "[ok]      slot:fcwrap.json mode=%s dangerousEnabled=%v\n", cfg.Mode, cfg.DangerousEnabled)
			if cfg.DangerousEnabled {
				fmt.Fprintf(stdout, "[warn]    slot:fcwrap.json dangerous mode enabled (Studio Build/Publish route to our emitter)\n")
			}
		} else {
			fmt.Fprintf(stdout, "[warn]    slot:fcwrap.json present but unparsable\n")
		}
	} else if anyPresent {
		fmt.Fprintf(stdout, "[info]    slot:fcwrap.json absent (install writes the serve-mode template)\n")
	}
	return drift
}

// checkAppAsarPin verifies the trusted stock backup
// resources/app.real.asar against tools/stock-hashes.json —
// the FE drift gate the references index cannot express (the
// live app.asar is legitimately patched). Returns true on
// drift; missing Studio/backup is a warning, not drift.
func checkAppAsarPin(root, studioDir string, stdout io.Writer) bool {
	raw, err := os.ReadFile(filepath.Join(root, "tools", "stock-hashes.json"))
	if err != nil {
		fmt.Fprintf(stdout, "[warn]    app.real.asar: cannot read tools/stock-hashes.json: %v\n", err)
		return false
	}
	var manifest struct {
		AppAsar struct {
			SHA256 string `json:"sha256"`
		} `json:"appAsar"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.AppAsar.SHA256 == "" {
		fmt.Fprintf(stdout, "[warn]    app.real.asar: stock-hashes.json has no appAsar.sha256\n")
		return false
	}
	pin := strings.ToLower(manifest.AppAsar.SHA256)
	if studioDir == "" {
		fmt.Fprintf(stdout, "[skip]    app.real.asar: no Studio dir resolved\n")
		return false
	}
	backup := filepath.Join(studioDir, "resources", "app.real.asar")
	sum, err := hashIfExists(backup)
	if err != nil {
		fmt.Fprintf(stdout, "[warn]    app.real.asar: %v\n", err)
		return false
	}
	if sum == "" {
		fmt.Fprintf(stdout, "[warn]    app.real.asar missing at %s (stock backup absent; installer refuses unknown app.asar)\n", backup)
		return false
	}
	if !strings.EqualFold(sum, pin) {
		fmt.Fprintf(stdout, "[drift]   app.real.asar sha256=%s want %s (Studio FE updated? refresh tools/stock-hashes.json + embedded assets pin)\n", sum, pin)
		return true
	}
	fmt.Fprintf(stdout, "[ok]      app.real.asar sha256=%s (stock FE pin match)\n", sum)
	return false
}

// checkEmbeddedAssets verifies the vendored embedded stock
// assets in this repo against their sha256sums.txt pin.
func checkEmbeddedAssets(root string, stdout io.Writer) error {
	dir := filepath.Join(root, "compiler", "internal", "editorgen", "assets")
	raw, err := os.ReadFile(filepath.Join(dir, "sha256sums.txt"))
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stdout, "[skip]    embedded assets: no sha256sums.txt (not generated?) \n")
			return nil
		}
		return err
	}
	count := 0
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("embedded assets: bad sha256sums line %q", line)
		}
		sum, err := hashFile(filepath.Join(dir, fields[1]))
		if err != nil {
			return fmt.Errorf("embedded assets: %s: %w", fields[1], err)
		}
		if !strings.EqualFold(sum, fields[0]) {
			return fmt.Errorf("embedded assets: %s hash drift: got %s want %s", fields[1], sum, fields[0])
		}
		count++
	}
	fmt.Fprintf(stdout, "[ok]      embedded stock assets: %d files match sha256sums.txt\n", count)
	return nil
}

type cacheSnapshot struct {
	exists  bool
	entries int
	bytes   int64
	oldest  time.Time
	newest  time.Time
}

// cacheState walks <root>/blobs (the blobstore layout:
// content-addressed .bin files, no index — every live blob
// counts toward the quota).
func cacheState(cacheRoot string) (cacheSnapshot, error) {
	blobsDir := filepath.Join(cacheRoot, "blobs")
	if _, err := os.Stat(blobsDir); err != nil {
		if os.IsNotExist(err) {
			return cacheSnapshot{}, nil
		}
		return cacheSnapshot{}, err
	}
	var snap cacheSnapshot
	snap.exists = true
	err := filepath.WalkDir(blobsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(d.Name(), ".stage-") {
			return nil
		}
		st, serr := d.Info()
		if serr != nil {
			return nil
		}
		snap.entries++
		snap.bytes += st.Size()
		if snap.oldest.IsZero() || st.ModTime().Before(snap.oldest) {
			snap.oldest = st.ModTime()
		}
		if st.ModTime().After(snap.newest) {
			snap.newest = st.ModTime()
		}
		return nil
	})
	if err != nil {
		return cacheSnapshot{}, err
	}
	return snap, nil
}

// resolveCacheRootForState mirrors fccompile's resolution:
// $CRAFTLAND_CACHE_DIR, else <user cache>/craftland-toolchain/cache.
func resolveCacheRootForState() string {
	if env := os.Getenv("CRAFTLAND_CACHE_DIR"); env != "" {
		return env
	}
	if cache, err := os.UserCacheDir(); err == nil {
		return filepath.Join(cache, "craftland-toolchain", "cache")
	}
	return ""
}

func reportCacheState(stdout io.Writer) {
	root := resolveCacheRootForState()
	if root == "" {
		fmt.Fprintf(stdout, "[skip]    cache: no cache root resolvable\n")
		return
	}
	snap, err := cacheState(root)
	if err != nil {
		fmt.Fprintf(stdout, "[warn]    cache: %v\n", err)
		return
	}
	if !snap.exists {
		fmt.Fprintf(stdout, "[ok]      cache: %s absent (created lazily)\n", root)
		return
	}
	pct := float64(snap.bytes) / float64(cacheQuotaBytes) * 100
	fmt.Fprintf(stdout, "[ok]      cache: %d entries, %d bytes (%.1f%% of %d-byte quota) at %s\n", snap.entries, snap.bytes, pct, cacheQuotaBytes, root)
	if !snap.oldest.IsZero() {
		fmt.Fprintf(stdout, "[info]    cache: oldest entry %s, newest %s\n", snap.oldest.Format("2006-01-02"), snap.newest.Format("2006-01-02"))
	}
	staleAge := cacheMaxAgeDays * 24 * time.Hour
	if snap.bytes > cacheQuotaBytes*9/10 || (!snap.oldest.IsZero() && time.Since(snap.oldest) > staleAge) {
		fmt.Fprintf(stdout, "[warn]    cache: near quota or holding entries older than %dd — run: crafttool cache maintain\n", cacheMaxAgeDays)
	}
}

// checkMachineState is doctor's state section: slot install
// state, FE pin drift, embedded-asset integrity, cache
// pressure. Returns true when doctor must fail.
func checkMachineState(root string, stdout, stderr io.Writer) bool {
	failed := false
	pin, pinErr := stockPinFromIndex(root)
	if pinErr != nil {
		fmt.Fprintf(stdout, "[warn]    slot: cannot read stock pin from REFERENCE-INDEX: %v\n", pinErr)
	}
	if classifySlot(defaultSlotDir(), pin, stdout) {
		failed = true
	}
	if checkAppAsarPin(root, resolveStudioDir(), stdout) {
		failed = true
	}
	if err := checkEmbeddedAssets(root, stdout); err != nil {
		fmt.Fprintf(stdout, "[drift]   %v\n", err)
		failed = true
	}
	reportCacheState(stdout)
	return failed
}

// buildSlotCandidateArgs is the exact go build invocation
// for the slot binary (version-stamped unified fccompile).
func buildSlotCandidateArgs(outPath, version string) []string {
	return []string{
		"build", "-trimpath",
		"-ldflags", "-X craftland/compiler/internal/studiowrap.Version=" + version,
		"-o", outPath,
		"./compiler/cmd/fccompile",
	}
}

// buildSlotCandidate builds the slot binary from this
// checkout into outPath.
func buildSlotCandidate(root, outPath string, stdout, stderr io.Writer) error {
	version, err := generatorVersion(root)
	if err != nil {
		return err
	}
	args := buildSlotCandidateArgs(outPath, version)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	fmt.Fprintf(stdout, "[install] building slot binary (version %s)...\n", version)
	return cmd.Run()
}
