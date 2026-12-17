package generation

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// fingerprint: pure content hashing and fingerprint derivations.
// ComputeKey, EgenFingerprint and RegistrationSuffix/remap-pair logic
// are byte-for-byte ports of v1 (wrapper/main.go); the symbol
// parts (SymbolFingerprintParts, NormalizeSymbolBytes, ...) live in
// symbolparts.go. RegFingerprint deliberately diverges: its symbol line is
// the REA two-part stable hash (SymbolFingerprintParts), not v1.0.17's
// name skeleton (the previous v2 skeleton) nor v1.0.21's whole-symbol
// canonical hash -- see SymbolFingerprintParts and README. The volatile
// half of that split is NOT in RegHash; it travels separately as
// Meta.GenerationToken. The incremental persistent index lives in
// fpindex.go; this file stays pure hashing.

// HashFileHex returns the SHA-256 hex digest of a file's contents.
func HashFileHex(path string) (string, error) {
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

type compilerHashCacheEntry struct {
	size        int64
	modTimeNano int64
	hash        string
}

var compilerHashCache = map[string]compilerHashCacheEntry{}
var compilerHashCacheMu sync.Mutex

// CompilerHashOf returns the SHA-256 hex of the file at path, cached
// in-process keyed by path and invalidated when size or mtime changes.
// Empty string means the file could not be read; callers must treat
// that as a mismatch, never as equal. (v1 port, plus a mutex because
// v2 hashing helpers may run CompilerHashOf near worker pools.)
func CompilerHashOf(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	compilerHashCacheMu.Lock()
	ent, ok := compilerHashCache[path]
	compilerHashCacheMu.Unlock()
	if ok && ent.size == info.Size() && ent.modTimeNano == info.ModTime().UnixNano() {
		return ent.hash
	}
	hx, err := HashFileHex(path)
	if err != nil {
		return ""
	}
	compilerHashCacheMu.Lock()
	compilerHashCache[path] = compilerHashCacheEntry{size: info.Size(), modTimeNano: info.ModTime().UnixNano(), hash: hx}
	compilerHashCacheMu.Unlock()
	return hx
}

// ComputeKey derives the snapshot cache key from cwd, args, Libraries,
// fcconfig and input hashes. Byte-for-byte v1 (main.go ComputeKey):
// changing this algorithm changes the whole keyspace.
func ComputeKey(cwd string, args []string, hashes map[string]string) string {
	h := sha256.New()
	fmt.Fprintf(h, "cwd:%s\n", cwd)
	fmt.Fprintf(h, "args:%s\n", strings.Join(args, string([]byte{0})))
	libDir := filepath.Join(cwd, LibrariesDirName)
	if entries, err := os.ReadDir(libDir); err == nil {
		names := []string{}
		for _, e := range entries {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".library") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(h, "lib:%s:", n)
			if hx, err2 := HashFileHex(filepath.Join(libDir, n)); err2 == nil {
				fmt.Fprint(h, hx+"\n")
			}
		}
	}
	if hx, err := HashFileHex(filepath.Join(cwd, FCConfigName)); err == nil {
		fmt.Fprint(h, "fcconfig:"+hx+"\n")
	}
	rels := make([]string, 0, len(hashes))
	for r := range hashes {
		rels = append(rels, r)
	}
	sort.Strings(rels)
	for _, r := range rels {
		fmt.Fprintf(h, "in:%s:%s\n", r, hashes[r])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// EgenFingerprint hashes only the editorGen .fcc stream files. The
// symbol file is excluded: the editor-written form differs byte-wise
// from the compiler-rewritten form, while the registration suffix
// itself is compared separately. (.fcc only -- v1 port.)
func EgenFingerprint(egenAbs string) string {
	entries, err := os.ReadDir(egenAbs)
	if err != nil {
		return ""
	}
	h := sha256.New()
	names := []string{}
	for _, e := range entries {
		low := strings.ToLower(e.Name())
		if strings.HasSuffix(low, ".fcc") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(h, "egen:%s:", n)
		if hx, err2 := HashFileHex(filepath.Join(egenAbs, n)); err2 == nil {
			fmt.Fprint(h, hx+"\n")
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// RegistrationSuffix extracts the EDITOR_GEN_RESOURCE_REGISTERATION_ID
// suffix from an editorGen symbol file. The suffix is re-derived from
// the current registrable-asset set at export/compile time, so graphs
// compiled in an older generation embed a stale suffix and prefab
// registration breaks at runtime when that set changed since the
// snapshot.
func RegistrationSuffix(egenAbs string) string {
	data, err := os.ReadFile(filepath.Join(egenAbs, EditorGenSymbolName))
	if err != nil {
		return ""
	}
	s := string(data)
	i := strings.Index(s, RegistrationIDPrefix)
	if i < 0 {
		return ""
	}
	rest := s[i+len(RegistrationIDPrefix):]
	j := 0
	for j < len(rest) {
		c := rest[j]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			j++
		} else {
			break
		}
	}
	return rest[:j]
}

// RegistrationIDOf returns the full registration ID (prefix+suffix)
// from an editorGen symbol file, or empty when absent.
func RegistrationIDOf(egenDir string) string {
	s := RegistrationSuffix(egenDir)
	if s == "" {
		return ""
	}
	return RegistrationIDPrefix + s
}

// RegistrationRemapPair compares snapshot vs current registration IDs.
// remap is true when they differ but share length (byte-safe remap);
// blocked is true when they differ with different lengths (must
// full-compile). The suffix is minted per editor session, so
// cross-session serving must remap it to the current session value.
func RegistrationRemapPair(oldEgenDir, newEgenDir string) (string, string, bool, bool) {
	oldID := RegistrationIDOf(oldEgenDir)
	newID := RegistrationIDOf(newEgenDir)
	if oldID == "" || newID == "" || oldID == newID {
		return oldID, newID, false, false
	}
	if len(oldID) != len(newID) {
		return oldID, newID, false, true
	}
	return oldID, newID, true, false
}

// RegFingerprint hashes the registrable-asset inputs
// (.prefab/.ui/.scene/.fab) whose change re-derives the registration
// suffix, plus the stable half of the symbol fingerprint
// (SymbolFingerprintParts over NormalizeSymbolBytes). Media files are
// excluded: pixel/audio content changes do not affect registration
// identity. The "reg3:" path-set lines are unchanged from v1; the
// "symbol:" line now carries the stable hash, so RegHash is a
// deliberate keyspace break vs both v1.0.17 skeleton and v1.0.21
// canonical snapshots (one full compile re-baselines a project).
// RegHash equality is exactly path-set equality + stable equality;
// the volatile generation token is checked separately by the reg
// gate against Meta.GenerationToken.
func RegFingerprint(cwd, egenAbs string) string {
	var rels []string
	_ = filepath.WalkDir(filepath.Join(cwd, AssetsDirName), func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		if RegFingerprintExts[strings.ToLower(filepath.Ext(e.Name()))] {
			if rel, err2 := filepath.Rel(cwd, p); err2 == nil {
				rels = append(rels, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(rels)
	h := sha256.New()
	for _, r := range rels {
		fmt.Fprintln(h, "reg3:"+r)
	}
	if data, err := os.ReadFile(filepath.Join(egenAbs, EditorGenSymbolName)); err == nil {
		stable, _ := SymbolFingerprintParts(data)
		fmt.Fprintln(h, "symbol:"+stable)
	} else {
		fmt.Fprintln(h, "symbol:missing")
	}
	return hex.EncodeToString(h.Sum(nil))
}
