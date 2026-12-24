// Package toolchain harvests the pinned compiler generation exactly
// once per compile: it hashes the stock executable and library tree,
// parses the builtin symbol mirror into identity tables, parses the
// EditorGen symbol file (from bytes the source.Manager already read),
// and bundles everything into a single immutable Generation value.
//
// Design boundary: toolchain owns *identities and raw sources*, not
// binding semantics. Library and EditorGen .fcc sources are parsed
// through the one frontend parser (never a second path) and cached
// on the Generation (see astcache.go), so repeated binds neither
// re-read nor re-parse them.
//
// A Generation is immutable after Load. Every later stage receives
// the one Generation value instead of scattering generation-specific
// tables (opcodes, pins, roles) across stage-local structs.
package toolchain

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/dialect"
)

// LibrarySource is one raw toolchain library file, read exactly once
// during harvest. Bytes are retained for the frontend to parse later
// in the same compile; they are never re-read from disk.
type LibrarySource struct {
	Path   string // slash-normalized, relative to toolchain dir
	Bytes  []byte
	Digest string // SHA-256 hex of Bytes
	Size   int64
}

// Generation is the complete, immutable pinned generation for one
// compile. It is built once by Load and then only read.
type Generation struct {
	Descriptor   dialect.Descriptor
	Hashes       dialect.ToolchainHashes
	ProfileHash  string // canonical hash of Descriptor.Profile
	RegistryHash string // canonical hash of the mirror identity tables

	// Codec is the wire codec for this generation's WireSchema,
	// constructed once at Load. Emit/validate/parity share it.
	Codec  *compwire.Codec
	Mirror *MirrorIndex
	// Libraries are the raw toolchain .fcc sources, sorted by path.
	Libraries []*LibrarySource
	libraries map[string]*LibrarySource

	Editor *EditorSnapshot

	// Roles are the descriptor-reviewed operand roles by API name;
	// RolesByAPIID resolves them by mirror API ID for bind/emit.
	Roles        map[string]dialect.OperandRole
	RolesByAPIID map[uint64]dialect.OperandRole

	Seed          uint64 // EditorGen UIDSeed
	EffectiveSeed uint64 // max(Seed, profile floor)

	// Parsed-AST caches, filled lazily on first use. Library and
	// EditorGen sources are parsed once per Generation and shared
	// by every bind; parsing them per BindProject call was the
	// dominant repeat cost on large projects.
	libASTOnce  sync.Once
	libAST      []*ast.File
	libASTDiags []contract.Diagnostic
	editorOnce  sync.Once
	editorAST   []*ast.File
	editorDiags []contract.Diagnostic
}

// LibrarySourceView is a text view of one library source for the
// frontend. Text copies the bytes (libraries are small); callers
// that parse frequently should parse once per compile and keep the
// resulting ASTs, which the bind orchestration does.
type LibrarySourceView struct {
	Path string
	Text string
}

// LibrarySourceViews returns all library sources as text views in
// sorted-path order.
func (g *Generation) LibrarySourceViews() []LibrarySourceView {
	if g == nil {
		return nil
	}
	out := make([]LibrarySourceView, len(g.Libraries))
	for i, lib := range g.Libraries {
		out[i] = LibrarySourceView{Path: lib.Path, Text: string(lib.Bytes)}
	}
	return out
}

// Library returns one raw library source by slash-relative path.
func (g *Generation) Library(path string) (*LibrarySource, bool) {
	if g == nil {
		return nil, false
	}
	lib, ok := g.libraries[path]
	return lib, ok
}

// SortedKeysOfStrings is a tiny deterministic helper for digest
// builders: sorted keys of a string-keyed map.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sortedSiteKeys sorts site keys by (File, Name) — the canonical
// order every digest in this package is built over.
func sortedSites[V any](m map[Site]V) []Site {
	keys := make([]Site, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].File != keys[j].File {
			return keys[i].File < keys[j].File
		}
		return keys[i].Name < keys[j].Name
	})
	return keys
}

// digestBuilder accumulates length-prefixed fields for canonical
// hashing. Quoting via %q keeps strings unambiguous without a
// bespoke binary encoding at this layer; the version tags included
// by callers domain-separate each digest.
type digestBuilder struct{ sb strings.Builder }

func (d *digestBuilder) str(s string) {
	d.sb.WriteString(strconv.Itoa(len(s)))
	d.sb.WriteByte(':')
	d.sb.WriteString(s)
	d.sb.WriteByte(0)
}

func (d *digestBuilder) num(v uint64) {
	d.sb.WriteString(strconv.FormatUint(v, 10))
	d.sb.WriteByte(0)
}

func (d *digestBuilder) num64(v int64) {
	d.sb.WriteString(strconv.FormatInt(v, 10))
	d.sb.WriteByte(0)
}

func (d *digestBuilder) boolean(b bool) {
	if b {
		d.sb.WriteByte('1')
	} else {
		d.sb.WriteByte('0')
	}
	d.sb.WriteByte(0)
}

// profileHash hashes a dialect profile canonically (roles sorted by
// API name). Profile identity must not depend on map iteration.
func profileHash(p dialect.Profile) string {
	var d digestBuilder
	d.str("compiler2/profile/v1")
	d.str(p.Toolchain.Compiler)
	d.str(p.Toolchain.Libraries)
	d.str(p.Toolchain.Mirror)
	d.str(p.Toolchain.MetaTypeMap)
	d.str(p.Version)
	d.str(p.Schema)
	d.str(p.Adapter)
	d.num(p.Floor)
	names := sortedKeys(p.Roles)
	d.num(uint64(len(names)))
	for _, name := range names {
		role := p.Roles[name]
		d.str(name)
		d.str(role.Space)
		d.num(uint64(role.Position))
	}
	return shaHexString(d.sb.String())
}
