package backend_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/session"
)

// stockDiagSpan builds a spanned error diagnostic like the
// checker emits for a call at line 6, column 5 (1-based).
// An optional kind carries the typed sub-classification.
func stockDiagSpan(rule contract.RuleID, msg, path string, line, col int, kind ...contract.DiagKind) contract.Diagnostic {
	d := contract.Diagnostic{
		Rule:     rule,
		Severity: contract.SeverityError,
		Phase:    contract.PhaseSema,
		Span:     contract.Span{Path: path, StartLine: line, StartCol: col},
		Message:  msg,
	}
	if len(kind) > 0 {
		d.Kind = kind[0]
	}
	return d
}

func TestStockErrorCodeMapping(t *testing.T) {
	cases := []struct {
		name string
		d    contract.Diagnostic
		want string
	}{
		{"platform server", stockDiagSpan(sema.RuleSemaPlatform, "Cannot access a client-only API, event or property from a server script: SetMaterialProperty", "Assets/Graph.fcg", 6, 5, sema.DiagKindPlatformClientOnly), "Error_CallNonServerMetaWithServer"},
		{"platform client", stockDiagSpan(sema.RuleSemaPlatform, "Cannot access a server-only API, event or property from a client script: Foo", "Assets/Graph.fcg", 6, 5, sema.DiagKindPlatformServerOnly), "Error_CallNonClientMetaWithClient"},
		{"unresolved", stockDiagSpan(sema.RuleSemaUnresolvedName, "unresolved name Foo", "Assets/Graph.fcg", 3, 2), "Error_IdentifierUndefined"},
		{"type unknown", stockDiagSpan(sema.RuleSemaTypeUnknown, "unknown type Foo", "Assets/Graph.fcg", 3, 2), "Error_TypeUndefined"},
		{"assign", stockDiagSpan(sema.RuleSemaAssignMismatch, "cannot assign value to target", "Assets/Graph.fcg", 3, 2), "Error_AssignmentTypeNotMatch"},
		{"readonly", stockDiagSpan(sema.RuleSemaAssignMismatch, "read-only target cannot be modified", "Assets/Graph.fcg", 3, 2, sema.DiagKindReadonly), "Error_Readonly"},
		{"return missing", stockDiagSpan(sema.RuleSemaReturnMismatch, "missing return statement in function Run", "Assets/Graph.fcg", 3, 2, sema.DiagKindMustReturn), "Error_MustReturnValue"},
		{"return void value", stockDiagSpan(sema.RuleSemaReturnMismatch, "returning a value from a void function", "Assets/Graph.fcg", 3, 2, sema.DiagKindVoidReturn), "Error_NoReturnTypeDeclared"},
		{"return async value", stockDiagSpan(sema.RuleSemaReturnMismatch, "returning a value from an async function", "Assets/Graph.fcg", 3, 2, sema.DiagKindAsyncReturn), "Error_NoReturnInAsyncFunc"},
		{"duplicate", stockDiagSpan(sema.RuleSemaDuplicate, "duplicate local x in the same scope", "Assets/Graph.fcg", 3, 2), "Error_IdentifierRedefinition"},
		{"duplicate identifier", stockDiagSpan(sema.RuleSemaDuplicate, "There is a duplicate identifier defined: X", "Assets/Graph.fcg", 3, 2, sema.DiagKindDuplicateIdentifier), "Error_DuplicateIdentifier"},
		{"user api in fcc", stockDiagSpan(sema.RuleSemaUserAPIInFCC, "Defining user APIs in fcc is not currently supported:MyApi111", "Assets/Defs.fcc", 2, 6, sema.DiagKindUserAPIInFCC), "Error_UserAPIInFCC"},
		{"async call not async", stockDiagSpan(sema.RuleSemaCallMode, "A non-async function cannot be declared with an async call.", "Assets/Graph.fcg", 5, 5, sema.DiagKindAsyncCallNotAsync), "Error_AsyncCallFuncWithNotAsync"},
		{"func def miss async", stockDiagSpan(sema.RuleSemaCallMode, "A function with an asynchronous process must be declared as async: Run", "Assets/Graph.fcg", 5, 5, sema.DiagKindFuncDefMissAsync), "Error_FuncDefMissAsync"},
		{"switch default", stockDiagSpan(sema.RuleSemaSwitchDefault, "default must appear at most once and be the last switch label", "Assets/Graph.fcg", 3, 2), "Error_SwitchDefault"},
		{"break outside", stockDiagSpan(sema.RuleSemaJumpOutsideLoop, "Break should be used in for/while statements", "Assets/Graph.fcg", 3, 2, sema.DiagKindBreak), "Error_MisplacedBreak"},
		{"continue outside", stockDiagSpan(sema.RuleSemaJumpOutsideLoop, "Continue should be used in for/while statements", "Assets/Graph.fcg", 3, 2, sema.DiagKindContinue), "Error_MisplacedContinue"},
		{"assign target literal", stockDiagSpan(sema.RuleSemaAssignMismatch, "assignment target type not yet supported: int", "Assets/Graph.fcg", 3, 2, sema.DiagKindUnsupportedTarget), "Error_UnknownAssignmentTargetType"},
		{"for index invalid", stockDiagSpan(sema.RuleSemaOperandInvalid, "for-index operands invalid: start string, end int", "Assets/Graph.fcg", 3, 2, sema.DiagKindForIndex), "Error_NonNumericForLoop"},
		{"inc string", stockDiagSpan(sema.RuleSemaOperandInvalid, "++/-- requires a numeric target, actual string", "Assets/Graph.fcg", 3, 2, sema.DiagKindIncrement), "Error_NonNumericForArithmetic"},
		{"compound arithmetic", stockDiagSpan(sema.RuleSemaOperandInvalid, "compound operands invalid: arithmetic ('-' on string and string)", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandArith), "Error_NonNumericForArithmetic"},
		{"import", stockDiagSpan(sema.RuleSemaImport, "unresolved import Graph.fcc", "Assets/Graph.fcg", 1, 1), "Error_FilePathNotExist"},
		{"bare collection", stockDiagSpan(sema.RuleSemaBareCollection, "bare list literal needs a type constraint", "Assets/Graph.fcg", 3, 2), "Error_GenericMissTypeDecl"},
		{"uncompilable", stockDiagSpan(sema.RuleSemaOperandInvalid, "uncompilable rune literal", "Assets/Graph.fcg", 4, 17, sema.DiagKindUncompilable), "Error_UncompilableValue"},
		{"binary arithmetic", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: arithmetic", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandArith), "Error_NonNumericForArithmetic"},
		{"binary bitwise", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: bitwise ('&' on int64 and int)", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandBitwise), "Error_AssignmentTypeNotMatch"},
		{"unary neg arithmetic", stockDiagSpan(sema.RuleSemaOperandInvalid, "unary operand invalid: arithmetic ('-' on string (expected int, float, Number, or BigFloat))", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandArith), "Error_NonNumericForArithmetic"},
		{"unary neg vector", stockDiagSpan(sema.RuleSemaOperandInvalid, "unary operand invalid: vector ('-' on Vector3 (expected int, float, Number, or BigFloat))", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandVector), "Error_UnknownVectorArithmeticType"},
		{"unary bitnot", stockDiagSpan(sema.RuleSemaOperandInvalid, "unary operand invalid: bitwise ('~' on float (expected int))", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandBitwise), "Error_AssignmentTypeNotMatch"},
		{"cast to component", stockDiagSpan(sema.RuleSemaOperandInvalid, "The component type cannot be used as the target type. It is recommended to use entity<Comp> instead.", "Assets/Graph.fcg", 3, 2, sema.DiagKindCastComponent), "Error_AsTypeToComponent"},
		{"binary comparison", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: comparison", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandCompare), "Error_NonNumericForComparison"},
		{"binary logic", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: logic", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandLogic), "Error_NonBoolForLogic"},
		{"binary vector", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: vector", "Assets/Graph.fcg", 3, 2, sema.DiagKindOperandVector), "Error_UnknownVectorArithmeticType"},
		{"call member static", stockDiagSpan(sema.RuleSemaCallNone, "direct call to member of non-static graph G", "Assets/Graph.fcg", 3, 2, sema.DiagKindCallMemberNonstatic), "Error_CallMemberNotStatic"},
		{"event param count", stockDiagSpan(sema.RuleSemaCallMode, "event listener parameter count does not match its header", "Assets/Graph.fcg", 3, 2, sema.DiagKindListenerArity), "Error_ArgsCountMissMatch"},
		{"call arity", stockDiagSpan(sema.RuleSemaCallNone, "call to Foo does not bind: arity", "Assets/Graph.fcg", 3, 2, sema.DiagKindCallArity), "Error_ArgsCountMissMatch"},
		{"cast enum diff", stockDiagSpan(sema.RuleSemaOperandInvalid, "cast rejected: enum-diff", "Assets/Graph.fcg", 3, 2, sema.DiagKindCastEnumDiff), "Error_AsTypeToDiffEnum"},
		{"cast literal object", stockDiagSpan(sema.RuleSemaOperandInvalid, "Features not yet supported by the compiler:object", "Assets/Graph.fcg", 4, 20, sema.DiagKindCastNotSupport), "Error_NotSupportFeature"},
		{"cast tuple source", stockDiagSpan(sema.RuleSemaOperandInvalid, "Tuple cast source type invalid, target tuple Pair only accepts object or List<object>, actual int", "Assets/Graph.fcg", 3, 2, sema.DiagKindCastTupleSource), "Error_TupleCastSourceInvalid"},
		{"switch operands", stockDiagSpan(sema.RuleSemaOperandInvalid, "switch operands invalid", "Assets/Graph.fcg", 3, 2, sema.DiagKindSwitchOperands), "Error_SwitchValueRequired"},
		{"for range not collection", stockDiagSpan(sema.RuleSemaOperandInvalid, "for-range operand is not a collection", "Assets/Graph.fcg", 3, 2, sema.DiagKindForRange), "Error_UnsupportedForRangeType"},
		{"vector literal", stockDiagSpan(sema.RuleSemaOperandInvalid, "vector literal invalid", "Assets/Graph.fcg", 3, 2, sema.DiagKindVectorLiteral), "Error_VectorParsingError"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := backend.StockErrorCode(tc.d)
			if !ok || got != tc.want {
				t.Fatalf("StockErrorCode = %q,%v want %s,true", got, ok, tc.want)
			}
		})
	}
	// Unmapped shapes must stay unmapped: internal rules,
	// warnings, and unrefined operand-generic messages.
	for name, d := range map[string]contract.Diagnostic{
		"validate internal": stockDiagSpan(contract.RuleID("validate.invalid"), "validate: bad", "Assets/Graph.fcg", 3, 2),
		"unhandled":         stockDiagSpan(sema.RuleSemaUnhandled, "unhandled statement", "Assets/Graph.fcg", 3, 2),
		"unary generic":     stockDiagSpan(sema.RuleSemaOperandInvalid, "unary operand invalid", "Assets/Graph.fcg", 3, 2),
		"cast generic":      stockDiagSpan(sema.RuleSemaOperandInvalid, "cast rejected by rule cast-literal", "Assets/Graph.fcg", 3, 2),
		"call generic":      stockDiagSpan(sema.RuleSemaCallNone, "call to Foo does not bind", "Assets/Graph.fcg", 3, 2),
		"warning severity": func() contract.Diagnostic {
			d := stockDiagSpan(sema.RuleSemaAssignMismatch, "cannot assign", "Assets/Graph.fcg", 3, 2)
			d.Severity = contract.SeverityWarning
			return d
		}(),
	} {
		if code, ok := backend.StockErrorCode(d); ok {
			t.Errorf("%s: StockErrorCode = %q,true want unmapped", name, code)
		}
	}
}

// TestRenderStockDiagnosticsMatchesStockShape pins the exact
// two-line stock shape (lab S014): bracketed code line, then
// tab + path:line:col with 0-based col, then the boundary
// token line.
func TestRenderStockDiagnosticsMatchesStockShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	d := stockDiagSpan(sema.RuleSemaPlatform,
		"Cannot access a client-only API, event or property from a server script: SetMaterialProperty",
		"Assets/Graph.fcg", 6, 5, sema.DiagKindPlatformClientOnly)
	const boundary = "-----------boundary-----------"
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{d}, dir, boundary)
	if !ok {
		t.Fatal("RenderStockDiagnostics not ok for platform diag")
	}
	loc := "./Assets/Graph.fcg"
	want := "[Error_CallNonServerMetaWithServer] Cannot access a client-only API, event or property from a server script: SetMaterialProperty\n" +
		"\t" + loc + ":6:4\n" + boundary + "\n"
	if got != want {
		t.Fatalf("render =\n%q\nwant\n%q", got, want)
	}
}

func TestRenderStockDiagnosticsRejectsUnmappedOrUnspanned(t *testing.T) {
	dir := t.TempDir()
	mapped := stockDiagSpan(sema.RuleSemaUnresolvedName, "unresolved name Foo", "Assets/Graph.fcg", 3, 2)
	unspanned := mapped
	unspanned.Span = contract.Span{Path: "Assets/Graph.fcg"}
	unmapped := stockDiagSpan(contract.RuleID("validate.invalid"), "validate: bad", "Assets/Graph.fcg", 3, 2)
	for name, diags := range map[string][]contract.Diagnostic{
		"unspanned":  {unspanned},
		"unmapped":   {unmapped},
		"mixed":      {mapped, unmapped},
		"empty":      nil,
		"only abort": {{Rule: session.RuleCompileFailed, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "session: compile aborted at check"}},
	} {
		if got, ok := backend.RenderStockDiagnostics(diags, dir, ""); ok {
			t.Errorf("%s: render ok with %q, want not ok", name, got)
		}
	}
}

func TestRenderStockDiagnosticsFiltersAbortAndSorts(t *testing.T) {
	dir := t.TempDir()
	abort := contract.Diagnostic{Rule: session.RuleCompileFailed, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "session: compile aborted at check"}
	late := stockDiagSpan(sema.RuleSemaUnresolvedName, "unresolved name B", "Assets/B.fcg", 9, 2)
	early := stockDiagSpan(sema.RuleSemaUnresolvedName, "unresolved name A", "Assets/A.fcg", 1, 2)
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{abort, late, early}, dir, "")
	if !ok {
		t.Fatal("render not ok")
	}
	if strings.Contains(got, "compile aborted") {
		t.Fatalf("synthetic abort leaked into render: %q", got)
	}
	if strings.Index(got, "A.fcg") > strings.Index(got, "B.fcg") {
		t.Fatalf("render not sorted by path: %q", got)
	}
	if !backend.IsSyntheticAbortDiagnostic(abort) || backend.IsSyntheticAbortDiagnostic(early) {
		t.Fatal("IsSyntheticAbortDiagnostic misclassifies")
	}
}

func TestRenderSyntaxDiagnosticsPlainStockShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	d := stockDiagSpan(contract.RuleFrontendParseError,
		"expected call, assignment, or ++/-- statement, got - \"-\"",
		"Assets/Graph.fcg", 287, 27)
	d.Phase = contract.PhaseFrontend
	const boundary = "-----------boundary-----------"
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{d}, dir, boundary)
	if !ok {
		t.Fatal("syntax render not ok")
	}
	loc := "./Assets/Graph.fcg"
	want := "expected call, assignment, or ++/-- statement, got - \"-\"\n\t" + loc + ":287:26\n" + boundary + "\n"
	if got != want {
		t.Fatalf("render =\n%q\nwant\n%q", got, want)
	}
	if !backend.IsSyntaxDiagnostic(d) {
		t.Fatal("IsSyntaxDiagnostic false for parse error")
	}
}

