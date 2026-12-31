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
// "<path>:<line>:<col>" line — and, when the editor passes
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
// printing a guess. Frontend syntax diagnostics are the one
// exception: stock prints them as plain ANTLR-style messages
// with no bracketed code, so they render plain (our message,
// stock shape) and are renderable when spanned.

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
		if strings.HasPrefix(msg, "unresolved member ") && strings.Contains(msg, " in library ") {
			return "Error_IdentifierUndefinedInDomain", true
		}
		if strings.HasPrefix(msg, "enum ") && strings.Contains(msg, " has no member ") {
			return "Error_IdentifierUndefinedInDomain", true
		}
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
		switch {
		case strings.HasPrefix(msg, "read-only"):
			return "Error_Readonly", true
		case strings.HasPrefix(msg, "assignment target type not yet supported"):
			return "Error_UnknownAssignmentTargetType", true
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
		case strings.HasPrefix(msg, "Break"):
			return "Error_MisplacedBreak", true
		case strings.HasPrefix(msg, "Continue"):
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
		case strings.HasPrefix(msg, "binary operands invalid: bitwise"):
			return "Error_AssignmentTypeNotMatch", true
		case strings.HasPrefix(msg, "unary operand invalid: arithmetic"):
			return "Error_NonNumericForArithmetic", true
		case strings.HasPrefix(msg, "unary operand invalid: vector"):
			return "Error_UnknownVectorArithmeticType", true
		case strings.HasPrefix(msg, "unary operand invalid: bitwise"):
			return "Error_AssignmentTypeNotMatch", true
		case strings.HasPrefix(msg, "The component type cannot be used as the target type"):
			return "Error_AsTypeToComponent", true
		case strings.HasPrefix(msg, "cast rejected: enum-diff"):
			return "Error_AsTypeToDiffEnum", true
		case strings.HasPrefix(msg, "Features not yet supported by the compiler:"):
			return "Error_NotSupportFeature", true
		case strings.HasPrefix(msg, "Tuple cast source type invalid"):
			return "Error_TupleCastSourceInvalid", true
		case strings.HasPrefix(msg, "switch operands invalid"):
			return "Error_SwitchValueRequired", true
		case strings.HasPrefix(msg, "for-range operand is not a collection"):
			return "Error_UnsupportedForRangeType", true
		case strings.HasPrefix(msg, "for-index operands invalid"):
			return "Error_NonNumericForLoop", true
		case strings.HasPrefix(msg, "++/-- requires"):
			return "Error_NonNumericForArithmetic", true
		case strings.HasPrefix(msg, "compound operands invalid: arithmetic"):
			return "Error_NonNumericForArithmetic", true
		case strings.HasPrefix(msg, "vector literal invalid"):
			return "Error_VectorParsingError", true
		}
	}
	return "", false
}

// IsSyntaxDiagnostic reports a frontend lex/parse error.
// Stock prints these as plain messages (ANTLR wording) with
// no bracketed code; they render the same way here with our
// (clearer) message text.
func IsSyntaxDiagnostic(d contract.Diagnostic) bool {
	return d.Rule == contract.RuleFrontendParseError || d.Rule == contract.RuleFrontendLexError
}

