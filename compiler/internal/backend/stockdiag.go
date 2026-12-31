package backend

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/session"
)

// Stock diagnostic presentation.
//
// Stock fccompile prints each diagnostic as two lines —
// "[Error_<Code>] <message>" then a tab-indented
// "<absolute path>:<line>:<col>" — and, when the editor passes
// -bnd <token>, the boundary token on its own line after every
// record. The editor's log panel splits records on that token
// and makes a record double-clickable when it ends in
// path:line:col (it then opens VS Code at that position), so
// reproducing this shape exactly is what makes our errors
// navigable in the editor without any editor-side patch.
//
// Cols are 0-based in stock output (a token starting in
// column 5 prints as :4); our spans are 1-based, hence the -1.
//
// Only diagnostics with a fixture-verified stock code are
// mappable. Anything else (internal validate/assembly
// invariants, unemitted rules, span-less diagnostics) stays
// unmapped so callers can fall back to stock instead of
// printing a guess.

// IsSyntheticAbortDiagnostic reports the session stage-abort
// marker diag. It exists so a failed bag still says which
// stage aborted; it is never user-facing output and must not
// be rendered (or counted toward renderability).
func IsSyntheticAbortDiagnostic(d contract.Diagnostic) bool {
	return d.Phase == contract.PhaseSession && d.Rule == session.RuleCompileFailed
}

// StockErrorCode maps one error diagnostic to its stock
// Error_* code. The second result is false when no
// fixture-verified mapping exists — callers must not invent
// one. Message-prefix refinements exist where one rule covers
// several stock codes (assign read-only writes, return
// shapes, operand families, jump kinds).
func StockErrorCode(d contract.Diagnostic) (string, bool) {
	if d.Severity != contract.SeverityError {
		return "", false
	}
	msg := d.Message
	switch d.Rule {
	case sema.RuleSemaPlatform:
		switch {
		case strings.HasPrefix(msg, "Cannot access a client-only"):
			return "Error_CallNonServerMetaWithServer", true
		case strings.HasPrefix(msg, "Cannot access a server-only"):
			return "Error_CallNonClientMetaWithClient", true
		}
	case sema.RuleSemaUnresolvedName:
		return "Error_IdentifierUndefined", true
	case sema.RuleSemaTypeUnknown:
		return "Error_TypeUndefined", true
	case sema.RuleSemaAmbiguousName:
		return "Error_IdentifierAmbiguous", true
	case sema.RuleSemaDuplicate:
		return "Error_IdentifierRedefinition", true
	case sema.RuleSemaSwitchDefault:
		return "Error_SwitchDefault", true
	case sema.RuleSemaImport:
		return "Error_FilePathNotExist", true
	case sema.RuleSemaBareCollection:
		return "Error_GenericMissTypeDecl", true
	case sema.RuleSemaEnumDeclInvalid:
		return "Error_EnumElementTypeMismatch", true
	case sema.RuleSemaAssignMismatch:
		if strings.HasPrefix(msg, "read-only") {
			return "Error_Readonly", true
		}
		return "Error_AssignmentTypeNotMatch", true
	case sema.RuleSemaReturnMismatch:
		switch {
		case strings.HasPrefix(msg, "missing return statement"),
			strings.HasPrefix(msg, "return without a value"):
			return "Error_MustReturnValue", true
		case strings.HasPrefix(msg, "returning a value from an async"):
			return "Error_NoReturnInAsyncFunc", true
		case strings.HasPrefix(msg, "async func must not declare"):
			return "Error_NoReturnInAsyncFunc", true
		case strings.HasPrefix(msg, "returning a value from a void"):
			return "Error_NoReturnTypeDeclared", true
		}
	case sema.RuleSemaJumpOutsideLoop:
		switch {
		case strings.HasPrefix(msg, "break"):
			return "Error_MisplacedBreak", true
		case strings.HasPrefix(msg, "continue"):
			return "Error_MisplacedContinue", true
		}
	case sema.RuleSemaCallMode:
		switch {
		case strings.HasPrefix(msg, "event listener parameter count"):
			return "Error_ArgsCountMissMatch", true
		case strings.HasPrefix(msg, "out parameter"):
			return "Error_DefaultValueOnOutParam", true
		}
	case sema.RuleSemaCallNone:
		switch {
		case strings.HasPrefix(msg, "direct call to member of non-static graph"):
			return "Error_CallMemberNotStatic", true
		case strings.HasSuffix(msg, "does not bind: arity"):
			return "Error_ArgsCountMissMatch", true
		}
	case sema.RuleSemaOperandInvalid:
		switch {
		case strings.HasPrefix(msg, "uncompilable"):
			return "Error_UncompilableValue", true
		case strings.HasPrefix(msg, "binary operands invalid: arithmetic"):
			return "Error_NonNumericForArithmetic", true
		case strings.HasPrefix(msg, "binary operands invalid: comparison"):
			return "Error_NonNumericForComparison", true
		case strings.HasPrefix(msg, "binary operands invalid: logic"):
			return "Error_NonBoolForLogic", true
		case strings.HasPrefix(msg, "binary operands invalid: vector"):
			return "Error_UnknownVectorArithmeticType", true
		case strings.HasPrefix(msg, "cast rejected: enum-diff"):
			return "Error_AsTypeToDiffEnum", true
		case strings.HasPrefix(msg, "Features not yet supported by the compiler:object"):
			return "Error_NotSupportFeature", true
		case strings.HasPrefix(msg, "Tuple cast source type invalid"):
			return "Error_TupleCastSourceInvalid", true
		case strings.HasPrefix(msg, "switch operands invalid"):
			return "Error_SwitchValueRequired", true
		case strings.HasPrefix(msg, "for-range operand is not a collection"):
			return "Error_UnsupportedForRangeType", true
		case strings.HasPrefix(msg, "vector literal invalid"):
			return "Error_VectorParsingError", true
		}
	}
	return "", false
}

