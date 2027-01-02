package crafttool

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// generatorVersion reads the repo VERSION file (crafttool
// stays stdlib-only and must not import the compiler module).
// VERSION is the single version source.
func generatorVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(data))
	if v == "" {
		return "", errors.New("VERSION file is empty")
	}
	return v, nil
}

type bundleBinary struct {
	stageName string // file name inside the bundle (without suffix)
	pkg       string
	ldflags   string
}

func cmdBundle(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "dist", "output directory (relative to repo root unless absolute)")
	targetOS := fs.String("os", runtime.GOOS, "target GOOS")
	targetArch := fs.String("arch", runtime.GOARCH, "target GOARCH")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "bundle: unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	version, err := generatorVersion(root)
	if err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	distRoot := *outDir
	if !filepath.IsAbs(distRoot) {
		distRoot = filepath.Join(root, distRoot)
	}
	bundleName := fmt.Sprintf("craftland-fccompiler-%s-%s-%s", version, *targetOS, *targetArch)
	stageDir := filepath.Join(distRoot, bundleName)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	suffix := ""
	if *targetOS == "windows" {
		suffix = ".exe"
	}
	binaries := []bundleBinary{
		// The slot binary is the unified fccompile (dev CLI +
		// Studio slot wrapper in one binary): the
		// fccompile_external entry carries the version stamp,
		// the plain fccompile entry is the same build unstamped.
		{"fccompile_external", "./compiler/cmd/fccompile", "-X craftland/compiler/internal/studiowrap.Version=" + version},
		{"fccompile", "./compiler/cmd/fccompile", ""},
	}
	var sumLines []string
	for _, b := range binaries {
		stagePath := filepath.Join(stageDir, b.stageName+suffix)
		fmt.Fprintf(stdout, "[bundle] build %s (%s)\n", b.stageName, b.pkg)
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags", b.ldflags, "-o", stagePath, b.pkg)
		cmd.Dir = root
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.Env = append(os.Environ(), "GOOS="+*targetOS, "GOARCH="+*targetArch)
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(stderr, "bundle: build %s: %v\n", b.stageName, err)
			return 1
		}
		sum, err := fileSHA256(stagePath)
		if err != nil {
			fmt.Fprintf(stderr, "bundle: %v\n", err)
			return 1
		}
		sumLines = append(sumLines, fmt.Sprintf("%s  %s%s", sum, b.stageName, suffix))
	}
	sort.Strings(sumLines)
	checksums := strings.Join(sumLines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(stageDir, "checksums.sha256"), []byte(checksums), 0o644); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(stageDir, "VERSION.txt"), []byte(version+"\n"), 0o644); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(stageDir, "install-slot.ps1"), []byte(installSlotPS1), 0o644); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(stageDir, "uninstall-slot.ps1"), []byte(uninstallSlotPS1), 0o644); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	zipPath := filepath.Join(distRoot, bundleName+".zip")
	if err := zipDir(stageDir, zipPath); err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	sum, err := fileSHA256(zipPath)
	if err != nil {
		fmt.Fprintf(stderr, "bundle: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "[bundle] %s\n[bundle] sha256 %s\n", zipPath, sum)
	fmt.Fprintln(stdout, "[bundle] install with: crafttool install --from "+zipPath)
	return 0
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func zipDir(dir, zipPath string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	defer zw.Close()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := addZipFile(zw, dir, e.Name()); err != nil {
			return err
		}
	}
	return zw.Close()
}

func addZipFile(zw *zip.Writer, dir, name string) error {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer f.Close()
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// verifyChecksumsInDir verifies every file listed in
// dir/checksums.sha256 (sha256sum format). A missing checksums file
// is not an error.
func verifyChecksumsInDir(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "checksums.sha256"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		got, err := fileSHA256(filepath.Join(dir, fields[1]))
		if err != nil {
			return fmt.Errorf("checksum %s: %w", fields[1], err)
		}
		if got != fields[0] {
			return fmt.Errorf("checksum mismatch for %s: got %s want %s", fields[1], got, fields[0])
		}
	}
	return nil
}

// defaultSlotDir resolves the Studio compiler slot without
// assuming one install root: $CRAFTLAND_STUDIO_DIR first, then
// the candidate roots that actually exist on this machine
// (per-user LocalAppData, Program Files, Program Files (x86) —
// mirroring scripts/studio-common.ps1 Resolve-StudioDir), and
// finally the per-user default path.
func defaultSlotDir() string {
	rel := filepath.Join("resources", "LocalData", "Utilities", "UGCLanguage", "release")
	if studio := os.Getenv("CRAFTLAND_STUDIO_DIR"); studio != "" {
		return filepath.Join(studio, rel)
	}
	var candidates []string
	for _, root := range studioInstallRoots() {
		candidates = append(candidates, filepath.Join(root, rel))
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// publishLabelSpec is the asar spec that threads Studio's build mode
// (fcMode: preview/build/publish) into the FCC_BUILD_KIND env the slot
// wrapper routes on. Without it the wrapper receives an empty kind for
// every Studio compile — including Build/Publish — and serves them from
// the new emitter instead of stock-direct. The coupling is fail-closed:
// install and verify refuse an active selection that lacks the spec.
const publishLabelSpec = "publish-route"

func checkPublishLabelSelection(root string) error {
	path := filepath.Join(root, "asar", "v2", "catalog", "catalog.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("publish label guard: cannot read %s: %w", path, err)
	}
	var selection struct {
		Selection []string `json:"selection"`
	}
	if err := json.Unmarshal(raw, &selection); err != nil {
		return fmt.Errorf("publish label guard: cannot parse %s: %w", path, err)
	}
	for _, id := range selection.Selection {
		if id == publishLabelSpec {
			return nil
		}
	}
	return fmt.Errorf("publish label guard: %s does not select %q; Studio Build/Publish would reach fccompiler unlabeled and route to the new emitter instead of stock-direct. Add %q to the active selection (install has --allow-unlabeled-publish to override)", path, publishLabelSpec, publishLabelSpec)
}

func cmdInstall(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", "", "bundle zip, bundle directory, or fccompiler binary to install")
	build := fs.Bool("build", false, "build the slot binary from this checkout, then install it (one-command install)")
	slot := fs.String("slot", defaultSlotDir(), "Studio compiler slot directory")
	allowUnlabeled := fs.Bool("allow-unlabeled-publish", false, "install even when the asar active selection lacks publish-route (Studio Build/Publish will not be labeled and will route to the new emitter)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || (*from == "" && !*build) || (*from != "" && *build) {
		fmt.Fprintln(stderr, "install: usage: crafttool install (--from <zip|dir|binary> | --build) [--slot <dir>] [--allow-unlabeled-publish]")
		return 2
	}
	if *slot == "" {
		fmt.Fprintln(stderr, "install: cannot determine Studio slot dir (LOCALAPPDATA unset); pass --slot")
		return 1
	}
	if !*allowUnlabeled {
		if err := checkPublishLabelSelection(root); err != nil {
			fmt.Fprintf(stderr, "install: %v\n", err)
			return 1
		}
	}
	var candidate string
	var cleanup func()
	if *build {
		dir, terr := os.MkdirTemp("", "fcslot-build-*")
		if terr != nil {
			fmt.Fprintf(stderr, "install: %v\n", terr)
			return 1
		}
		cleanup = func() { os.RemoveAll(dir) }
		candidate = filepath.Join(dir, "fccompile_external.exe")
		if berr := buildSlotCandidate(root, candidate, stdout, stderr); berr != nil {
			cleanup()
			fmt.Fprintf(stderr, "install: build: %v\n", berr)
			return 1
		}
	} else {
		var err error
		candidate, cleanup, err = resolveCandidate(*from)
		if err != nil {
			fmt.Fprintf(stderr, "install: %v\n", err)
			return 1
		}
	}
	defer cleanup()
	if err := swapInstall(*slot, candidate); err != nil {
		fmt.Fprintf(stderr, "install: %v\n", err)
		return 1
	}
	if created, werr := writeSlotConfigTemplate(*slot); werr != nil {
		fmt.Fprintf(stderr, "[install] slot config template: %v\n", werr)
	} else if created {
		fmt.Fprintf(stdout, "[install] wrote slot config template %s (mode serve; to experiment with publish via dangerous, edit this one file: mode dangerous + allowlist + dangerousEnabled true)\n", filepath.Join(*slot, "fcwrap.json"))
	}
	fmt.Fprintf(stdout, "[install] wrapper installed into %s\n", filepath.Join(*slot, "fccompile_external.exe"))
	if pin, perr := stockPinFromIndex(root); perr == nil {
		fmt.Fprintln(stdout, "[install] slot state after install:")
		_ = classifySlot(*slot, pin, stdout)
	}
	fmt.Fprintln(stdout, "[install] rollback: crafttool uninstall (restores fccompile_external.real.exe); verify any time with: crafttool doctor")
	return 0
}

const slotConfigTemplate = `{
  "mode": "serve",
  "stockExe": "",
  "workers": 0,
  "cacheEnabled": true,
  "cacheMaxAgeDays": 14,
  "lockTimeoutSeconds": 600,
  "allowlist": [],
  "dangerousEnabled": false
}
`

// writeSlotConfigTemplate lays down the machine-local slot
// config beside the wrapper binary exactly once. The file
// carries the dangerous-mode consent switch
// ("dangerousEnabled"): the installer never overwrites an
// existing file, so a user's consent survives reinstalls,
// and a fresh install defaults consent off. Reports whether
// the file was created.
func writeSlotConfigTemplate(slotDir string) (bool, error) {
	path := filepath.Join(slotDir, "fcwrap.json")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return false, nil
		}
		return false, err
	}
	if _, err := f.WriteString(slotConfigTemplate); err != nil {
		_ = f.Close()
		return false, err
	}
	if err := f.Close(); err != nil {
		return false, err
	}
	return true, nil
}

// resolveCandidate locates the fccompiler binary inside a bundle zip,
// a bundle directory, or a direct binary path, verifying checksums
// when a checksums.sha256 manifest is present.
func resolveCandidate(from string) (string, func(), error) {
	st, err := os.Stat(from)
	if err != nil {
		return "", nil, err
	}
	noop := func() {}
	if !st.IsDir() && strings.HasSuffix(strings.ToLower(from), ".zip") {
		dir, err := os.MkdirTemp("", "fcbundle-*")
		if err != nil {
			return "", nil, err
		}
		cleanup := func() { os.RemoveAll(dir) }
		r, err := zip.OpenReader(from)
		if err != nil {
			cleanup()
			return "", nil, err
		}
		defer r.Close()
		for _, f := range r.File {
			if f.FileInfo().IsDir() {
				continue
			}
			if err := extractZipEntry(f, filepath.Join(dir, filepath.Base(f.Name))); err != nil {
				cleanup()
				return "", nil, err
			}
		}
		bin, err := candidateInDir(dir)
		if err != nil {
			cleanup()
			return "", nil, err
		}
		return bin, cleanup, nil
	}
	if st.IsDir() {
		bin, err := candidateInDir(from)
		if err != nil {
			return "", nil, err
		}
		return bin, noop, nil
	}
	return from, noop, nil
}

func candidateInDir(dir string) (string, error) {
	if err := verifyChecksumsInDir(dir); err != nil {
		return "", err
	}
	for _, name := range []string{"fccompile_external.exe", "fccompile_external", "fcwrap.exe", "fcwrap", "fccompile.exe", "fccompile", "fccompiler.exe", "fccompiler"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("no slot binary (fcwrap/fccompile_external) found in %s", dir)
}

func extractZipEntry(f *zip.File, dst string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

// slotNames are the file names Studio invokes the compiler by.
// The unified binary is installed under both names (each backed up once
// to its .real.exe sibling). OB56-specific slot names are intentionally
// not managed by default.
var slotNames = []string{"fccompile_external.exe", "fccompile.exe"}

func slotBackupName(name string) string {
	return strings.TrimSuffix(name, ".exe") + ".real.exe"
}

// swapInstall backs up each stock slot binary once (to its .real.exe
// sibling) and copies candidate into every slot name.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// sameFileContent reports whether two files have identical
// bytes (size first, then SHA-256 via the bundle checksum path).
func sameFileContent(a, b string) (bool, error) {
	sa, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if sa.Size() != sb.Size() {
		return false, nil
	}
	ha, err := fileSHA256(a)
	if err != nil {
		return false, err
	}
	hb, err := fileSHA256(b)
	if err != nil {
		return false, err
	}
	return ha == hb, nil
}

// swapInstall backs up each stock slot binary once (to its .real.exe
// sibling, per name) and copies candidate into every slot name. A
// backup is taken only when that name has none yet AND the current
// slot content differs from the candidate — so reinstalling our own
// binary (e.g. after a user deleted the .real backup) can never
// poison the backup with our wrapper, and an existing .real is
// never overwritten (it is the trusted stock copy by definition).
func swapInstall(slotDir, candidate string) error {
	if st, err := os.Stat(slotDir); err != nil || !st.IsDir() {
		return fmt.Errorf("slot dir %s not found (pass --slot)", slotDir)
	}
	for _, name := range slotNames {
		slot := filepath.Join(slotDir, name)
		backup := filepath.Join(slotDir, slotBackupName(name))
		if !fileExists(backup) {
			if st, err := os.Stat(slot); err == nil && !st.IsDir() {
				same, herr := sameFileContent(slot, candidate)
				if herr != nil {
					return fmt.Errorf("backup %s: %w", name, herr)
				}
				if !same {
					if err := os.Rename(slot, backup); err != nil {
						return fmt.Errorf("backup %s: %w", name, err)
					}
				}
			}
		}
		tmp := slot + ".tmp-install"
		if err := copyFile(candidate, tmp, 0o755); err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
		if err := os.Rename(tmp, slot); err != nil {
			return fmt.Errorf("activate %s: %w", name, err)
		}
	}
	// Ensure a canonical backup exists for runtimes that only look
	// for fccompile_external.real.exe: if we backed up a different
	// slot name, copy it to the canonical name (never overwrite).
	canonical := filepath.Join(slotDir, slotBackupName("fccompile_external.exe"))
	if !fileExists(canonical) {
		for _, name := range slotNames {
			b := filepath.Join(slotDir, slotBackupName(name))
			if name != "fccompile_external.exe" && fileExists(b) {
				if err := copyFile(b, canonical, 0o755); err == nil {
					break
				}
			}
		}
	}
	return nil
}

func restoreUninstall(slotDir string) error {
	restored := 0
	for _, name := range slotNames {
		slot := filepath.Join(slotDir, name)
		backup := filepath.Join(slotDir, slotBackupName(name))
		if _, err := os.Stat(backup); err != nil {
			continue
		}
		if err := os.Remove(slot); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.Rename(backup, slot); err != nil {
			return err
		}
		restored++
	}
	if restored == 0 {
		return fmt.Errorf("no stock backup in %s; nothing to restore", slotDir)
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func cmdUninstall(root string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	slot := fs.String("slot", defaultSlotDir(), "Studio compiler slot directory")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "uninstall: unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	if *slot == "" {
		fmt.Fprintln(stderr, "uninstall: cannot determine Studio slot dir (LOCALAPPDATA unset); pass --slot")
		return 1
	}
	if err := restoreUninstall(*slot); err != nil {
		fmt.Fprintf(stderr, "uninstall: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "[uninstall] stock compiler restored in %s\n", *slot)
	return 0
}

const installSlotPS1 = `# Installs the bundled fccompiler into the Craftland Studio compiler slot.
# Verifies SHA-256 checksums, backs up the stock binary once, then swaps.
param(
  [string]$BundleDir = $PSScriptRoot,
  [string]$SlotDir = ""
)
$ErrorActionPreference = "Stop"
if (-not $SlotDir) {
  $rel = "resources\LocalData\Utilities\UGCLanguage\release"
  $roots = @()
  if ($env:CRAFTLAND_STUDIO_DIR) { $roots += $env:CRAFTLAND_STUDIO_DIR }
  if ($env:LOCALAPPDATA) { $roots += Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio" }
  if ($env:ProgramFiles) { $roots += Join-Path $env:ProgramFiles "Craftland Studio" }
  if (${env:ProgramFiles(x86)}) { $roots += Join-Path ${env:ProgramFiles(x86)} "Craftland Studio" }
  foreach ($r in $roots) { $c = Join-Path $r $rel; if (Test-Path $c) { $SlotDir = $c; break } }
  if (-not $SlotDir) { throw "cannot determine Studio slot dir; pass -SlotDir" }
}
$names = @("fccompile_external.exe", "fccompile.exe")
$sumFile = Join-Path $BundleDir "checksums.sha256"
if (Test-Path $sumFile) {
  foreach ($line in Get-Content $sumFile) {
    if ($line -match '^([0-9a-f]{64})\s+(.+)$') {
      $want = $Matches[1]; $name = $Matches[2].Trim()
      $path = Join-Path $BundleDir $name
      $got = (Get-FileHash -Algorithm SHA256 -Path $path).Hash.ToLower()
      if ($got -ne $want) { throw "checksum mismatch for $name" }
    }
  }
}
$candidate = Join-Path $BundleDir "fccompile_external.exe"
if (-not (Test-Path $candidate)) { throw "bundle binary not found: $candidate" }
foreach ($n in $names) {
  $slot = Join-Path $SlotDir $n
  $backup = Join-Path $SlotDir ($n -replace '\.exe$', '.real.exe')
  if (-not (Test-Path $backup) -and (Test-Path $slot)) {
    Move-Item $slot $backup
    Write-Host "stock backed up: $backup"
  }
  Copy-Item $candidate $slot -Force
}
Write-Host "installed fccompiler into $SlotDir (all slot names)"
Write-Host "rollback: run uninstall-slot.ps1"
`

const uninstallSlotPS1 = `# Restores the backed-up stock compiler into the Studio slot.
param(
  [string]$SlotDir = ""
)
$ErrorActionPreference = "Stop"
if (-not $SlotDir) {
  $rel = "resources\LocalData\Utilities\UGCLanguage\release"
  $roots = @()
  if ($env:CRAFTLAND_STUDIO_DIR) { $roots += $env:CRAFTLAND_STUDIO_DIR }
  if ($env:LOCALAPPDATA) { $roots += Join-Path $env:LOCALAPPDATA "Programs\Craftland Studio" }
  if ($env:ProgramFiles) { $roots += Join-Path $env:ProgramFiles "Craftland Studio" }
  if (${env:ProgramFiles(x86)}) { $roots += Join-Path ${env:ProgramFiles(x86)} "Craftland Studio" }
  foreach ($r in $roots) { $c = Join-Path $r $rel; if (Test-Path $c) { $SlotDir = $c; break } }
  if (-not $SlotDir) { throw "cannot determine Studio slot dir; pass -SlotDir" }
}
$names = @("fccompile_external.exe", "fccompile.exe")
$restored = 0
foreach ($n in $names) {
  $slot = Join-Path $SlotDir $n
  $backup = Join-Path $SlotDir ($n -replace '\.exe$', '.real.exe')
  if (Test-Path $backup) {
    Remove-Item $slot -Force -ErrorAction SilentlyContinue
    Move-Item $backup $slot
    $restored++
  }
}
if ($restored -eq 0) { throw "no stock backup found in $SlotDir; nothing to restore" }
Write-Host "restored stock compiler in $SlotDir"
`
