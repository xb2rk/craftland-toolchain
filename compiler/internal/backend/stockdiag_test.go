package backend_test

import (
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/session"
)

// stockDiagSpan builds a spanned error diagnostic like the
// checker emits for a call at line 6, column 5 (1-based).
func stockDiagSpan(rule contract.RuleID, msg, path string, line, col int) contract.Diagnostic {
	return contract.Diagnostic{
		Rule:     rule,
		Severity: contract.SeverityError,
		Phase:    contract.PhaseSema,
		Span:     contract.Span{Path: path, StartLine: line, StartCol: col},
		Message:  msg,
	}
}

func TestStockErrorCodeMapping(t *testing.T) {
	cases := []struct {
		name string
		d    contract.Diagnostic
		want string
	}{
		{"platform server", stockDiagSpan(sema.RuleSemaPlatform, "Cannot access a client-only API, event or property from a server script: SetMaterialProperty", "Assets/Graph.fcg", 6, 5), "Error_CallNonServerMetaWithServer"},
		{"platform client", stockDiagSpan(sema.RuleSemaPlatform, "Cannot access a server-only API, event or property from a client script: Foo", "Assets/Graph.fcg", 6, 5), "Error_CallNonClientMetaWithClient"},
		{"unresolved", stockDiagSpan(sema.RuleSemaUnresolvedName, "unresolved name Foo", "Assets/Graph.fcg", 3, 2), "Error_IdentifierUndefined"},
		{"type unknown", stockDiagSpan(sema.RuleSemaTypeUnknown, "unknown type Foo", "Assets/Graph.fcg", 3, 2), "Error_TypeUndefined"},
		{"assign", stockDiagSpan(sema.RuleSemaAssignMismatch, "cannot assign value to target", "Assets/Graph.fcg", 3, 2), "Error_AssignmentTypeNotMatch"},
		{"readonly", stockDiagSpan(sema.RuleSemaAssignMismatch, "read-only target cannot be modified", "Assets/Graph.fcg", 3, 2), "Error_Readonly"},
		{"return missing", stockDiagSpan(sema.RuleSemaReturnMismatch, "missing return statement in function Run", "Assets/Graph.fcg", 3, 2), "Error_MustReturnValue"},
		{"return void value", stockDiagSpan(sema.RuleSemaReturnMismatch, "returning a value from a void function", "Assets/Graph.fcg", 3, 2), "Error_NoReturnTypeDeclared"},
		{"return async value", stockDiagSpan(sema.RuleSemaReturnMismatch, "returning a value from an async function", "Assets/Graph.fcg", 3, 2), "Error_NoReturnInAsyncFunc"},
		{"duplicate", stockDiagSpan(sema.RuleSemaDuplicate, "duplicate local x in the same scope", "Assets/Graph.fcg", 3, 2), "Error_IdentifierRedefinition"},
		{"switch default", stockDiagSpan(sema.RuleSemaSwitchDefault, "default must appear at most once and be the last switch label", "Assets/Graph.fcg", 3, 2), "Error_SwitchDefault"},
		{"break outside", stockDiagSpan(sema.RuleSemaJumpOutsideLoop, "break outside loop", "Assets/Graph.fcg", 3, 2), "Error_MisplacedBreak"},
		{"continue outside", stockDiagSpan(sema.RuleSemaJumpOutsideLoop, "continue outside loop", "Assets/Graph.fcg", 3, 2), "Error_MisplacedContinue"},
		{"import", stockDiagSpan(sema.RuleSemaImport, "unresolved import Graph.fcc", "Assets/Graph.fcg", 1, 1), "Error_FilePathNotExist"},
		{"bare collection", stockDiagSpan(sema.RuleSemaBareCollection, "bare list literal needs a type constraint", "Assets/Graph.fcg", 3, 2), "Error_GenericMissTypeDecl"},
		{"uncompilable", stockDiagSpan(sema.RuleSemaOperandInvalid, "uncompilable rune literal", "Assets/Graph.fcg", 4, 17), "Error_UncompilableValue"},
		{"binary arithmetic", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: arithmetic", "Assets/Graph.fcg", 3, 2), "Error_NonNumericForArithmetic"},
		{"binary comparison", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: comparison", "Assets/Graph.fcg", 3, 2), "Error_NonNumericForComparison"},
		{"binary logic", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: logic", "Assets/Graph.fcg", 3, 2), "Error_NonBoolForLogic"},
		{"binary vector", stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: vector", "Assets/Graph.fcg", 3, 2), "Error_UnknownVectorArithmeticType"},
		{"call member static", stockDiagSpan(sema.RuleSemaCallNone, "direct call to member of non-static graph G", "Assets/Graph.fcg", 3, 2), "Error_CallMemberNotStatic"},
		{"event param count", stockDiagSpan(sema.RuleSemaCallMode, "event listener parameter count does not match its header", "Assets/Graph.fcg", 3, 2), "Error_ArgsCountMissMatch"},
		{"call arity", stockDiagSpan(sema.RuleSemaCallNone, "call to Foo does not bind: arity", "Assets/Graph.fcg", 3, 2), "Error_ArgsCountMissMatch"},
		{"cast enum diff", stockDiagSpan(sema.RuleSemaOperandInvalid, "cast rejected: enum-diff", "Assets/Graph.fcg", 3, 2), "Error_AsTypeToDiffEnum"},
		{"cast literal object", stockDiagSpan(sema.RuleSemaOperandInvalid, "Features not yet supported by the compiler:object", "Assets/Graph.fcg", 4, 20), "Error_NotSupportFeature"},
		{"cast tuple source", stockDiagSpan(sema.RuleSemaOperandInvalid, "Tuple cast source type invalid, target tuple Pair only accepts object or List<object>, actual int", "Assets/Graph.fcg", 3, 2), "Error_TupleCastSourceInvalid"},
		{"switch operands", stockDiagSpan(sema.RuleSemaOperandInvalid, "switch operands invalid", "Assets/Graph.fcg", 3, 2), "Error_SwitchValueRequired"},
		{"for range not collection", stockDiagSpan(sema.RuleSemaOperandInvalid, "for-range operand is not a collection", "Assets/Graph.fcg", 3, 2), "Error_UnsupportedForRangeType"},
		{"vector literal", stockDiagSpan(sema.RuleSemaOperandInvalid, "vector literal invalid", "Assets/Graph.fcg", 3, 2), "Error_VectorParsingError"},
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
		"binary bitwise":    stockDiagSpan(sema.RuleSemaOperandInvalid, "binary operands invalid: bitwise", "Assets/Graph.fcg", 3, 2),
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
// tab + absolute path:line:col with 0-based col, then the
// boundary token line.
func TestRenderStockDiagnosticsMatchesStockShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	d := stockDiagSpan(sema.RuleSemaPlatform,
		"Cannot access a client-only API, event or property from a server script: SetMaterialProperty",
		"Assets/Graph.fcg", 6, 5)
	const boundary = "-----------boundary-----------"
	got, ok := backend.RenderStockDiagnostics([]contract.Diagnostic{d}, dir, boundary)
	if !ok {
		t.Fatal("RenderStockDiagnostics not ok for platform diag")
	}
	loc := filepath.ToSlash(filepath.Join(dir, "Assets", "Graph.fcg"))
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