func sortedShownDiagnostics(diags []contract.Diagnostic) []contract.Diagnostic {
	shown := make([]contract.Diagnostic, 0, len(diags))
	for _, d := range diags {
		if IsSyntheticAbortDiagnostic(d) {
			continue
		}
		shown = append(shown, d)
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
	return shown
}

// RenderStockDiagnostics renders diags in stock shape without
// a project-assets restriction. See
// RenderStockDiagnosticsForAssets.
func RenderStockDiagnostics(diags []contract.Diagnostic, dir, boundary string) (string, bool) {
	return RenderStockDiagnosticsForAssets(diags, dir, boundary, "")
}

// RenderStockDiagnosticsForAssets renders diags in stock
// shape. dir anchors relative span paths (the compile cwd);
// boundary is the editor's -bnd token, emitted on its own
// line after every record when non-empty. When assetsAbs is
// non-empty, every spanned diagnostic must live under that
// directory: errors in builtin/editor library files point at
// gaps in our own frontend, not at user code, so the caller
// falls back to stock for those. Returns false when any
// error diagnostic is unmappable (and not syntax), unspanned,
// or outside the assets dir — the caller must fall back
// (stock) rather than print a partial or guessed rendering.
// Warnings render with the "Warning: " prefix the editor
// reclassifies, span optional.
func RenderStockDiagnosticsForAssets(diags []contract.Diagnostic, dir, boundary, assetsAbs string) (string, bool) {
	shown := sortedShownDiagnostics(diags)
	if len(shown) == 0 {
		return "", false
	}
	assetsSlash := ""
	if assetsAbs != "" {
		if abs, err := filepath.Abs(assetsAbs); err == nil {
			assetsAbs = abs
		}
		assetsSlash = filepath.ToSlash(assetsAbs)
	}
	var sb strings.Builder
	syntaxSeen := map[string]bool{}
	for _, d := range shown {
		loc, spanned := StockLocation(d, dir)
		if assetsSlash != "" && spanned {
			if p, ok := locationAbsPath(d, dir); !ok || !pathUnderDir(p, assetsSlash) {
				return "", false
			}
		}
		if IsSyntaxDiagnostic(d) && d.Severity == contract.SeverityError {
			// Parser recovery cascades: one typo often
			// yields several syntax diagnostics in the same
			// file (stock prints one). Keep only the first
			// per file in rendered output; fixing it and
			// recompiling surfaces any independent rest.
			if p, ok := locationAbsPath(d, dir); ok {
				if syntaxSeen[p] {
					continue
				}
				syntaxSeen[p] = true
			}
		}
		var rec string
		switch {
		case d.Severity == contract.SeverityWarning:
			rec = "Warning: " + d.Message
			if spanned {
				rec += "\n\t" + loc
			}
		case IsSyntaxDiagnostic(d):
			if !spanned {
				return "", false
			}
			rec = d.Message + "\n\t" + loc
		default:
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

// RenderDiagnosticRecords renders diagnostics for the
// fallback path (stock will also run): mapped and syntax
// diagnostics in stock shape, everything else as
// "fcwrap: <rule>: <message>", each record ending with the
// tabbed location line when spanned so the editor log panel
// makes it double-clickable, followed by the boundary token
// when given. Synthetic abort markers never render. A
// positive limit caps the records with a trailing
// "... and N more diagnostic(s)" line.
func RenderDiagnosticRecords(diags []contract.Diagnostic, dir, boundary string, limit int) string {
	shown := sortedShownDiagnostics(diags)
	total := len(shown)
	if limit > 0 && total > limit {
		shown = shown[:limit]
	}
	var sb strings.Builder
	writeRec := func(rec string) {
		sb.WriteString(rec)
		sb.WriteString("\n")
		if boundary != "" {
			sb.WriteString(boundary)
			sb.WriteString("\n")
		}
	}
	for _, d := range shown {
		loc, spanned := StockLocation(d, dir)
		var rec string
		switch {
		case d.Severity == contract.SeverityWarning:
			rec = "Warning: " + d.Message
		case IsSyntaxDiagnostic(d):
			rec = d.Message
		default:
			if code, ok := StockErrorCode(d); ok && spanned {
				rec = "[" + code + "] " + d.Message
			} else {
				rec = fmt.Sprintf("fcwrap: %s: %s", d.Rule, d.Message)
			}
		}
		if spanned {
			rec += "\n\t" + loc
		}
		writeRec(rec)
	}
	if total > len(shown) {
		writeRec(fmt.Sprintf("fcwrap: ... and %d more diagnostic(s)", total-len(shown)))
	}
	return sb.String()
}

// locationAbsPath absolutizes a diagnostic's span path
// against dir. ok is false when the span carries no path.
func locationAbsPath(d contract.Diagnostic, dir string) (string, bool) {
	if d.Span.Path == "" {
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
	return filepath.ToSlash(p), true
}

func pathUnderDir(absSlashPath, dirSlash string) bool {
	rel, err := filepath.Rel(filepath.FromSlash(dirSlash), filepath.FromSlash(absSlashPath))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// StockLocation renders the path:line:col line stock
// prints (0-based col). spanned is false when the
// diagnostic carries no usable source position.
//
// The editor host makes a log record double-clickable by
// matching its trailing path:line:col against a pattern
// whose first two characters are "any char + slash":
// a Windows absolute path loses its drive letter to that
// pattern, and the host then joins the truncated text onto
// the project folder, producing a nonexistent path. Stock
// avoids this by printing project-relative "./..." paths
// in editor runs, and the host's join reconstructs the
// absolute path (spaces included, then shell-quoted). So:
// files under dir render "./relative", everything else
// renders absolute slash form.
func StockLocation(d contract.Diagnostic, dir string) (string, bool) {
	if d.Span.StartLine <= 0 {
		return "", false
	}
	p, ok := locationAbsPath(d, dir)
	if !ok {
		return "", false
	}
	if dirAbs, err := filepath.Abs(dir); err == nil {
		if rel, rerr := filepath.Rel(dirAbs, filepath.FromSlash(p)); rerr == nil &&
			rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			p = "./" + filepath.ToSlash(rel)
		}
	}
	col := d.Span.StartCol - 1
	if col < 0 {
		col = 0
	}
	return fmt.Sprintf("%s:%d:%d", p, d.Span.StartLine, col), true
}
