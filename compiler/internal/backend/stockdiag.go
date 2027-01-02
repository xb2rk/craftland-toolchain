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

// stockRuleKindKey keys the presentation table.
type stockRuleKindKey struct {
	Rule contract.RuleID
	Kind contract.DiagKind
}

// stockCodeByRuleKind is the single presentation table:
// (sema rule, typed kind) → fixture-verified stock code.
// Adding a mapping is adding one row here; producers emit
// the kind at the diagnostic site (sema check.go).
var stockCodeByRuleKind = map[stockRuleKindKey]string{
	{sema.RuleSemaPlatform, sema.DiagKindPlatformClientOnly}: "Error_CallNonServerMetaWithServer",
	{sema.RuleSemaPlatform, sema.DiagKindPlatformServerOnly}: "Error_CallNonClientMetaWithClient",

	{sema.RuleSemaUnresolvedName, sema.DiagKindUndefinedDomain}:           "Error_IdentifierUndefinedInDomain",
	{sema.RuleSemaUnresolvedName, sema.DiagKindUnsupportedDynamicRef}:     "Error_UnsupportedDynamicRef",
	{sema.RuleSemaUnresolvedName, sema.DiagKindSymbolIdentifierUndefined}: "Error_SymbolIdentifierUndefined",
	{sema.RuleSemaUnresolvedName, sema.DiagKindNotAGraphOrComponent}:      "Error_NotAGraphOrComponent",
	{sema.RuleSemaEnumDeclInvalid, sema.DiagKindPartialTypeMismatch}:      "Error_PartialTypeNotMatch",
	{sema.RuleSemaTypeUnknown, sema.DiagKindTupleTypeUndefined}:           "Error_TupleTypeUndefined",
	{sema.RuleSemaTypeUnknown, sema.DiagKindUnableDetermineLocal}:         "Error_UnableDetermineLocalVarType",

	{sema.RuleSemaOperandInvalid, sema.DiagKindOperandArith}:        "Error_NonNumericForArithmetic",
	{sema.RuleSemaOperandInvalid, sema.DiagKindOperandVector}:       "Error_UnknownVectorArithmeticType",
	{sema.RuleSemaOperandInvalid, sema.DiagKindOperandCompare}:      "Error_NonNumericForComparison",
	{sema.RuleSemaOperandInvalid, sema.DiagKindOperandLogic}:        "Error_NonBoolForLogic",
	{sema.RuleSemaOperandInvalid, sema.DiagKindOperandBitwise}:      "Error_AssignmentTypeNotMatch",
	{sema.RuleSemaOperandInvalid, sema.DiagKindUncompilable}:        "Error_UncompilableValue",
	{sema.RuleSemaOperandInvalid, sema.DiagKindCastComponent}:       "Error_AsTypeToComponent",
	{sema.RuleSemaOperandInvalid, sema.DiagKindAsTypeUnknownExp}:    "Error_AsTypeUnknownExp",
	{sema.RuleSemaOperandInvalid, sema.DiagKindCastEnumDiff}:        "Error_AsTypeToDiffEnum",
	{sema.RuleSemaOperandInvalid, sema.DiagKindCastNotSupport}:      "Error_NotSupportFeature",
	{sema.RuleSemaOperandInvalid, sema.DiagKindCastTupleSource}:     "Error_TupleCastSourceInvalid",
	{sema.RuleSemaOperandInvalid, sema.DiagKindSwitchOperands}:      "Error_SwitchValueRequired",
	{sema.RuleSemaOperandInvalid, sema.DiagKindForRange}:            "Error_UnsupportedForRangeType",
	{sema.RuleSemaOperandInvalid, sema.DiagKindForIndex}:            "Error_NonNumericForLoop",
	{sema.RuleSemaOperandInvalid, sema.DiagKindForStepOmitted}:      "Error_ForLoopStepValueOmitted",
	{sema.RuleSemaOperandInvalid, sema.DiagKindPropInitNotConst}:    "Error_PropInitNotConst",
	{sema.RuleSemaOperandInvalid, sema.DiagKindDomainPassedAsValue}: "Error_DomainPassedAsValue",
	{sema.RuleSemaOperandInvalid, sema.DiagKindEnumValueAccess}:     "Error_NotSupportFeature",
	{sema.RuleSemaOperandInvalid, sema.DiagKindFieldSelfInit}:       "Error_PropInitNotConst",
	{sema.RuleSemaOperandInvalid, sema.DiagKindIncrement}:           "Error_NonNumericForArithmetic",
	{sema.RuleSemaOperandInvalid, sema.DiagKindVectorLiteral}:       "Error_VectorParsingError",
	{sema.RuleSemaOperandInvalid, sema.DiagKindGenericMismatch}:     "Error_GenericMissmatch",
	{sema.RuleSemaOperandInvalid, sema.DiagKindTupleFieldDup}:       "Error_TupleFieldDuplicate",
	{sema.RuleSemaOperandInvalid, sema.DiagKindTupleFieldUndefined}: "Error_TupleFieldUndefined",
	{sema.RuleSemaOperandInvalid, sema.DiagKindTupleFieldMismatch}:  "Error_TupleFieldTypeMismatch",
	{sema.RuleSemaOperandInvalid, sema.DiagKindQuaternionVar}:       "Error_QuaternionLiteralsWithVariable",

	{sema.RuleSemaAssignMismatch, sema.DiagKindModifyScriptFunc}:  "Error_ModifyScriptFunc",
	{sema.RuleSemaAssignMismatch, sema.DiagKindModifyScriptEvent}: "Error_ModifyScriptEvent",
	{sema.RuleSemaAssignMismatch, sema.DiagKindReadonly}:          "Error_Readonly",
	{sema.RuleSemaAssignMismatch, sema.DiagKindUnsupportedTarget}: "Error_UnknownAssignmentTargetType",

	{sema.RuleSemaReturnMismatch, sema.DiagKindMustReturn}:       "Error_MustReturnValue",
	{sema.RuleSemaReturnMismatch, sema.DiagKindMissingReturn}:    "Error_MissingReturn",
	{sema.RuleSemaReturnMismatch, sema.DiagKindAsyncReturn}:      "Error_NoReturnInAsyncFunc",
	{sema.RuleSemaReturnMismatch, sema.DiagKindVoidReturn}:       "Error_NoReturnTypeDeclared",
	{sema.RuleSemaReturnMismatch, sema.DiagKindEventReturnValue}: "Error_NoReturnValueInEvent",

	{sema.RuleSemaJumpOutsideLoop, sema.DiagKindBreak}:    "Error_MisplacedBreak",
	{sema.RuleSemaJumpOutsideLoop, sema.DiagKindContinue}: "Error_MisplacedContinue",

	{sema.RuleSemaCallMode, sema.DiagKindListenerArity}:        "Error_ArgsCountMissMatch",
	{sema.RuleSemaCallMode, sema.DiagKindCallUndefEvent}:       "Error_CallUndefEvent",
	{sema.RuleSemaCallMode, sema.DiagKindOutParam}:             "Error_DefaultValueOnOutParam",
	{sema.RuleSemaCallMode, sema.DiagKindRequiredAfterDefault}: "Error_RequiredParamAfterDefault",
	{sema.RuleSemaCallMode, sema.DiagKindDefaultNotSupported}:  "Error_NotSupportFeature",
	{sema.RuleSemaCallMode, sema.DiagKindOutParamMiss}:         "Error_OutParamMissAssignment",
	{sema.RuleSemaCallMode, sema.DiagKindAsyncCallNotAsync}:    "Error_AsyncCallFuncWithNotAsync",
	{sema.RuleSemaCallMode, sema.DiagKindFuncDefMissAsync}:     "Error_FuncDefMissAsync",

	{sema.RuleSemaCallNone, sema.DiagKindCallMemberNonstatic}:      "Error_CallMemberNotStatic",
	{sema.RuleSemaCallNone, sema.DiagKindCallArity}:                "Error_ArgsCountMissMatch",
	{sema.RuleSemaCallNone, sema.DiagKindCallUndefAPI}:             "Error_CallUndefAPI",
	{sema.RuleSemaCallNone, sema.DiagKindValueFuncNonValue}:        "Error_ValueFuncNonValue",
	{sema.RuleSemaCallNone, sema.DiagKindNotAGraph}:                "Error_NotAGraph",
	{sema.RuleSemaCallNone, sema.DiagKindCallArgNotFit}:            "Error_AssignmentTypeNotMatch",
	{sema.RuleSemaCallNone, sema.DiagKindParamIsOut}:               "Error_ParamIsOut",
	{sema.RuleSemaCallNone, sema.DiagKindCallFuncByInvalidFuncExp}: "Error_CallFuncByInvalidFuncExp",
	{sema.RuleSemaCallNone, sema.DiagKindParamIsNotOut}:            "Error_ParamIsNotOut",
	{sema.RuleSemaDuplicate, sema.DiagKindPartialDuplicate}:        "Error_PartialDuplicate",
	{sema.RuleSemaDuplicate, sema.DiagKindDuplicateIdentifier}:     "Error_DuplicateIdentifier",
	{sema.RuleSemaUserAPIInFCC, sema.DiagKindUserAPIInFCC}:         "Error_UserAPIInFCC",

	{sema.RuleSemaImport, sema.DiagKindPackageAliasDuplicate}: "Error_PackageAliasDuplicate",
	{sema.RuleSemaImport, sema.DiagKindRefFcgInFcc}:           "Error_RefFcgInFcc",
	{sema.RuleSemaImport, sema.DiagKindPackageNotExist}:       "Error_PackageNotExist",
	{sema.RuleSemaImport, sema.DiagKindPackageCircularRef}:    "Error_PackageCircularRef",
	{sema.RuleSemaImport, sema.DiagKindClientServerRef}:       "Error_ClientAndServerScriptRef",
}

