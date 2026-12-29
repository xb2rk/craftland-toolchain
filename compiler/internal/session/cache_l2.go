package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// Phase 9.1c — L2 per-graph cache: lowered IR per source file,
// keyed by (format versions, generation semantic digest, seed,
// file path + source digest, global declaration digest, and the
// file's own checked-verdict digest). A hit skips lowering for
// that file only; check, interning and freeze always run (they
// are the interface evidence), and emit/facts/validate consume
// cached and fresh IR uniformly. Keys over-approximate
// invalidation on purpose: any declaration-signature change
// anywhere busts every entry, while body-only edits keep
// untouched files hitting.

const l2CacheFormatVersion = "l2-graph-v1"

// gobRegistrations is every concrete payload type that can
// appear behind an interface field inside a lowered ir.File.
// Registration is required for interface-typed fields; missing
// one surfaces as an encode error on publish (best-effort skip)
// and as a decode miss on lookup — never as wrong output.
func init() {
	for _, v := range []any{
		// ir.ExprPayload concretes.
		&ir.LiteralPayload{}, &ir.IdentPayload{}, &ir.MemberPayload{},
		&ir.CallPayload{}, &ir.UnaryPayload{}, &ir.BinaryPayload{},
		&ir.CastPayload{}, &ir.TypeofPayload{}, &ir.IdentLiteralPayload{},
		&ir.GenericPostfixPayload{}, &ir.IndexPayload{}, &ir.ListPayload{},
		&ir.MapPayload{}, &ir.TuplePayload{}, &ir.VectorPayload{},
		&ir.LocStringPayload{}, &ir.AnonFuncPayload{}, &ir.OutVarPayload{},
		// ir.StmtPayload concretes.
		&ir.BlockPayload{}, &ir.ExprStmtPayload{}, &ir.CallStmtPayload{},
		&ir.VarDeclPayload{}, &ir.AssignPayload{}, &ir.FuncPointAssignPayload{},
		&ir.SelfModifyPayload{}, &ir.ReturnPayload{}, &ir.IfPayload{},
		&ir.WhilePayload{}, &ir.ForPayload{}, &ir.SwitchPayload{},
		// ir.TypePayload concretes.
		&ir.NamedTypePayload{}, &ir.GenericPayload{}, &ir.FuncPayload{}, &ir.AliasPayload{},
		// ir.HeaderPayload concretes.
		&ir.TupleHeaderPayload{}, &ir.ComponentHeaderPayload{}, &ir.EnumHeaderPayload{},
		&ir.DefineHeaderPayload{}, &ir.FuncPointHeaderPayload{}, &ir.FuncHeaderPayload{},
		&ir.EventHeaderPayload{}, &ir.DeclareGraphHeaderPayload{}, &ir.AliasHeaderPayload{},
		// sema.RefPayload concretes (Expr.Ref rides inside IR).
		&sema.TypeNameRefPayload{}, &sema.CallRefPayload{}, &sema.TupleFieldRefPayload{},
		&sema.GraphRefPayload{}, &sema.GraphFieldRefPayload{}, &sema.EntityRefPayload{},
		&sema.EnumValueRefPayload{}, &sema.LocalRefPayload{}, &sema.SelfFieldRefPayload{},
		&sema.FuncValueRefPayload{}, &sema.EventValueRefPayload{}, &sema.PropertyRefPayload{},
		&sema.VectorAxisRefPayload{},
		// sema.TypeHandle payload concretes (inside Ref payloads).
		&sema.ScalarTypePayload{}, &sema.NamedTypePayload{}, &sema.ListTypePayload{},
		&sema.MapTypePayload{}, &sema.FuncTypePayload{}, &sema.GenericTypePayload{},
		// dialect.LiteralPayload concretes (inside LiteralPayload
		// and EnumValueRefPayload values).
		&dialect.IntLit{}, &dialect.FloatLit{}, &dialect.ImagLit{}, &dialect.StringLit{},
		&dialect.RuneLit{}, &dialect.BoolLit{}, &dialect.ColorLit{}, &dialect.NilLit{},
	} {
		gob.Register(v)
	}
}

func encodeIRFile(f *ir.File) ([]byte, error) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeIRFile(raw []byte) (*ir.File, error) {
	var f ir.File
	if err := gob.NewDecoder(bytes.NewReader(raw)).Decode(&f); err != nil {
		return nil, err
	}
	return &f, nil
}

