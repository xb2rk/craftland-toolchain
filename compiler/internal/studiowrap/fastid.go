package studiowrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/source"
)

// Fast identity: a stat-only fingerprint (paths/sizes/mtimes, never
// content reads) that lets a Preview serve run skip the full snapshot
// load when nothing relevant changed since the last full load. The
// fingerprint covers assets, EditorGen, toolchain libraries/mirror
// and the stock executable — every input a full load would hash. It
// is deliberately NOT a content digest: a same-size, same-mtime edit
// is the accepted residual risk (documented in the Phase 1 plan,
// Review Focus #1), mitigated by the stored manifest only ever being
// written after a full verified load, by the producer-version check
// before serving, and by FC_FAST_IDENTITY=off as a kill-switch.

type fastManifest struct {
	Fingerprint string                  `json:"fingerprint"`
	Identity    contract.BundleIdentity `json:"identity"`
}

func fastProjectKey(rootAbs, assetsAbs, egenAbs, stock string) string {
	h := sha256.New()
	for _, p := range []string{rootAbs, assetsAbs, egenAbs, stock} {
		fmt.Fprintf(h, "%s\x00", filepath.Clean(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func fastManifestPath(cacheRoot, projectKey string) string {
	return filepath.Join(cacheRoot, "v2", "inc", "fingerprints", projectKey+".json")
}

// fastFingerprint computes the combined stat fingerprint for one
// project+toolchain state without reading any file content.
func fastFingerprint(ctx context.Context, assetsDir, egenDir, stockPath, toolchainDir string) (string, error) {
	base, err := source.StatFingerprintDirs(ctx, assetsDir, egenDir)
	if err != nil {
		return "", err
	}

	// Toolchain inputs a full load would hash: every .fcc library,
	// the builtin mirror and the meta-type map, plus the stock exe.
	type ent struct {
		path string
		size int64
		mod  int64
	}
	var ents []ent
	if info, err := os.Stat(stockPath); err == nil {
		ents = append(ents, ent{path: "$stock", size: info.Size(), mod: info.ModTime().UnixNano()})
	}
	if toolchainDir != "" {
		err := filepath.WalkDir(toolchainDir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !(strings.EqualFold(filepath.Ext(name), ".fcc") || name == "BuiltinSymbol.json" || name == "UGCMetaTypeMap.bytes") {
				return nil
			}
			rel, rerr := filepath.Rel(toolchainDir, p)
			if rerr != nil {
				return rerr
			}
			info, ierr := d.Info()
			if ierr != nil {
				return ierr
			}
			ents = append(ents, ent{path: filepath.ToSlash(rel), size: info.Size(), mod: info.ModTime().UnixNano()})
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].path < ents[j].path })

	h := sha256.New()
	fmt.Fprintf(h, "%s\n", base)
	for _, e := range ents {
		fmt.Fprintf(h, "toolchain\x00%s\x00%d\x00%d\n", e.path, e.size, e.mod)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readFastManifest(path string) (fastManifest, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fastManifest{}, false
	}
	var m fastManifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Fingerprint == "" || m.Identity.Key == "" {
		return fastManifest{}, false
	}
	if err := contract.VerifyIdentity(m.Identity); err != nil {
		return fastManifest{}, false
	}
	return m, true
}

// writeFastManifest stores the manifest atomically (temp+rename in
// the same directory). No fsync: a torn manifest degrades to a full
// load on the next run, never to a wrong hit, because readers verify
// identity integrity and the fingerprint before serving.
func writeFastManifest(path string, m fastManifest) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".fastid-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
