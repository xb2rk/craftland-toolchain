package sema_test

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// sema-element-enum red tests. Semantics: V1 bind/enums.go
// bindEnum + bind/element_enums.go required/resolve (audit
// 15.23): member decode validity (single carrier class,
// duplicate names reject), element-backed requests collected
// deduped+sorted, reviewed values fail closed when missing.

func enumMember(name, text string, kind ast.LiteralKind) ast.EnumMember {
	dk := dialect.LitInt
	switch kind {
	case ast.LitString:
		dk = dialect.LitString
	case ast.LitColor:
		dk = dialect.LitColor
	case ast.LitFloat:
		dk = dialect.LitFloat
	case ast.LitRune:
		dk = dialect.LitRune
	case ast.LitBool:
		dk = dialect.LitBool
	}
	return ast.EnumMember{Name: name, Value: &ast.LiteralExpr{
		Kind:  kind,
		Text:  text,
		Value: ast.ParseLiteralValue(dk, text, false),
	}}
}

func enumDecl(name string, element string, members ...ast.EnumMember) *ast.EnumDecl {
	d := &ast.EnumDecl{
		Name: ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: name}},
	}
	if element != "" {
		d.Decorators = []ast.Decorator{{
			Kind: ast.DecoratorElement,
			Type: &ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: element}},
		}}
	}
	d.Members = members
	return d
}

func enumRegistry(t *testing.T) (*sema.Registry, sema.Module) {
	t.Helper()
	project := &ast.File{Path: "project/E.fcc", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
	}, HeaderDecls: []ast.Decl{
		enumDecl("Mood", "string",
			enumMember("Calm", `"calm"`, ast.LitString),
			enumMember("Bright", `"bright"`, ast.LitString)),
		enumDecl("PlainRank", "",
			enumMember("Bronze", "0", ast.LitInt),
			enumMember("Silver", "1", ast.LitInt)),
		enumDecl("Dup", "",
			enumMember("A", "0", ast.LitInt),
			enumMember("A", "1", ast.LitInt)),
		enumDecl("Mixed", "",
			enumMember("A", `"a"`, ast.LitString),
			enumMember("B", "1", ast.LitInt)),
		// Bare members (no literals): V1 EnumCarrierKind skips
		// empty InitText and defaults the carrier to int.
		enumDecl("BareProto", "",
			ast.EnumMember{Name: "None"},
			ast.EnumMember{Name: "DataUpdate"}),
	}}
	builtin := &ast.File{Path: "Lib.fcc", HeaderDecls: []ast.Decl{
		enumDecl("VFXType", "int",
			enumMember("FrozenGrenade", "7", ast.LitInt),
			enumMember("Sparkle", "9", ast.LitInt)),
		enumDecl("NoElement", "",
			enumMember("Plain", "0", ast.LitInt)),
	}}
	reg := sema.Build([]*ast.File{project}, []*ast.File{builtin}, nil, nil)
	return reg, reg.SourceModule("project/E.fcc")
}