func TestRenderForAssetsRejectsLibraryPaths(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	assetsAbs := filepath.Join(dir, "Assets")
	lib := stockDiagSpan(contract.RuleFrontendParseError, "expected expression, got - \"-\"", "EditorGenLib.fcc", 1, 1)
	lib.Phase = contract.PhaseFrontend
	if got, ok := backend.RenderStockDiagnosticsForAssets([]contract.Diagnostic{lib}, dir, "", assetsAbs); ok {
		t.Fatalf("lib-path syntax diag rendered %q, want fallback", got)
	}
	user := stockDiagSpan(contract.RuleFrontendParseError, "expected expression, got - \"-\"", "Assets/Graph.fcg", 1, 1)
	user.Phase = contract.PhaseFrontend
	if _, ok := backend.RenderStockDiagnosticsForAssets([]contract.Diagnostic{user}, dir, "", assetsAbs); !ok {
		t.Fatal("user Assets syntax diag not renderable")
	}
	// Without the assets restriction the same lib diag renders
	// (legacy behaviour for non-slot callers).
	if _, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{lib}, dir, ""); !ok {
		t.Fatal("unrestricted render should accept lib diag")
	}
}

func TestRenderDiagnosticRecordsUnmappedClickable(t *testing.T) {
	dir := t.TempDir()
	d := stockDiagSpan(contract.RuleID("validate.invalid"), "validate: bad thing", "Assets/Graph.fcg", 3, 2)
	const boundary = "-----------boundary-----------"
	got := backend.RenderDiagnosticRecords([]contract.Diagnostic{d}, dir, boundary, 0)
	loc := "./Assets/Graph.fcg"
	want := "fcwrap: validate.invalid: validate: bad thing\n\t" + loc + ":3:1\n" + boundary + "\n"
	if got != want {
		t.Fatalf("records =\n%q\nwant\n%q", got, want)
	}
}

