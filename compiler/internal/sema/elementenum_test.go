package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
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

func enumRegistry(t *testing.T) (*Registry, Module) {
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
	reg := Build([]*ast.File{project}, []*ast.File{builtin}, nil, nil)
	return reg, reg.SourceModule("project/E.fcc")
}

func TestResolveEnumItem(t *testing.T) {
	reg, from := enumRegistry(t)

	got, ok := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	if !ok || got.Name != "Calm" || got.Enum.Name != "Mood" || got.Enum.Kind != KindEnum {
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
	// Duplicate member names decode in stock and an operand
	// takes the FIRST member's value (stock probe 2026-12-30:
	// Mood { Calm = 1, Calm = 2 } compiles; Calm operand = 1).
	if gotDup, ok := reg.ResolveEnumItem(from, "Dup", "A", false); !ok {
		t.Errorf("duplicate member names must resolve to the first member (stock)")
	} else if n, nok := gotDup.Value.Int64(); !nok || n != 0 {
		t.Errorf("duplicate member A value = %v (nok=%v), want first member 0", gotDup.Value, nok)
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

// TestResolveEnumItemImplicitTableValues pins the operand-value
// half of V1 bindEnum: for builtin element-backed enums the
// recorded operand value is the reviewed implicit value from
// the dialect table (stock StdLibrary emits bare members whose
// values live in the item/element table), NOT the sequential
// member index. Table miss fails closed when a table is
// attached; without a table the sequential fallback remains
// (hand-built test registries).
func TestResolveEnumItemImplicitTableValues(t *testing.T) {
	project := &ast.File{Path: "project/P.fcc", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
	}}
	builtin := &ast.File{Path: "Lib.fcc", HeaderDecls: []ast.Decl{
		enumDecl("ItemIDType", "int",
			ast.EnumMember{Name: "DefaultFist"},
			ast.EnumMember{Name: "Kar98K"},
			ast.EnumMember{Name: "USP"}),
		enumDecl("FxStringID", "string",
			ast.EnumMember{Name: "Alpha"},
			ast.EnumMember{Name: "Beta"}),
	}}
	build := func() (*Registry, Module) {
		reg := Build([]*ast.File{project}, []*ast.File{builtin}, nil, nil)
		return reg, reg.SourceModule("project/P.fcc")
	}

	// No table attached: sequential fallback (bare member 0).
	reg, from := build()
	got, ok := reg.ResolveEnumItem(from, "ItemIDType", "DefaultFist", false)
	if !ok {
		t.Fatalf("DefaultFist must resolve without table")
	}
	if n, _ := got.Value.Int64(); n != 0 {
		t.Errorf("no-table DefaultFist = %d, want sequential 0", n)
	}

	reg, from = build()
	reg.AttachImplicitEnums(map[string]dialect.ImplicitEnumValue{
		"ItemIDType.DefaultFist": {Name: "DefaultFist", Integer: 1},
		"ItemIDType.USP":         {Name: "USP", Integer: 3},
		"FxStringID.Beta":        {Name: "Beta", Str: "WS_BETA", IsString: true},
	})
	got, ok = reg.ResolveEnumItem(from, "ItemIDType", "DefaultFist", false)
	if !ok || got.Value.Kind != dialect.LitInt {
		t.Fatalf("DefaultFist = %+v/%v", got, ok)
	}
	if n, _ := got.Value.Int64(); n != 1 {
		t.Errorf("DefaultFist value = %d, want reviewed implicit 1 (not sequential 0)", n)
	}
	got, ok = reg.ResolveEnumItem(from, "ItemIDType", "USP", false)
	if !ok {
		t.Fatalf("USP must resolve")
	}
	if n, _ := got.Value.Int64(); n != 3 {
		t.Errorf("USP value = %d, want reviewed implicit 3 (not sequential 2)", n)
	}
	got, ok = reg.ResolveEnumItem(from, "FxStringID", "Beta", false)
	if !ok || got.Value.Kind != dialect.LitString || got.Value.StrVal() != "WS_BETA" {
		t.Errorf("FxStringID.Beta = %+v/%v, want string WS_BETA", got, ok)
	}
	// Table attached but member missing: fail closed (V1
	// ResolveElementEnums error analogue), never sequential.
	if _, ok := reg.ResolveEnumItem(from, "ItemIDType", "Kar98K", false); ok {
		t.Errorf("Kar98K missing from attached table must fail closed")
	}
	// Non-element-backed builtin enum untouched by table.
	reg2, from2 := enumRegistry(t)
	reg2.AttachImplicitEnums(map[string]dialect.ImplicitEnumValue{})
	got, ok = reg2.ResolveEnumItem(from2, "NoElement", "Plain", false)
	if !ok {
		t.Fatalf("NoElement.Plain must resolve")
	}
	if n, _ := got.Value.Int64(); n != 0 {
		t.Errorf("NoElement.Plain = %d, want declared 0", n)
	}
}

func TestRequiredElementEnums(t *testing.T) {
	reg, from := enumRegistry(t)
	reqs := reg.requiredElementEnums(from, []string{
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
	reqs := reg.requiredElementEnums(from, []string{"VFXType.FrozenGrenade", "VFXType.Sparkle"})
	vals := map[string]ElementEnumValue{
		"VFXType.FrozenGrenade": {Integer: 42},
	}
	out, missing := resolveElementEnumValues(reqs, vals)
	if len(missing) != 1 || missing[0] != "VFXType.Sparkle" {
		t.Fatalf("missing = %v, want [VFXType.Sparkle]", missing)
	}
	if out["VFXType.FrozenGrenade"].Integer != 42 || out["VFXType.FrozenGrenade"].Name != "FrozenGrenade" {
		t.Errorf("resolved = %+v", out["VFXType.FrozenGrenade"])
	}
	// Zero-value entries count as missing (V1 rule).
	out2, missing2 := resolveElementEnumValues(reqs, map[string]ElementEnumValue{
		"VFXType.FrozenGrenade": {},
		"VFXType.Sparkle":       {Str: "s", IsString: true},
	})
	if len(missing2) != 1 || missing2[0] != "VFXType.FrozenGrenade" {
		t.Errorf("zero-value missing = %v out=%+v", missing2, out2)
	}
}

func TestElementEnumRecorder(t *testing.T) {
	reg, from := enumRegistry(t)
	rec := NewElementEnumRecorder()
	got, ok := reg.elementEnumItem(rec, from, "VFXType", "Sparkle", false)
	if !ok || !got.ElementBacked {
		t.Fatalf("recorded item = %+v/%v", got, ok)
	}
	// Non-element enum does not record.
	if _, ok := reg.elementEnumItem(rec, from, "Mood", "Calm", false); !ok {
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
	reg := Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	var unresolved []contract.Diagnostic
	for _, d := range res.Diags.Items() {
		if d.Rule == RuleSemaUnresolvedName {
			unresolved = append(unresolved, d)
		}
	}
	// Only the deliberately bad member may stay unresolved.
	if len(unresolved) != 1 {
		t.Fatalf("unresolved diags = %v, want exactly EResUI.Nope", res.Diags.Items())
	}
	found := map[string]*EnumValueRefPayload{}
	walkNodes(gf, func(n ast.Node) {
		r, ok := res.ByNode[n]
		if !ok || !r.HasRef || r.Ref.Kind != RefEnumValue {
			return
		}
		p := r.Ref.Payload.(*EnumValueRefPayload)
		found[p.Enum.Name+"."+p.Member] = p
	})
	ui, ok := found["EResUI.DialogBox"]
	if !ok {
		t.Fatalf("EResUI.DialogBox did not resolve to an enum ref (refs=%v)", found)
	}
	if ui.Enum.Origin != OriginEditor {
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
	regNil := Build([]*ast.File{gf}, nil, []*ast.File{ef}, nil)
	resNil := CheckProgram(regNil, []*ast.File{gf}, PlatformGate{})
	nilUnresolved := 0
	for _, d := range resNil.Diags.Items() {
		if d.Rule == RuleSemaUnresolvedName {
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
	reg := Build([]*ast.File{gf}, []*ast.File{bf}, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("editor enum element assignability diags: %v", res.Diags.Items())
	}
}

// TestEditorEnumIntOverDefineValue pins the PVZ
// EResUIDailyLoginUI shape: [element CustomUIWidgetID] where
// the element type is a builtin define over AssetConfigID and
// the snapshot carries integer values. The operand ref must
// carry the snapshot integer (319), not the bare member's
// sequential index (0).
func TestEditorEnumIntOverDefineValue(t *testing.T) {
	builtinSrc := `
define WidgetID : AssetConfigID
func TakeID(id WidgetID) int
`
	editorSrc := `
[element WidgetID]
enum EResUI {
    DialogBox
    Home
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
			"DialogBox": {Name: "DialogBox", Integer: 319},
			"Home":      {Name: "Home", Integer: 320},
		},
	}}
	reg := Build([]*ast.File{gf}, []*ast.File{bf}, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	var payload *EnumValueRefPayload
	walkNodes(gf, func(n ast.Node) {
		r, ok := res.ByNode[n]
		if ok && r.HasRef && r.Ref.Kind == RefEnumValue {
			payload = r.Ref.Payload.(*EnumValueRefPayload)
		}
	})
	if payload == nil {
		t.Fatalf("EResUI.DialogBox did not resolve to an enum ref")
	}
	if n, ok := payload.Value.Int64(); !ok || n != 319 {
		t.Errorf("EResUI.DialogBox value = %+v, want snapshot integer 319", payload.Value)
	}
}

// TestEditorEnumCast pins editor-enum cast acceptance for
// decl-backed bare enums whose values live only in the
// snapshot (stock probes 2026-12-30 on real PVZ EResCSV:
// string and int runtime values cast cleanly). Snapshot-only
// enums (no parsed decl) stay unresolvable as types, matching
// stock TypeUndefined.
func TestEditorEnumCast(t *testing.T) {
	editorSrc := `
[element string]
enum EResCSV {
    ActiveSkillData
    BossData
}
`
	graphSrc := `
import "EditorGenLib.fcc" as EditorLib

graph Main {
  func FromString(s string) EResCSV { return s as EResCSV }
  func FromInt(x int) EResCSV { return x as EResCSV }
  func Member() EResCSV { return EResCSV.ActiveSkillData }
}
`
	bag := &contract.Bag{}
	ef := parser.ParseFile(source.File{ID: contract.FileID(1), Path: "EditorGenLib.fcc", Bytes: []byte(editorSrc)}, bag)
	gf := parser.ParseFile(source.File{ID: contract.FileID(2), Path: "Assets/Main.fcg", Bytes: []byte(graphSrc)}, bag)
	if ef == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	ed := &toolchain.EditorSnapshot{Enums: map[string]map[string]toolchain.EditorEnumValue{
		"EditorGenLib.fcc\x00EResCSV": {
			"ActiveSkillData": {Name: "ActiveSkillData", Str: "u61z4Fw9.active", IsString: true},
			"BossData":        {Name: "BossData", Str: "u61z4Fw9.boss", IsString: true},
		},
	}}
	reg := Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("editor enum cast diags: %v", res.Diags.Items())
	}
	// Snapshot-only enum (no decl anywhere) must not resolve.
	if _, ok := reg.ResolveType(reg.SourceModule("Assets/Main.fcg"), ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "SnapOnly"}}); ok {
		t.Error("snapshot-only enum name must not resolve as a type (stock TypeUndefined)")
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
	reg := Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("editor declared enum diags: %v", res.Diags.Items())
	}
}

func TestRefEnumValuePayload(t *testing.T) {
	reg, from := enumRegistry(t)
	got, _ := reg.ResolveEnumItem(from, "Mood", "Calm", false)
	ref := NewEnumValueRef(got.Enum, got.Name, got.Base, got.Value, false)
	if ref.Kind != RefEnumValue || !ref.Validate() {
		t.Fatalf("enum ref = %+v", ref)
	}
	p := ref.Payload.(*EnumValueRefPayload)
	if p.Member != "Calm" || p.Enum != got.Enum {
		t.Fatalf("payload = %+v", p)
	}
	if RefEnumValue.String() != "enum_value" {
		t.Errorf("RefEnumValue.String() = %q", RefEnumValue.String())
	}
}

// TestResolveEnumItemBoolFloatVectorCarriers pins stock enum
// carrier acceptance (probe 2026-12-30, stock dac143): bool,
// float and vector-literal members resolve with their literal
// carriers (Toggle->bool, [element float] Weight->float,
// Offset->Vector2), while a bare member in a non-int enum is
// an int-type mismatch (stock Error_EnumElementTypeMismatch:
// "expected float/string, actually int") and all-bare enums
// stay sequential int.
func TestResolveEnumItemBoolFloatVectorCarriers(t *testing.T) {
	floatLit := func(text string) *ast.LiteralExpr {
		return &ast.LiteralExpr{Kind: ast.LitFloat, Text: text,
			Value: ast.ParseLiteralValue(dialect.LitFloat, text, false)}
	}
	project := &ast.File{Path: "project/E.fcc", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
	}}
	builtin := &ast.File{Path: "Lib.fcc", HeaderDecls: []ast.Decl{
		enumDecl("Toggle", "",
			enumMember("Off", "false", ast.LitBool),
			enumMember("On", "true", ast.LitBool)),
		enumDecl("Weight", "float",
			enumMember("Half", "0.5", ast.LitFloat),
			enumMember("Full", "1.0", ast.LitFloat)),
		enumDecl("Offset", "",
			ast.EnumMember{Name: "Ahead", Value: &ast.VectorLitExpr{
				Head:  "Vector2",
				Elems: []ast.Expr{floatLit("1.0"), floatLit("2.0")},
			}}),
		enumDecl("BareStringMix", "",
			enumMember("A", `"x"`, ast.LitString),
			ast.EnumMember{Name: "B"}),
		enumDecl("AllBare", "",
			ast.EnumMember{Name: "Lo"},
			ast.EnumMember{Name: "Hi"}),
	}}
	reg := Build([]*ast.File{project}, []*ast.File{builtin}, nil, nil)
	from := reg.SourceModule("project/E.fcc")

	got, ok := reg.ResolveEnumItem(from, "Toggle", "On", false)
	if !ok {
		t.Fatalf("Toggle.On must resolve (stock accepts bool enums)")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinBool {
		t.Errorf("Toggle base = %v, want bool carrier", c)
	}
	if got.Value.Kind != dialect.LitBool || !got.Value.BoolVal() {
		t.Errorf("Toggle.On value = %+v, want LitBool true", got.Value)
	}
	got, ok = reg.ResolveEnumItem(from, "Weight", "Full", false)
	if !ok {
		t.Fatalf("Weight.Full must resolve (stock accepts float enums)")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinFloat {
		t.Errorf("Weight base = %v, want float carrier", c)
	}
	if got.Value.Kind != dialect.LitFloat {
		t.Errorf("Weight.Full value kind = %v, want LitFloat", got.Value.Kind)
	} else if f, ok := got.Value.Float64(); !ok || f != 1.0 {
		t.Errorf("Weight.Full value = %v,%v, want 1.0", f, ok)
	}
	got, ok = reg.ResolveEnumItem(from, "Offset", "Ahead", false)
	if !ok {
		t.Fatalf("Offset.Ahead must resolve (stock accepts vector enums)")
	}
	if c, isSc := scalarCarrierOfT(got.Base); !isSc || c != dialect.BuiltinVector2 {
		t.Errorf("Offset base = %v, want Vector2 carrier", c)
	}
	if got.Value.Kind != dialect.LitVector2 {
		t.Errorf("Offset.Ahead value kind = %v, want LitVector2", got.Value.Kind)
	} else if comps, ok := got.Value.Vector2Val(); !ok || comps != [2]float64{1, 2} {
		t.Errorf("Offset.Ahead comps = %v,%v, want [1 2]", comps, ok)
	}
	if _, ok := reg.ResolveEnumItem(from, "BareStringMix", "B", false); ok {
		t.Errorf("bare member in string enum must reject (stock: bare votes int, mismatch)")
	}
	got, ok = reg.ResolveEnumItem(from, "AllBare", "Hi", false)
	if !ok {
		t.Fatalf("all-bare enum must resolve as sequential int")
	}
	if n, _ := got.Value.Int64(); n != 1 {
		t.Errorf("AllBare.Hi = %d, want sequential 1", n)
	}
}

// TestCheckerEnumDeclDecodeGate pins stock declaration-level
// enum validation (probe 2026-12-30): a project enum whose
// members do not decode uniformly (bare member voting int in
// a string enum) or whose literal carrier mismatches its
// [element T] carrier ([element Type] with int members) is
// rejected at the declaration even when never used; builtin
// tier enums (stock-generated, e.g. BuiltInUIType) are not
// subject to the project header check.
func TestCheckerEnumDeclDecodeGate(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	cases := []struct {
		name       string
		lib        string
		wantReject bool
	}{
		{"bare-in-string", `
enum S {
  A = "x"
  B
}
`, true},
		{"element-type-int-members", `
[element Type]
enum ScreenKind {
  Home = 7
  Away = 9
}
`, true},
		{"element-float-float-members", `
[element float]
enum Weight {
  Half = 0.5
  Full = 1.0
}
`, false},
		{"all-bare-int", `
enum Proto {
  Lo
  Hi
}
`, false},
		{"mixed-int-string", `
enum Mixed {
  A = 1
  B = "x"
}
`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lib := parse(1, "Assets/Lib.fcc", tc.lib)
			main := parse(2, "Assets/Main.fcg", `
[platform_server]
graph Main {
}
`)
			files := []*ast.File{main, lib}
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want declaration rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}

// TestTypeIDsEditorEnumDeclaredWire pins the declared
// projection for editor enums (probe 2026-12-30, fishit
// FishTuple.Rarity / PVZ EResKeySprite): TypeProp.Type in
// stock assembly is the editor enum's snapshot ID (503442),
// not its element pin; storage stays the element carrier.
func TestTypeIDsEditorEnumDeclaredWire(t *testing.T) {
	editorSrc := `
enum EResKeySprite {
    UNKNOWN = "UNKNOWN"
}
`
	graphSrc := `
import "EditorGenLib.fcc" as EditorLib

static graph G {
  func Pick() EResKeySprite { return EResKeySprite.UNKNOWN }
}
`
	bag := &contract.Bag{}
	ef := parser.ParseFile(source.File{ID: contract.FileID(1), Path: "EditorGenLib.fcc", Bytes: []byte(editorSrc)}, bag)
	gf := parser.ParseFile(source.File{ID: contract.FileID(2), Path: "Assets/G.fcg", Bytes: []byte(graphSrc)}, bag)
	if ef == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	ed := &toolchain.EditorSnapshot{
		EnumIDs: map[string]dialect.ID{"EResKeySprite": 503442},
		Enums:   map[string]map[string]toolchain.EditorEnumValue{},
	}
	reg := Build([]*ast.File{gf}, nil, []*ast.File{ef}, ed)
	res := CheckProgram(reg, []*ast.File{gf}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("diags: %v", res.Diags.Items())
	}
	h, ok := reg.ResolveType(reg.SourceModule("Assets/G.fcg"), ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "EResKeySprite"}})
	if !ok {
		t.Fatalf("EResKeySprite must resolve")
	}
	ids := reg.TypeIDs(h)
	if !ids.HasDeclared || ids.Declared != 503442 {
		t.Errorf("declared = %d,%v want snapshot wire ID 503442", ids.Declared, ids.HasDeclared)
	}
	if !ids.HasStorage || ids.Storage != 5 {
		t.Errorf("storage = %d,%v want string pin 5", ids.Storage, ids.HasStorage)
	}
}