// stockCodeByRule is the kind-insensitive default for rules
// with one stock code (or one dominant code for every kind
// not refined above).
var stockCodeByRule = map[contract.RuleID]string{
	sema.RuleSemaTypeUnknown:     "Error_TypeUndefined",
	sema.RuleSemaAmbiguousName:   "Error_IdentifierAmbiguous",
	sema.RuleSemaDuplicate:       "Error_IdentifierRedefinition",
	sema.RuleSemaSwitchDefault:   "Error_SwitchDefault",
	sema.RuleSemaImport:          "Error_FilePathNotExist",
	sema.RuleSemaBareCollection:  "Error_GenericMissTypeDecl",
	sema.RuleSemaEnumDeclInvalid: "Error_EnumElementTypeMismatch",
	sema.RuleSemaUnresolvedName:  "Error_IdentifierUndefined",
	sema.RuleSemaAssignMismatch:  "Error_AssignmentTypeNotMatch",
}

// StockErrorCode maps one error diagnostic to its stock
// Error_* code via the tables above: exact (rule, kind)
// first, then the rule default. The second result is false
// when no fixture-verified mapping exists — callers must
// not invent one.
func StockErrorCode(d contract.Diagnostic) (string, bool) {
	if d.Severity != contract.SeverityError {
		return "", false
	}
	if code, ok := stockCodeByRuleKind[stockRuleKindKey{Rule: d.Rule, Kind: d.Kind}]; ok {
		return code, true
	}
	code, ok := stockCodeByRule[d.Rule]
	return code, ok
}

