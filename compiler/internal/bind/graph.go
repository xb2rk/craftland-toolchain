// Package bind owns graph binding and lowering: syntax trees become
// bound IR (internal/ir) and then wire messages, under the allocator
// freeze rules (wave V2-3e-3b). The lowering methods on GraphCtx stay
// here until the emit zone extraction (V2-4), because Go methods
// cannot split across packages; they are marked as lowering at each
// definition site.
package bind

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Index is the bind view of the project index: files, order and the
// declaration registry installed by bundle assembly.
type Index struct {
	Files        map[string]*syntax.FileIndex
	Order        []string
	Declarations *DeclarationRegistry
	// Opcodes is the generation's opcode table (from the dialect
	// descriptor). Zero means unset: opcodes() falls back to the
	// embedded OB56 table for descriptor-less probing paths.
	Opcodes OpcodeTable
	// Carriers is the descriptor-fed carrier registry, or nil for
	// the legacy default table.
	Carriers *carrier.Registry
}

func (i *Index) opcodes() OpcodeTable {
	if i != nil && i.Opcodes.InvokeGraphFunc != 0 {
		return i.Opcodes
	}
	return DefaultOpcodeTable()
}

func (i *Index) carriers() *carrier.Registry {
	if i != nil && i.Carriers != nil {
		return i.Carriers
	}
	return carrier.Table
}

// SyntaxIndex returns the plain syntax project index view.
func (i *Index) SyntaxIndex() *syntax.ProjectIndex {
	if i == nil {
		return nil
	}
	return &syntax.ProjectIndex{Files: i.Files, Order: i.Order}
}

// GraphCtx carries per-graph binding state. Fields are exported
// because the pipeline constructs contexts for probing and witness
// replay; treat them as bind-internal outside this package.
type GraphCtx struct {
	Alloc         *alloc.Allocator
	Editor        *loader.EditorSnapshot
	BS            *loader.BuiltinSymbol
	Idx           *Index
	Unresolved    map[string]bool
	Facts         *alloc.Facts
	File          string // slash rel path
	Display       string // "./Assets/..."
	Owner         string // enclosing graph name
	Platform      string // effective execution target of the graph
	Scope         *ir.ValueScope
	NextSlot      int
	LoopDepth     int
	AsyncContext  bool
	ReturnSource  syntax.SourceType
	Anonymous     *anonymousTable
	TupleDefaults map[*syntax.Decl]bool
	FieldTypes    map[fieldTypeKey]syntax.SourceType
	UsedDerived   map[string]alloc.DerivedType
	TypeOperands  map[*wire.Msg]uint64
	// Opcodes and Carriers are the generation tables this graph
	// binds against. Set from the Index at construction; the
	// carriers() helper falls back to carrier.Table when unset.
	Opcodes  OpcodeTable
	Carriers *carrier.Registry
}

func (c *GraphCtx) carriers() *carrier.Registry {
	if c.Carriers != nil {
		return c.Carriers
	}
	if c.Idx != nil {
		return c.Idx.carriers()
	}
	return carrier.Table
}

type fieldTypeKey struct{ File, Name string }

// Stock appends anonymous functions after the named graph functions.
type anonymousTable struct {
	graph string
	base  int
	funcs []*ir.FunctionIR
}

func (c *GraphCtx) unres(what string) {
	if c.Unresolved == nil {
		c.Unresolved = map[string]bool{}
	}
	c.Unresolved[c.File+":"+what] = true
}

// GraphFacts returns the per-file fact table. A lowering worker owns
// its own table; contexts built only for assembly probing fall back to
// the allocator's table so legacy behavior is unchanged.
func (c *GraphCtx) graphFacts() *alloc.Facts {
	if c.Facts != nil {
		return c.Facts
	}
	if c.Alloc == nil {
		return nil
	}
	return c.Alloc.GraphFacts(c.File)
}

func (c *GraphCtx) recordEnum(op ir.TypedOperand, unqualified bool) {
	if f := c.graphFacts(); f != nil {
		RecordGraphEnum(f, op, unqualified)
	}
}

// Declarations returns the context's declaration registry, building
// one from the index when bundle assembly has not installed it.
func (c *GraphCtx) Declarations() *DeclarationRegistry {
	if c.Idx != nil && c.Idx.Declarations != nil {
		return c.Idx.Declarations
	}
	var editor *loader.EditorSnapshot
	if c.Alloc != nil {
		editor = c.Editor
	}
	return NewDeclarationRegistry(c.SyntaxIndex(), c.BS, editor)
}