// RenderStockDiagnostics renders diags in stock shape. dir
// anchors relative span paths (the compile cwd); boundary is
// the editor's -bnd token, emitted on its own line after
// every record when non-empty. Returns false when any error
// diagnostic is unmappable or lacks a spanned location —
// the caller must fall back (stock) rather than print a
// partial or guessed rendering. Warnings render with the
// "Warning: " prefix the editor reclassifies, span optional.
func RenderStockDiagnostics(diags []contract.Diagnostic, dir, boundary string) (string, bool) {
	shown := make([]contract.Diagnostic, 0, len(diags))
	for _, d := range diags {
		if IsSyntheticAbortDiagnostic(d) {
			continue
		}
		shown = append(shown, d)
	}
	if len(shown) == 0 {
		return "", false
	}
	slices.SortFunc(shown, func(a, b contract.Diagnostic) int {
		return cmp.Or(
			cmp.Compare(a.Span.Path, b.Span.Path),
			cmp.Compare(a.Span.StartLine, b.Span.StartLine),
			cmp.Compare(a.Span.StartCol, b.Span.StartCol),
			cmp.Compare(a.Rule, b.Rule),
			cmp.Compare(a.Message, b.Message),
		)
	})
	var sb strings.Builder
	for _, d := range shown {
		loc, spanned := stockLocation(d, dir)
		var rec string
		if d.Severity == contract.SeverityWarning {
			rec = "Warning: " + d.Message
			if spanned {
				rec += "\n\t" + loc
			}
		} else {
			code, ok := StockErrorCode(d)
			if !ok || !spanned {
				return "", false
			}
			rec = "[" + code + "] " + d.Message + "\n\t" + loc
		}
		sb.WriteString(rec)
		sb.WriteString("\n")
		if boundary != "" {
			sb.WriteString(boundary)
			sb.WriteString("\n")
		}
	}
	return sb.String(), true
}

// stockLocation renders the absolute slash path:line:col
// line stock prints (0-based col). spanned is false when the
// diagnostic carries no usable source position.
func stockLocation(d contract.Diagnostic, dir string) (string, bool) {
	if d.Span.Path == "" || d.Span.StartLine <= 0 {
		return "", false
	}
	p := d.Span.Path
	if !filepath.IsAbs(p) {
		base := dir
		if base == "" {
			base = "."
		}
		p = filepath.Join(base, p)
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	col := d.Span.StartCol - 1
	if col < 0 {
		col = 0
	}
	return fmt.Sprintf("%s:%d:%d", filepath.ToSlash(p), d.Span.StartLine, col), true
}