// IsSyntaxDiagnostic reports a frontend lex/parse error.
// Stock prints these as plain messages (ANTLR wording) with
// no bracketed code; they render the same way here with our
// (clearer) message text.
func IsSyntaxDiagnostic(d contract.Diagnostic) bool {
	return d.Rule == contract.RuleFrontendParseError || d.Rule == contract.RuleFrontendLexError
}

// sortedAllDiagnostics is the shared presentation order:
// synthetic abort markers dropped, sorted by span then
// rule/kind/message. No error cap (the text renderer adds
// the stock 20-error cap on top; JSON consumers want all).
func sortedAllDiagnostics(diags []contract.Diagnostic) []contract.Diagnostic {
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
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Message, b.Message),
		)
	})
	return shown
}

func sortedShownDiagnostics(diags []contract.Diagnostic) []contract.Diagnostic {
	shown := sortedAllDiagnostics(diags)
	// Stock caps presented errors at 20 (probes
	// 2026-12-31: 30-func/30-file broken inputs print
	// exactly 20 Error_ records); warnings are uncapped.
	// The internal bag stays complete (fail-closed logic
	// is unaffected); this only bounds presentation.
	errs := 0
	capped := shown[:0]
	for _, d := range shown {
		if d.Severity == contract.SeverityError {
			errs++
			if errs > 20 {
				continue
			}
		}
		capped = append(capped, d)
	}
	return capped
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
