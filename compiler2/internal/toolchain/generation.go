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
// re-read nor re-parse them. The v1 design parsed libraries inside
// the loader with parser choices baked into the loader — that
// coupling is deliberately not recreated.
//
// A Generation is immutable after Load. Every later stage receives
// the one Generation value instead of scattering generation-specific
// tables (opcodes, pins, roles) across stage-local structs.
package toolchain

import (
	"fmt"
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

// OpcodeTable holds the FuncCaller opcode values for one generation.
// Fields mirror the descriptor keys; values always come from the
// dialect descriptor, never from constants in this package.
type OpcodeTable struct {
	SetLocalVarByIndex   uint64
	GetLocalVarByIndex   uint64
	BitwiseCommon        uint64
	ProcessCtlIf         uint64
	ProcessCtlReturn     uint64
	CodeBlock            uint64
	InvokeLocalFunc      uint64
	Compare              uint64
	Arithmetic           uint64
	Not                  uint64
	DefLocalVar          uint64
	SetSelfGraphProperty uint64
	GetSelfGraphProperty uint64

	InvokeFunctionValue  uint64
	StartFunctionValue   uint64
	ProcessCtlForIndex   uint64
	ProcessCtlBreak      uint64
	ProcessCtlContinue   uint64
	ProcessCtlWhile      uint64
	InvokeGraphFunc      uint64
	StartGraphFunc       uint64
	InvokeLocalFuncAsync uint64
	ProcessCtlForRange   uint64
	SetGraphField        uint64
	GetGraphField        uint64
	ThisEntity           uint64
	GlobalEntity         uint64
}

// ByName resolves an opcode by descriptor key. Unknown names return
// 0; descriptor validation guarantees completeness for reviewed
// generations, and OpcodesForDescriptor errors on any gap.
func (t OpcodeTable) ByName(name string) uint64 {
	switch name {
	case "SetLocalVarByIndex":
		return t.SetLocalVarByIndex
	case "GetLocalVarByIndex":
		return t.GetLocalVarByIndex
	case "BitwiseCommon":
		return t.BitwiseCommon
	case "ProcessCtlIf":
		return t.ProcessCtlIf
	case "ProcessCtlReturn":
		return t.ProcessCtlReturn
	case "CodeBlock":
		return t.CodeBlock
	case "InvokeLocalFunc":
		return t.InvokeLocalFunc
	case "Compare":
		return t.Compare
	case "Arithmetic":
		return t.Arithmetic
	case "Not":
		return t.Not
	case "DefLocalVar":
		return t.DefLocalVar
	case "SetSelfGraphProperty":
		return t.SetSelfGraphProperty
	case "GetSelfGraphProperty":
		return t.GetSelfGraphProperty
	case "InvokeFunctionValue":
		return t.InvokeFunctionValue
	case "StartFunctionValue":
		return t.StartFunctionValue
	case "ProcessCtlForIndex":
		return t.ProcessCtlForIndex
	case "ProcessCtlBreak":
		return t.ProcessCtlBreak
	case "ProcessCtlContinue":
		return t.ProcessCtlContinue
	case "ProcessCtlWhile":
		return t.ProcessCtlWhile
	case "InvokeGraphFunc":
		return t.InvokeGraphFunc
	case "StartGraphFunc":
		return t.StartGraphFunc
	case "InvokeLocalFuncAsync":
		return t.InvokeLocalFuncAsync
	case "ProcessCtlForRange":
		return t.ProcessCtlForRange
	case "SetGraphField":
		return t.SetGraphField
	case "GetGraphField":
		return t.GetGraphField
	case "ThisEntity":
		return t.ThisEntity
	case "GlobalEntity":
		return t.GlobalEntity
	}
	return 0
}

// OpcodesForDescriptor builds the typed table from descriptor data.
func OpcodesForDescriptor(d dialect.Descriptor) (OpcodeTable, error) {
	if d.Opcodes == nil {
		return OpcodeTable{}, fmt.Errorf("toolchain: descriptor %q has no opcode table", d.ID)
	}
	var t OpcodeTable
	fields := []struct {
		dst  *uint64
		name string
	}{
		{&t.SetLocalVarByIndex, "SetLocalVarByIndex"},
		{&t.GetLocalVarByIndex, "GetLocalVarByIndex"},
		{&t.BitwiseCommon, "BitwiseCommon"},
		{&t.ProcessCtlIf, "ProcessCtlIf"},
		{&t.ProcessCtlReturn, "ProcessCtlReturn"},
		{&t.CodeBlock, "CodeBlock"},
		{&t.InvokeLocalFunc, "InvokeLocalFunc"},
		{&t.Compare, "Compare"},
		{&t.Arithmetic, "Arithmetic"},
		{&t.Not, "Not"},
		{&t.DefLocalVar, "DefLocalVar"},
		{&t.SetSelfGraphProperty, "SetSelfGraphProperty"},
		{&t.GetSelfGraphProperty, "GetSelfGraphProperty"},
		{&t.InvokeFunctionValue, "InvokeFunctionValue"},
		{&t.StartFunctionValue, "StartFunctionValue"},
		{&t.ProcessCtlForIndex, "ProcessCtlForIndex"},
		{&t.ProcessCtlBreak, "ProcessCtlBreak"},
		{&t.ProcessCtlContinue, "ProcessCtlContinue"},
		{&t.ProcessCtlWhile, "ProcessCtlWhile"},
		{&t.InvokeGraphFunc, "InvokeGraphFunc"},
		{&t.StartGraphFunc, "StartGraphFunc"},
		{&t.InvokeLocalFuncAsync, "InvokeLocalFuncAsync"},
		{&t.ProcessCtlForRange, "ProcessCtlForRange"},
		{&t.SetGraphField, "SetGraphField"},
		{&t.GetGraphField, "GetGraphField"},
		{&t.ThisEntity, "ThisEntity"},
		{&t.GlobalEntity, "GlobalEntity"},
	}
	for _, f := range fields {
		v, ok := d.Opcodes[f.name]
		if !ok {
			return OpcodeTable{}, fmt.Errorf("toolchain: descriptor %q missing opcode %q", d.ID, f.name)
		}
		*f.dst = v
	}
	return t, nil
}

// Generation is the complete, immutable pinned generation for one
// compile. It is built once by Load and then only read.
type Generation struct {
	Descriptor   dialect.Descriptor
	Hashes       dialect.ToolchainHashes
	ProfileHash  string // canonical hash of Descriptor.Profile
	RegistryHash string // canonical hash of the mirror identity tables

	Opcodes OpcodeTable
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
