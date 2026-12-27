package toolchain

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/config"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/source"
)

type fileOpener func(string) (io.ReadCloser, error)

func openFile(path string) (io.ReadCloser, error) { return os.Open(path) }

// Load harvests the default reviewed descriptor against the pinned toolchain.
func Load(ctx context.Context, cfg config.Config, sources *source.Manager) (*Generation, error) {
	desc, err := dialect.Default()
	if err != nil {
		return nil, err
	}
	return load(ctx, cfg, sources, openFile, desc)
}

func load(ctx context.Context, cfg config.Config, sources *source.Manager, open fileOpener, desc dialect.Descriptor) (*Generation, error) {
	if sources == nil {
		return nil, fmt.Errorf("toolchain: source manager required")
	}
	if cfg.ToolchainDir == "" || cfg.CompilerPath == "" {
		return nil, fmt.Errorf("toolchain: config incomplete")
	}
	if err := desc.Validate(); err != nil {
		return nil, fmt.Errorf("toolchain: descriptor: %w", err)
	}
	workers := cfg.Workers
	if workers < 1 {
		workers = 1
	}

	// 1. Stream-hash the stock executable without materializing it.
	compilerHash, err := hashOpenedFile(open, cfg.CompilerPath)
	if err != nil {
		return nil, fmt.Errorf("toolchain: hash compiler: %w", err)
	}
	if err := checkPin("compiler", compilerHash, desc.Pins.Compiler); err != nil {
		return nil, err
	}

	// 2. Read each .fcc library exactly once into indexed slots.
	entries, err := os.ReadDir(cfg.ToolchainDir)
	if err != nil {
		return nil, fmt.Errorf("toolchain: list libraries: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".fcc") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	libs := make([]source.File, len(names))
	errCh := make(chan error, workers)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if err := ctx.Err(); err != nil {
					errCh <- err
					return
				}
				path := filepath.Join(cfg.ToolchainDir, names[i])
				data, err := readOnce(open, path)
				if err != nil {
					errCh <- fmt.Errorf("toolchain: library %s: %w", names[i], err)
					return
				}
				libs[i] = source.File{Path: names[i], Bytes: data, Digest: sha256.Sum256(data)}
			}
		}()
	}
producer:
	for i := range names {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break producer
		}
	}
	close(jobs)
	wg.Wait()
	close(errCh)
	if err := <-errCh; err != nil {
		return nil, err
	}
	librariesHash := LibrariesDigest(libs)
	if err := checkPin("libraries", librariesHash, desc.Pins.Libraries); err != nil {
		return nil, err
	}

	// 3. Mirror and meta type map, once each.
	mirror, err := readOnce(open, filepath.Join(cfg.ToolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return nil, fmt.Errorf("toolchain: mirror: %w", err)
	}
	if err := checkPin("mirror", hashHex(mirror), desc.Pins.Mirror); err != nil {
		return nil, err
	}
	builtins, err := builtin.Parse(mirror)
	if err != nil {
		return nil, fmt.Errorf("toolchain: builtin index: %w", err)
	}
	metaDigest, err := hashOpenedFile(open, filepath.Join(cfg.ToolchainDir, "UGCMetaTypeMap.bytes"))
	if err != nil {
		return nil, fmt.Errorf("toolchain: meta type map: %w", err)
	}
	if err := checkPin("metaTypeMap", metaDigest, desc.Pins.MetaTypeMap); err != nil {
		return nil, err
	}

	descBytes, err := json.Marshal(desc)
	if err != nil {
		return nil, fmt.Errorf("toolchain: descriptor hash: %w", err)
	}
	lookup, err := desc.BuildLookup()
	if err != nil {
		return nil, fmt.Errorf("toolchain: descriptor lookup: %w", err)
	}
	metaHash, err := hex.DecodeString(metaDigest)
	if err != nil {
		return nil, fmt.Errorf("toolchain: meta digest: %w", err)
	}
	gen := &Generation{
		Desc:              desc,
		Lookup:            lookup,
		Pins:              desc.Pins,
		Sources:           sources,
		Libraries:         libs,
		Mirror:            mirror,
		Builtins:          builtins,
		MetaTypeMapDigest: toHash256(metaHash),
		DescriptorHash:    hashBytes(descBytes),
	}
	rawFP := sources.Fingerprint()
	semFP := sources.SemanticFingerprint()
	gen.RawDigest = rawFP
	gen.SemanticDigest = gen.computeSemanticDigest(librariesHash, hashHex(mirror), metaDigest, semFP)
	return gen, nil
}

// LibrariesDigest canonically encodes sorted library (path, digest, size)
// tuples with length prefixes and domain tags.
func LibrariesDigest(files []source.File) string {
	h := sha256.New()
	for _, f := range files {
		writeTagged(h, 1, f.Path)
		sum := f.Digest
		writeTagged(h, 2, hex.EncodeToString(sum[:]))
		var sz [8]byte
		binary.BigEndian.PutUint64(sz[:], uint64(len(f.Bytes)))
		_, _ = h.Write([]byte{3})
		_, _ = h.Write(sz[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (g *Generation) computeSemanticDigest(librariesHash, mirrorHash, metaHash string, semFP contract.Hash256) contract.Hash256 {
	h := sha256.New()
	descHash := g.DescriptorHash
	for _, part := range []string{
		g.Desc.ID, librariesHash, mirrorHash, metaHash,
		hex.EncodeToString(semFP[:]),
		hex.EncodeToString(descHash[:]),
	} {
		writeTagged(h, 1, part)
	}
	var out contract.Hash256
	copy(out[:], h.Sum(nil))
	return out
}

func checkPin(name, got, want string) error {
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("toolchain: %s pin drift: got %s want %s", name, got, want)
	}
	return nil
}

func hashOpenedFile(open fileOpener, path string) (string, error) {
	rc, err := open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readOnce(open fileOpener, path string) ([]byte, error) {
	rc, err := open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

func hashHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func toHash256(raw []byte) contract.Hash256 {
	var out contract.Hash256
	copy(out[:], raw)
	return out
}

func writeTagged(h io.Writer, tag uint8, value string) {
	var prefix [5]byte
	prefix[0] = tag
	binary.BigEndian.PutUint32(prefix[1:], uint32(len(value)))
	_, _ = h.Write(prefix[:])
	_, _ = h.Write([]byte(value))
}