// SyntaxIndex returns the plain syntax project index for this context.
func (c *GraphCtx) SyntaxIndex() *syntax.ProjectIndex {
	if c.Idx == nil {
		return nil
	}
	return &syntax.ProjectIndex{Files: c.Idx.Files, Order: c.Idx.Order}
}

// RecordGraphEnum folds one bound operand's enum usage into the
// facts table. It is a free function because Facts lives in the alloc
// package while the operand vocabulary lives in ir.
func RecordGraphEnum(f *alloc.Facts, op ir.TypedOperand, unqualified bool) {
	if f == nil || (op.EnumLocal == 0 && op.ElementEnum == 0) {
		return
	}
	if op.EnumLocal != 0 {
		f.Enums[op.EnumLocal] = true
		// Resolving a bare type name in an expression also records the
		// type load. A declaration annotation or a qualified enum lookup
		// does not go through that stock identifier path.
		if unqualified {
			f.Components[op.EnumLocal] = true
		}
	}
	if op.ElementEnum != 0 && int64(op.ElementEnum) > 0 {
		var value any = op.Enum.Integer
		if op.Enum.IsString {
			value = op.Enum.Str
		}
		if f.Elements[op.ElementEnum] == nil {
			f.Elements[op.ElementEnum] = map[any]bool{}
		}
		f.Elements[op.ElementEnum][value] = true
	}
}

func (c *GraphCtx) scalarDefault(typ string) *wire.Msg {
	return c.carriers().ZeroWire(typ)
}

func (c *GraphCtx) checkPlatform(platform, name, pos string) {
	if platform == "" || c.Platform == "" || platform == c.Platform ||
		c.Alloc == nil || c.Editor == nil || !c.Editor.Contract.EnforcePlatform {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if c.Platform == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	c.unres("Error_" + kind + ":" + name + ":" + pos)
}

func (c *GraphCtx) pos(t *syntax.Node) string {
	if t == nil {
		return c.Display + ":0:0"
	}
	return c.Display + ":" + itoa(t.Line) + ":" + itoa(t.Col)
}

func tokAt(n *syntax.Node) *syntax.Node {
	if n == nil {
		return nil
	}
	if n.Kind == syntax.KindNone {
		return n
	}
	for _, ch := range n.Children {
		if t := tokAt(ch); t != nil {
			return t
		}
	}
	return nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// BoundGraph is one bound .fcg graph awaiting symbol-phase type
// resolution and lowering. The pipeline reads its facts, derived
// table and diagnostics after lowering.
type BoundGraph struct {
	File         string
	Decl         *syntax.Decl
	GID          string
	Platform     string
	Invalid      bool
	Fields       []BoundGraphField
	Functions    []*ir.FunctionIR
	Listeners    []*ir.FunctionIR
	Facts        *alloc.Facts
	Unresolved   map[string]bool
	Derived      map[string]alloc.DerivedType
	TypeOperands map[*wire.Msg]uint64
}

// BoundGraphField is one bound graph field declaration.
type BoundGraphField struct {
	Name       string
	Typ        string
	Pos        string
	TypSource  syntax.SourceType
	HasInit    bool
	Bound      bool
	Compatible bool
	Value      ir.TypedOperand
	StorageID  uint64
}

func (f *BoundGraphField) initialOperand() *ir.TypedOperand {
	if f.HasInit && f.Bound && f.Compatible && !f.Value.IsNil {
		return &f.Value
	}
	return nil
}

func graphRegistrationID(file string) string {
	// Stock GraphID is base64 of "./Assets/..." style path with the
	// namespace prefix. Canonical comparison keys graphs by path, so a
	// stable synthetic ID derived from the display path is sufficient
	// for this slice; manifest generation will adopt the stock formula.
	return "own://" + displayPath(file)
}

// CandidateGraphID returns the graph ID for file: the editor blob ID
// when an editor snapshot is present, else the synthetic registration.
func CandidateGraphID(file string, editor *loader.EditorSnapshot) (string, error) {
	if editor != nil {
		return editor.BlobID(file)
	}
	return graphRegistrationID(file), nil
}

func graphDeclareValue(gd *syntax.Decl) uint64 {
	// Stock uses the server flags when the platform decorator is omitted.
	v := uint64(12)
	if gd.IsStatic {
		v += 1
	}
	if gd.Platform != "client" {
		v += 8
	}
	return v
}

func displayPath(file string) string {
	if len(file) >= 7 && file[:7] == "Assets/" {
		return "./" + file
	}
	return "./Assets/" + file
}