// sigDigest renders one resolved signature deterministically:
// async flag, per-param name/type/out/default-verdict, result.
func sigDigest(reg *sema.Registry, rs sema.ResolvedSig) string {
	var sb strings.Builder
	sb.WriteString("async=")
	sb.WriteString(strconv.FormatBool(rs.Async))
	for _, p := range rs.Params {
		sb.WriteString("|p:")
		sb.WriteString(p.Name)
		sb.WriteString(":")
		sb.WriteString(reg.TypeIdentityString(p.Type))
		sb.WriteString(":")
		sb.WriteString(strconv.FormatBool(p.Out))
		if p.HasDefault && p.Default != nil {
			sb.WriteString(":def=")
			sb.WriteString(refDigestString(reg, p.Default.Ref))
			sb.WriteString("|")
			sb.WriteString(reg.TypeIdentityString(p.Default.Type))
		}
	}
	if rs.HasResult {
		sb.WriteString("|r:")
		sb.WriteString(reg.TypeIdentityString(rs.Result))
	}
	return sb.String()
}

// declDigest fingerprints every declaration signature in the
// generation: sorted symbol identities with checker-resolved
// signatures and member field types. Body-only edits anywhere
// leave it unchanged; any signature/field/kind change busts
// every L2 entry (safe over-approximation).
func declDigest(reg *sema.Registry, res *sema.CheckResult) string {
	entries := []string{}
	for _, s := range reg.Symbols() {
		sig := ""
		if s.Decl != nil {
			if rs, ok := res.Sigs[s.Decl]; ok {
				sig = sigDigest(reg, rs)
			}
			for _, m := range reg.MembersOf(s.ID) {
				if fd, ok := m.Decl.(*ast.FieldDecl); ok {
					if rf, ok2 := res.Fields[fd]; ok2 && rf.HasType {
						sig += "|f:" + m.ID.Name + "=" + reg.TypeIdentityString(rf.Type)
					}
				}
			}
		}
		entries = append(entries, s.ID.String()+"|"+sig)
	}
	sort.Strings(entries)
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00", e)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// refDigestString renders one checker Ref deterministically
// for verdict digests. It must never use %#v on payloads: Go's
// %#v printing stops expanding at a depth limit and emits raw
// pointer addresses for nested interface payloads, which made
// verdict digests differ between identical compiles (probe
// evidence, Phase 9.1c). Every RefPayload concrete type renders
// its identity-bearing fields; unknown types fall back to %T.
func refDigestString(reg *sema.Registry, ref sema.Ref) string {
	switch p := ref.Payload.(type) {
	case *sema.TypeNameRefPayload:
		return "typename:" + p.Target.String()
	case *sema.CallRefPayload:
		s := "call:" + p.Target.String() + ":" + strconv.FormatBool(p.HasTarget) + ":" + strconv.Itoa(int(p.Mode))
		if p.HasResult {
			s += ":r=" + reg.TypeIdentityString(p.Result)
		}
		return s
	case *sema.TupleFieldRefPayload:
		return "tuple:" + p.Tuple.String() + ":" + p.Field + ":" + strconv.Itoa(p.Slot)
	case *sema.GraphRefPayload:
		return "graph:" + p.Target.String() + ":" + strconv.FormatBool(p.Static)
	case *sema.GraphFieldRefPayload:
		return "graphfield:" + p.Target.String() + ":" + p.Field + ":" + strconv.FormatBool(p.Editor)
	case *sema.EntityRefPayload:
		return "entity:" + strconv.FormatBool(p.Global)
	case *sema.EnumValueRefPayload:
		return "enumval:" + p.Enum.String() + ":" + p.Member + ":" + reg.TypeIdentityString(p.Base) + ":" + literalDigestString(p.Value)
	case *sema.LocalRefPayload:
		return "local"
	case *sema.SelfFieldRefPayload:
		return "selffield:" + p.Graph.String() + ":" + p.Field
	case *sema.FuncValueRefPayload:
		return "funcval:" + p.Target.String() + ":" + strconv.Itoa(p.Slot)
	case *sema.EventValueRefPayload:
		return "eventval:" + p.Target.String()
	case *sema.PropertyRefPayload:
		return "prop:" + p.Owner.String() + ":" + p.Member + ":" + strconv.FormatBool(p.Static)
	case *sema.VectorAxisRefPayload:
		return "axis:" + p.Carrier.Name() + ":" + p.Axis.String()
	default:
		return fmt.Sprintf("ref:%T", ref.Payload)
	}
}

func literalDigestString(v dialect.LiteralValue) string {
	dec := func(d dialect.Decimal) string {
		return strconv.FormatBool(d.Neg) + ":" + d.Digits + ":" + strconv.FormatInt(int64(d.Exp), 10)
	}
	switch lit := v.Lit.(type) {
	case *dialect.IntLit:
		return fmt.Sprintf("int:%d:%v:%s:%v", lit.I64, lit.I64OK, dec(lit.Dec), lit.DecOK)
	case *dialect.FloatLit:
		return fmt.Sprintf("float:%v:%v:%s:%v", lit.F64, lit.F64OK, dec(lit.Dec), lit.DecOK)
	case *dialect.ImagLit:
		return "imag"
	case *dialect.StringLit:
		return "str:" + lit.Str
	case *dialect.RuneLit:
		return "rune:" + strconv.Itoa(int(lit.Rune))
	case *dialect.BoolLit:
		return "bool:" + strconv.FormatBool(lit.Bool)
	case *dialect.ColorLit:
		return fmt.Sprintf("color:%d:%v", lit.Color, lit.ColorOK)
	case *dialect.NilLit:
		return "nil"
	default:
		return fmt.Sprintf("lit:%T", v.Lit)
	}
}

// fileVerdictDigest fingerprints one file's checker verdicts:
// node refs (kind + full payload rendering), signatures, field
// types and type positions, in span order. Lower copies
// exactly these verdicts into IR, so equal digests (with equal
// declDigest and source) imply equal lowered IR.
func fileVerdictDigest(reg *sema.Registry, res *sema.CheckResult, path string) string {
	type ent struct {
		start int
		s     string
	}
	var ents []ent
	for node, rv := range res.ByNode {
		sp := node.Span()
		if sp.Path != path {
			continue
		}
		ents = append(ents, ent{sp.StartByte, fmt.Sprintf("n|%v|%s|%s", rv.Ref.Kind, refDigestString(reg, rv.Ref), reg.TypeIdentityString(rv.Type))})
	}
	for node, rs := range res.Sigs {
		sp := node.Span()
		if sp.Path != path {
			continue
		}
		ents = append(ents, ent{sp.StartByte, "sig|" + sigDigest(reg, rs)})
	}
	for fd, rf := range res.Fields {
		sp := fd.Span()
		if sp.Path != path {
			continue
		}
		ents = append(ents, ent{sp.StartByte, "field|" + fd.Name + "|" + reg.TypeIdentityString(rf.Type)})
	}
	for sp, h := range res.TypesBySpan {
		if sp.Path != path {
			continue
		}
		ents = append(ents, ent{sp.StartByte, "type|" + reg.TypeIdentityString(h)})
	}
	sort.Slice(ents, func(i, j int) bool {
		if ents[i].start != ents[j].start {
			return ents[i].start < ents[j].start
		}
		return ents[i].s < ents[j].s
	})
	h := sha256.New()
	for _, e := range ents {
		fmt.Fprintf(h, "%d:%s\x00", e.start, e.s)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func l2CacheKey(gen *toolchain.Generation, path, fileDigest, declD, verdictD string) string {
	return blobstore.DiskCacheKey(
		l2CacheFormatVersion,
		cacheFormatVersion,
		alloc.FormatVersion,
		gen.SemanticDigest.String(),
		strconv.FormatInt(int64(gen.SeedEff()), 10),
		path,
		fileDigest,
		declD,
		verdictD,
	)
}

func fileDigestHex(f source.File) string {
	d := f.Digest
	if d.IsZero() {
		d = sha256.Sum256(f.Bytes)
	}
	return hex.EncodeToString(d[:])
}

// lowerProjectCached lowers the project files, serving
// unchanged files from the L2 cache when enabled. Per-file
// lowering is exactly LowerProject on a one-file slice (the
// lowerer resets frame/module/file per file and rebuilds its
// symbol indexes from the full registry each call), so cached
// and fresh files mix safely; FileID is rebound to the current
// parse numbering on hits. Encode/decode failures degrade to
// misses, never wrong output.
func lowerProjectCached(req Request, project []*ast.File, res *sema.CheckResult, reg *sema.Registry, al *alloc.Allocator) ([]*ir.File, *contract.Bag) {
	if req.Cache == nil {
		return lower.LowerProject(project, res, reg, al)
	}
	bag := &contract.Bag{}
	declD := declDigest(reg, res)
	digests := make(map[string]string, len(req.Files))
	for _, f := range req.Files {
		digests[f.Path] = fileDigestHex(f)
	}
	out := make([]*ir.File, len(project))
	keys := make([]string, len(project))
	var miss []int
	for i, f := range project {
		if f == nil {
			continue
		}
		key := l2CacheKey(req.Generation, f.Path, digests[f.Path], declD, fileVerdictDigest(reg, res, f.Path))
		keys[i] = key
		if raw, ok := req.Cache.Get(key); ok {
			if irf, err := decodeIRFile(raw); err == nil && irf.Path == f.Path {
				irf.FileID = f.FileID
				out[i] = irf
				continue
			}
		}
		miss = append(miss, i)
	}
	if len(miss) > 0 {
		sub := make([]*ast.File, len(miss))
		for j, idx := range miss {
			sub[j] = project[idx]
		}
		lowered, lbag := lower.LowerProject(sub, res, reg, al)
		mergeBag(bag, lbag)
		if len(lowered) != len(miss) {
			// Alignment guard: never guess positions — lower
			// everything fresh (cached entries above are
			// discarded for this compile).
			return lower.LowerProject(project, res, reg, al)
		}
		for j, idx := range miss {
			out[idx] = lowered[j]
			if raw, err := encodeIRFile(lowered[j]); err == nil {
				_ = req.Cache.Put(keys[idx], raw) // best-effort publish
			}
		}
	}
	return out, bag
}