func TestResolveEnumItem(t *testing.T) {
	reg, from := enumRegistry(t)

	got, ok := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	if !ok || got.Name != "Calm" || got.Enum.Name != "Mood" || got.Enum.Kind != sema.KindEnum {
		t.Fatalf("Mood.Calm = %+v/%v", got, ok)
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinString {
		t.Errorf("Mood base carrier = %v, want string (element decorator)", c)
	}
	got, ok = reg.ResolveEnumItem(from, "PlainRank", "Silver", false)
	if !ok {
		t.Fatalf("PlainRank.Silver must resolve")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinInt {
		t.Errorf("PlainRank base = %v, want inferred int", c)
	}
	if _, ok := reg.ResolveEnumItem(from, "Mood", "Nope", false); ok {
		t.Errorf("unknown member must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Nope", "Calm", false); ok {
		t.Errorf("unknown enum must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Dup", "A", false); ok {
		t.Errorf("duplicate member names must reject")
	}
	if _, ok := reg.ResolveEnumItem(from, "Mixed", "A", false); ok {
		t.Errorf("mixed-carrier enum must reject decode")
	}
	got, ok = reg.ResolveEnumItem(from, "BareProto", "DataUpdate", false)
	if !ok {
		t.Fatalf("bare-member enum must resolve (V1 EnumCarrierKind default int)")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinInt {
		t.Errorf("bare-member base = %v, want default int", c)
	}
	if n, nok := got.Value.Int64(); got.Value.Kind != dialect.LitInt || !nok || n != 1 {
		t.Errorf("bare-member value = %+v, want sequential int 1", got.Value)
	}
	// Shadowed head name rejects (V1 bindEnum local shadow).
	if _, ok := reg.ResolveEnumItem(from, "Mood", "Calm", true); ok {
		t.Errorf("shadowed enum head must reject")
	}
	// Builtin enum with prelude=false in bindEnum path: project
	// enum first; builtin resolves when visible via fallback in
	// ResolveEnumItem's builtin attempt (prelude=false there is
	// V1 bindEnum's External(...,false) after visibleDecl fails).
	got, ok = reg.ResolveEnumItem(from, "VFXType", "Sparkle", false)
	if !ok || got.ElementBacked != true {
		t.Errorf("builtin VFXType.Sparkle = %+v/%v, want element-backed", got, ok)
	}
}

func TestRequiredElementEnums(t *testing.T) {
	reg, from := enumRegistry(t)
	reqs := reg.RequiredElementEnums(from, []string{
		"VFXType.FrozenGrenade",
		"VFXType.Sparkle",
		"VFXType.FrozenGrenade", // dup dedupes
		"NoElement.Plain",       // no element decorator: skip
		"VFXType.Missing",       // not a declared member: skip
		"NotAnEnum.X",
		"nodot",
		"VFXType.bad-ident",
	})
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v, want 2", reqs)
	}
	if reqs[0].Key() != "VFXType.FrozenGrenade" || reqs[1].Key() != "VFXType.Sparkle" {
		t.Errorf("sorted keys = %q %q", reqs[0].Key(), reqs[1].Key())
	}
	if reqs[0].Library != "Lib.fcc" {
		t.Errorf("library = %q, want Lib.fcc", reqs[0].Library)
	}
}

func TestResolveElementEnumValues(t *testing.T) {
	reg, from := enumRegistry(t)
	reqs := reg.RequiredElementEnums(from, []string{"VFXType.FrozenGrenade", "VFXType.Sparkle"})
	vals := map[string]sema.ElementEnumValue{
		"VFXType.FrozenGrenade": {Integer: 42},
	}
	out, missing := sema.ResolveElementEnumValues(reqs, vals)
	if len(missing) != 1 || missing[0] != "VFXType.Sparkle" {
		t.Fatalf("missing = %v, want [VFXType.Sparkle]", missing)
	}
	if out["VFXType.FrozenGrenade"].Integer != 42 || out["VFXType.FrozenGrenade"].Name != "FrozenGrenade" {
		t.Errorf("resolved = %+v", out["VFXType.FrozenGrenade"])
	}
	// Zero-value entries count as missing (V1 rule).
	out2, missing2 := sema.ResolveElementEnumValues(reqs, map[string]sema.ElementEnumValue{
		"VFXType.FrozenGrenade": {},
		"VFXType.Sparkle":       {Str: "s", IsString: true},
	})
	if len(missing2) != 1 || missing2[0] != "VFXType.FrozenGrenade" {
		t.Errorf("zero-value missing = %v out=%+v", missing2, out2)
	}
}

func TestElementEnumRecorder(t *testing.T) {
	reg, from := enumRegistry(t)
	rec := sema.NewElementEnumRecorder()
	got, ok := reg.ElementEnumItem(rec, from, "VFXType", "Sparkle", false)
	if !ok || !got.ElementBacked {
		t.Fatalf("recorded item = %+v/%v", got, ok)
	}
	// Non-element enum does not record.
	if _, ok := reg.ElementEnumItem(rec, from, "Mood", "Calm", false); !ok {
		t.Fatalf("Mood.Calm must resolve")
	}
	reqs := rec.Requests()
	if len(reqs) != 1 || reqs[0].Key() != "VFXType.Sparkle" {
		t.Fatalf("recorded requests = %+v, want only VFXType.Sparkle", reqs)
	}
}

// TestCheckerEditorEnumValue pins V1 bindEditorEnum: an
// editor-generated enum member (bare members in EditorGenLib,
// values only in EditorGenSymbol.json) resolves through the
// snapshot, ahead of project/builtin binding, unless a project
// enum of the same name is visible (V1 Alloc.Types guard).
func TestCheckerEditorEnumValue(t *testing.T) {
	editorSrc := `
[element string]
enum EResUI {
    DialogBox
    Home
}
[element int]
enum EResKey {
    BackpackV2
    Wallet
}
`
	graphSrc := `
import "EditorGenLib.fcc" as EditorLib

static graph G {
  func PickUI() EResUI {
    return EResUI.DialogBox
  }
  func PickKey() EResKey {
    return EResKey.BackpackV2
  }
  func Bad() EResUI {
    return EResUI.Nope
  }
}
`
	bag := &contract.Bag{}
	ef := parser.ParseFile(source.File{ID: 1, Path: "EditorGenLib.fcc", Bytes: []byte(editorSrc)}, bag)
	gf := parser.ParseFile(source.File{ID: 2, Path: "Assets/G.fcg", Bytes: []byte(graphSrc)}, bag)
	if ef == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	ed := &toolchain.EditorSnapshot{Enums: map[string]map[string]toolchain.EditorEnumValue{
		"EditorGenLib.fcc\x00EResUI": {
			"DialogBox": {Name: "DialogBox", Str: "", IsString: true},
			"Home":      {Name: "Home", Str: "", IsString: true},
		},
		"EditorGenLib.fcc\x00EResKey": {
			"BackpackV2": {Name: "BackpackV2", Integer: 7},
			"Wallet":     {Name: "Wallet", Integer: 9},
		},
	}}
	reg := sema.Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := sema.CheckProgram(reg, []*ast.File{gf}, sema.PlatformGate{})
	var unresolved []contract.Diagnostic
	for _, d := range res.Diags.Items() {
		if d.Rule == sema.RuleSemaUnresolvedName {
			unresolved = append(unresolved, d)
		}
	}
	// Only the deliberately bad member may stay unresolved.
	if len(unresolved) != 1 {
		t.Fatalf("unresolved diags = %v, want exactly EResUI.Nope", res.Diags.Items())
	}
	found := map[string]*sema.EnumValueRefPayload{}
	walkNodes(gf, func(n ast.Node) {
		r, ok := res.ByNode[n]
		if !ok || !r.HasRef || r.Ref.Kind != sema.RefEnumValue {
			return
		}
		p := r.Ref.Payload.(*sema.EnumValueRefPayload)
		found[p.Enum.Name+"."+p.Member] = p
	})
	ui, ok := found["EResUI.DialogBox"]
	if !ok {
		t.Fatalf("EResUI.DialogBox did not resolve to an enum ref (refs=%v)", found)
	}
	if ui.Enum.Origin != sema.OriginEditor {
		t.Errorf("EResUI origin = %v, want editor", ui.Enum.Origin)
	}
	if ui.Value.Kind != dialect.LitString || ui.Value.StrVal() != "" {
		t.Errorf("EResUI.DialogBox value = %+v, want snapshot string %q", ui.Value, "")
	}
	if c, isSc := scalarCarrierOfT(ui.Base); !isSc || c != dialect.BuiltinString {
		t.Errorf("EResUI base = %v, want string", c)
	}
	key, ok := found["EResKey.BackpackV2"]
	if !ok {
		t.Fatalf("EResKey.BackpackV2 did not resolve (refs=%v)", found)
	}
	if n, nok := key.Value.Int64(); key.Value.Kind != dialect.LitInt || !nok || n != 7 {
		t.Errorf("EResKey.BackpackV2 value = %+v, want snapshot integer 7", key.Value)
	}
	if c, isSc := scalarCarrierOfT(key.Base); !isSc || c != dialect.BuiltinInt {
		t.Errorf("EResKey base = %v, want int", c)
	}
	// Registry built without a snapshot: editor members must
	// not resolve from the bare-member declaration alone.
	regNil := sema.Build([]*ast.File{gf}, nil, []*ast.File{ef}, nil)
	resNil := sema.CheckProgram(regNil, []*ast.File{gf}, sema.PlatformGate{})
	nilUnresolved := 0
	for _, d := range resNil.Diags.Items() {
		if d.Rule == sema.RuleSemaUnresolvedName {
			nilUnresolved++
		}
	}
	if nilUnresolved != 3 {
		t.Errorf("nil snapshot unresolved = %d, want 3 (both editor enums + bad member)", nilUnresolved)
	}
}

// TestEditorEnumElementAssignability pins V1
// declarationValueAssignable's element branch: an editor enum
// value assigns to its [element T] define type (census shape:
// EResUIDailyLoginUI —[element CustomUIWidgetID]—>
// GetCustomUIWidget(..., CustomUIWidgetID), 236 PVZ diags).
func TestEditorEnumElementAssignability(t *testing.T) {
	builtinSrc := `
define WidgetID : object
func TakeID(id WidgetID) int
`
	editorSrc := `
[element WidgetID]
enum EResUI {
    DialogBox
}
`
	graphSrc := `
import "EditorGenLib.fcc" as EditorLib

static graph G {
  func Pick() int {
    return TakeID(EResUI.DialogBox)
  }
}
`
	bag := &contract.Bag{}
	bf := parser.ParseFile(source.File{ID: 1, Path: "Lib.fcc", Bytes: []byte(builtinSrc)}, bag)
	ef := parser.ParseFile(source.File{ID: 2, Path: "EditorGenLib.fcc", Bytes: []byte(editorSrc)}, bag)
	gf := parser.ParseFile(source.File{ID: 3, Path: "Assets/G.fcg", Bytes: []byte(graphSrc)}, bag)
	if bf == nil || ef == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	ed := &toolchain.EditorSnapshot{Enums: map[string]map[string]toolchain.EditorEnumValue{
		"EditorGenLib.fcc\x00EResUI": {
			"DialogBox": {Name: "DialogBox", Str: "Editor_Gen_Resource_UI_DialogBox", IsString: true},
		},
	}}
	reg := sema.Build([]*ast.File{gf}, []*ast.File{bf}, []*ast.File{ef}, ed)
	res := sema.CheckProgram(reg, []*ast.File{gf}, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("editor enum element assignability diags: %v", res.Diags.Items())
	}
}

// TestEditorEnumDeclaredValues pins positive-ID editor enums:
// EditorGenSymbol.json carries Items=[] for them (values live
// as literals in EditorGenLib.fcc, e.g. PVZ EResKeySprite
// UNKNOWN = "UNKNOWN"). Snapshot binding misses, so the
// registry must resolve the editor declaration itself —
// project, then editor, then builtin (V1 enumElementType).
func TestEditorEnumDeclaredValues(t *testing.T) {
	editorSrc := `
enum EResKeySprite {
    BOX = "BOX"
    UNKNOWN = "UNKNOWN"
}
`
	graphSrc := `
import "EditorGenLib.fcc" as EditorLib

static graph G {
  func Pick() EResKeySprite {
    return EResKeySprite.UNKNOWN
  }
  func Name() string {
    return EResKeySprite.BOX as string
  }
}
`
	bag := &contract.Bag{}
	ef := parser.ParseFile(source.File{ID: 1, Path: "EditorGenLib.fcc", Bytes: []byte(editorSrc)}, bag)
	gf := parser.ParseFile(source.File{ID: 2, Path: "Assets/G.fcg", Bytes: []byte(graphSrc)}, bag)
	if ef == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	ed := &toolchain.EditorSnapshot{Enums: map[string]map[string]toolchain.EditorEnumValue{}}
	reg := sema.Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := sema.CheckProgram(reg, []*ast.File{gf}, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("editor declared enum diags: %v", res.Diags.Items())
	}
}

func TestRefEnumValuePayload(t *testing.T) {
	reg, from := enumRegistry(t)
	got, _ := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	ref := sema.NewEnumValueRef(got.Enum, got.Name, got.Base, got.Value)
	if ref.Kind != sema.RefEnumValue || !ref.Validate() {
		t.Fatalf("enum ref = %+v", ref)
	}
	p := ref.Payload.(*sema.EnumValueRefPayload)
	if p.Member != "Calm" || p.Enum != got.Enum {
		t.Fatalf("payload = %+v", p)
	}
	if sema.RefEnumValue.String() != "enum_value" {
		t.Errorf("RefEnumValue.String() = %q", sema.RefEnumValue.String())
	}
}