func TestRenderSyntaxDiagnosticsCollapsesCascadePerFile(t *testing.T) {
	dir := t.TempDir()
	first := stockDiagSpan(contract.RuleFrontendParseError, "expected expression, got > \">\"", "Assets/Graph.fcg", 4, 31)
	first.Phase = contract.PhaseFrontend
	cascade := stockDiagSpan(contract.RuleFrontendParseError, "expected call, assignment, or ++/-- statement, got EOS \"\\n\"", "Assets/Graph.fcg", 4, 55)
	cascade.Phase = contract.PhaseFrontend
	other := stockDiagSpan(contract.RuleFrontendLexError, "unterminated string literal", "Assets/Other.fcg", 2, 3)
	other.Phase = contract.PhaseFrontend
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{cascade, other, first}, dir, "")
	if !ok {
		t.Fatal("render not ok")
	}
	if strings.Contains(got, "expected call, assignment") {
		t.Fatalf("cascade duplicate leaked: %q", got)
	}
	if !strings.Contains(got, "expected expression") || !strings.Contains(got, "unterminated string literal") {
		t.Fatalf("render missing first-per-file syntax errors: %q", got)
	}
}

// TestStockLocationRelativeMatchesHostPattern pins the
// double-click contract: a spanned diagnostic whose file
// lives under the compile directory (here an absolute
// Windows-style path with a drive letter and a space, taken
// as the span path verbatim) must render project-relative,
// because the editor host pattern (any-char + slash, then
// path segments, ending path:line:col) truncates an
// absolute drive path to ":/..." and its project join then
// targets a nonexistent file. The host pattern below is
// the stock module's own keyed pattern, reconstructed.
func TestStockLocationRelativeMatchesHostPattern(t *testing.T) {
	if filepath.Separator != '\\' {
		t.Skip("drive-letter case is Windows-shaped")
	}
	dir := `D:\Craftland Projects\PlantsVsZombiesFCC`
	d := stockDiagSpan(contract.RuleFrontendParseError,
		"expected expression, got > \">\"",
		`D:\Craftland Projects\PlantsVsZombiesFCC\Assets\Scripts\Chest.fcg`, 104, 29)
	d.Phase = contract.PhaseFrontend
	loc, ok := backend.StockLocation(d, dir)
	if !ok {
		t.Fatal("StockLocation not spanned")
	}
	const wantLoc = "./Assets/Scripts/Chest.fcg:104:28"
	if loc != wantLoc {
		t.Fatalf("StockLocation = %q, want %q", loc, wantLoc)
	}
	hostPat := regexp.MustCompile(`(.[\\/]([^\:\\/*?"<>|\r\n]+(\\|\/))*[^\:\\/*?"<>|\r\n]*\.(fcgc|fcg|fcc))(\:\d+(?:\:\d+)?)\s*$`)
	rec := d.Message + "\n\t" + loc
	m := hostPat.FindStringSubmatch(strings.TrimSpace(rec))
	if m == nil {
		t.Fatalf("host pattern does not match record %q", rec)
	}
	if m[1] != "./Assets/Scripts/Chest.fcg" {
		t.Fatalf("host capture path = %q, want ./Assets/Scripts/Chest.fcg", m[1])
	}
	// Outside-dir files keep absolute slash form.
	outside := stockDiagSpan(contract.RuleFrontendParseError,
		"expected expression", `C:\elsewhere\Thing.fcg`, 2, 6)
	outside.Phase = contract.PhaseFrontend
	loc2, ok := backend.StockLocation(outside, dir)
	if !ok || loc2 != "C:/elsewhere/Thing.fcg:2:5" {
		t.Fatalf("outside StockLocation = %q,%v, want absolute C:/elsewhere/Thing.fcg:2:5", loc2, ok)
	}
}

func TestRenderStockDiagnosticsWarning(t *testing.T) {
	dir := t.TempDir()
	d := stockDiagSpan(sema.RuleSemaAssignMismatch, "variable has a shadow", "Assets/Graph.fcg", 4, 3)
	d.Severity = contract.SeverityWarning
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{d}, dir, "")
	if !ok {
		t.Fatal("warning render not ok")
	}
	if !strings.HasPrefix(got, "Warning: variable has a shadow\n\t") {
		t.Fatalf("warning render = %q", got)
	}
}
