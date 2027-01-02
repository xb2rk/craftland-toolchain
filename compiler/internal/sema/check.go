package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// Diagnostic rules emitted by the checker. Declared here beside
// the checker that emits them (contract.RuleID stays -2
// vocabulary); parity maps these to stock error codes later.
const (
	RuleSemaUnresolvedName        contract.RuleID = "sema.unresolved_name"
	RuleSemaAmbiguousName         contract.RuleID = "sema.ambiguous_name"
	RuleSemaTypeUnknown           contract.RuleID = "sema.type_unknown"
	RuleSemaAssignMismatch        contract.RuleID = "sema.assign_mismatch"
	RuleSemaReturnMismatch        contract.RuleID = "sema.return_mismatch"
	RuleSemaConditionInvalid      contract.RuleID = "sema.condition_invalid"
	RuleSemaOperandInvalid        contract.RuleID = "sema.operand_invalid"
	RuleSemaJumpOutsideLoop       contract.RuleID = "sema.jump_outside_loop"
	RuleSemaSwitchDefault         contract.RuleID = "sema.switch_default"
	RuleSemaCallNone              contract.RuleID = "sema.call_none"
	RuleSemaCallAmbiguous         contract.RuleID = "sema.call_ambiguous"
	RuleSemaCallMode              contract.RuleID = "sema.call_mode"
	RuleSemaOutArg                contract.RuleID = "sema.out_arg"
	RuleSemaPlatform              contract.RuleID = "sema.platform"
	RuleSemaImport                contract.RuleID = "sema.import"
	RuleSemaUnhandled             contract.RuleID = "sema.unhandled"
	RuleSemaEnumDeclInvalid       contract.RuleID = "sema.enum_decl_invalid"
	RuleSemaBareCollection        contract.RuleID = "sema.bare_collection_literal"
	RuleSemaDuplicate             contract.RuleID = "sema.duplicate_identifier"
	RuleSemaTupleRecursiveDefault contract.RuleID = "sema.tuple_recursive_default"
	// RuleSemaUserAPIInFCC: a func header declaration in a
	// project .fcc file (stock Error_UserAPIInFCC; REA
	// sweep 2027-01-02, EnterFuncHeaderDecl site).
	RuleSemaUserAPIInFCC contract.RuleID = "sema.user_api_in_fcc"
)

// RuleID is checker diagnostic vocabulary shorthand.
type RuleID = contract.RuleID

type checker struct {
	reg      *Registry
	gate     PlatformGate
	rec      *ElementEnumRecorder
	res      *CheckResult
	bag      *contract.Bag
	file     *ast.File
	mod      Module
	graph    *ast.GraphDecl
	graphID  SymbolID
	hasGraph bool
	fields   map[string]fieldInfo
	scopes   []map[string]localVar
	loops    *LoopState
	rets     []retCtx
	// outputs + deferOut implement commitOutputs timing:
	// while deferOut > 0 (checking a control header), out-var
	// declarations queue instead of defining; endHeader commits
	// them into the current scope before the body is checked.
	outputs  *OutputBuffer
	deferOut int
	// litErrSeen caps uncompilable-literal diagnostics at
	// the first per function (reset in checkGraph and
	// checkFuncDecl): stock's binder aborts the function
	// at the first uncompilable literal, so later bad
	// spellings in the same body never report (probes
	// I4P12/I4P18).
	litErrSeen bool
	// unresolvedSeen caps unresolved-name diagnostics at
	// the first per function (reset with litErrSeen):
	// stock's binder aborts the function at the first
	// unresolved name, so later failures in the same body
	// (including second decl-init Nil cascades) stay
	// silent (probes 2026-12-31 u1/u6/u8; two funcs each
	// report their own first failure, u4).
	unresolvedSeen bool
	// remotePlatform marks modules imported by the
	// current file whose graph platform is opposite to
	// this file's graph (ClientAndServerScriptRef at the
	// import; per-call platform diags for their members
	// are suppressed in favor of the import diag).
	remotePlatform map[Module]bool
	// partialSeen tracks partial component names already
	// declared in the current file (reset per file):
	// a second partial of a based type in one file is
	// Error_PartialDuplicate (probes 2026-12-31 pd2).
	partialSeen map[string]bool
	// enumMissSeen caps enum member-miss diagnostics at
	// the first per (file module, function, enum): stock
	// resolves enum members through a per-function cache,
	// so later missing members of the same enum in the
	// same function stay silent (probes 2026-12-31).
	enumMissSeen map[enumMissKey]bool
	// graphs resolves cross-graph field types (declared, then
	// memoized on-demand inference via inferGraphField).
	graphs *GraphResolver
	// fnName/fnSpan name the innermost enclosing function
	// for async-call diagnostics (stock
	// Error_FuncDefMissAsync names the caller); anon funcs
	// render as AnonFunc:line:col.
	fnName string
	fnSpan contract.Span
	// dupDeclNames holds names declared more than once in
	// the current header file (already diagnosed as
	// IdentifierRedefinition); their self-name resolution
	// checks are skipped to avoid cascading TypeUnknown
	// diagnostics at each duplicate decl.
	dupDeclNames map[string]bool
}

// CheckProgram walks already-parsed files once and records a
// Resolved verdict per node. It consumes the pure cores
// (cast/call/operators/control/collections/vector/tuple/graph
// refs/element-enums/platform) and owns only the traversal:
// scopes, expected-type propagation, candidate gathering, and
// member resolution. It never allocates IDs (alloc freeze is
// the session boundary) and never touches disk.
func CheckProgram(reg *Registry, files []*ast.File, gate PlatformGate) CheckResult {
	res := CheckResult{
		ByNode:      map[ast.Node]Resolved{},
		Sigs:        map[ast.Node]ResolvedSig{},
		Fields:      map[*ast.FieldDecl]ResolvedField{},
		Diags:       &contract.Bag{},
		Elements:    NewElementEnumRecorder(),
		TypesBySpan: map[contract.Span]TypeHandle{},
	}
	c := &checker{reg: reg, gate: gate, rec: res.Elements, res: &res, bag: res.Diags, loops: &LoopState{}, outputs: NewOutputBuffer()}
	c.graphs = NewGraphResolver(reg, c.inferGraphField)
	c.checkImportCycles()
	for _, f := range files {
		if f == nil {
			continue
		}
		c.checkFile(f)
	}
	c.checkTupleRecursiveDefaults()
	c.recordUnwalkedSignatures()
	return res
}

// recordUnwalkedSignatures records verdicts for the parameter
// types and basic-literal defaults of builtin/editor header
// declarations. The checker walks project files only, but
// lower pads omitted trailing call defaults from stock header
// signatures (e.g. ColorRGB's `a int = 255`) and copies
// verdicts by span/node — lower/emit never resolve types
// themselves (archguard). Recording stays in the checker,
// which owns resolution; bodies of stock headers do not exist.
func (c *checker) recordUnwalkedSignatures() {
	saveMod := c.mod
	for i := range c.reg.symbols {
		s := &c.reg.symbols[i]
		if s.ID.Owner != "" || s.ID.Module.Origin == OriginProject {
			continue
		}
		var sig ast.Signature
		var async bool
		switch d := s.Decl.(type) {
		case *ast.FuncHeaderDecl:
			sig, async = d.Sig, d.Async
		case *ast.FuncDecl:
			sig, async = d.Sig, d.Async
		case *ast.DeclareFuncDecl:
			sig, async = d.Sig, d.Async
		default:
			continue
		}
		c.mod = s.ID.Module
		rs := ResolvedSig{Async: async}
		for _, prm := range sig.Params {
			rp := ResolvedParam{Name: prm.Name, NameSpan: prm.NameSpan, DeclSpan: paramDeclSpan(prm), Out: prm.Out}
			if h, ok := c.resolveType(prm.Type); ok {
				rp.Type, rp.HasType = h, true
				if prm.Default != nil {
					c.checkExprExpected(prm.Default, h)
				}
			}
			rs.Params = append(rs.Params, rp)
		}
		// Result mirrors the former lower fallback exactly:
		// only a span-recorded result type counts (unwalked
		// header results were never span-recorded, so they
		// stay absent rather than newly resolved here).
		if sig.Result != nil {
			if h, ok := c.res.TypesBySpan[sig.Result.Span()]; ok {
				rs.Result, rs.HasResult = h, true
			}
		}
		c.res.Sigs[s.Decl] = rs
	}
	c.mod = saveMod
}

// Diagnostic sub-classifications (contract.DiagKind) for
// the rules whose stock presentation depends on the shape
// of the failure. The backend maps (Rule, Kind) to stock
// codes in one table; producers never encode the shape in
// message text. Kinds with no presentation entry stay
// unmapped (fallback to stock) by design.
const (
	// RuleSemaOperandInvalid families. The first five values
	// are the operator-matrix category spellings, shared by
	// expression and compound diagnostics.
	DiagKindOperandArith   contract.DiagKind = "arithmetic"
	DiagKindOperandVector  contract.DiagKind = "vector"
	DiagKindOperandCompare contract.DiagKind = "comparison"
	DiagKindOperandLogic   contract.DiagKind = "logic"
	DiagKindOperandBitwise contract.DiagKind = "bitwise"
	DiagKindOperandGeneric contract.DiagKind = "generic"
	DiagKindUncompilable   contract.DiagKind = "uncompilable"
	DiagKindCastComponent  contract.DiagKind = "cast_component"
	// DiagKindAsTypeUnknownExp: cast of a composite
	// literal operand (stock Error_AsTypeUnknownExp at
	// the `as` token; REA-trace ParseExpOPExpr dispatch).
	DiagKindAsTypeUnknownExp      contract.DiagKind = "as_type_unknown_exp"
	DiagKindCastEnumDiff          contract.DiagKind = "cast_enum_diff"
	DiagKindCastNotSupport        contract.DiagKind = "cast_not_support"
	DiagKindCastTupleSource       contract.DiagKind = "cast_tuple_source"
	DiagKindCastGeneric           contract.DiagKind = "cast_generic"
	DiagKindIndexInvalid          contract.DiagKind = "index_invalid"
	DiagKindLocString             contract.DiagKind = "locstring"
	DiagKindVectorLiteral         contract.DiagKind = "vector_literal"
	DiagKindQuaternionVar         contract.DiagKind = "quaternion_var"
	DiagKindUnsupportedDynamicRef contract.DiagKind = "unsupported_dynamic_ref"
	DiagKindPackageAliasDuplicate contract.DiagKind = "package_alias_duplicate"
	DiagKindRefFcgInFcc           contract.DiagKind = "ref_fcg_in_fcc"
	DiagKindPackageNotExist       contract.DiagKind = "package_not_exist"
	DiagKindPackageCircularRef    contract.DiagKind = "package_circular_ref"
	// DiagKindClientServerRef: a graph file imports a
	// graph file of the opposite platform (stock
	// Error_ClientAndServerScriptRef at the import).
	DiagKindClientServerRef     contract.DiagKind = "client_server_ref"
	DiagKindListLiteral         contract.DiagKind = "list_literal"
	DiagKindGenericMismatch     contract.DiagKind = "generic_mismatch"
	DiagKindMapLiteral          contract.DiagKind = "map_literal"
	DiagKindTupleField          contract.DiagKind = "tuple_field"
	DiagKindTuplePlan           contract.DiagKind = "tuple_plan"
	DiagKindTupleFieldDup       contract.DiagKind = "tuple_field_duplicate"
	DiagKindTupleFieldUndefined contract.DiagKind = "tuple_field_undefined"
	DiagKindTupleFieldMismatch  contract.DiagKind = "tuple_field_type_mismatch"
	DiagKindTupleTypeUndefined  contract.DiagKind = "tuple_type_undefined"
	// DiagKindUnableDetermineLocal: a local var whose
	// declared type fails to resolve and which has no
	// initializer to infer from (stock
	// Error_UnableDetermineLocalVarType at the var name).
	DiagKindUnableDetermineLocal contract.DiagKind = "unable_determine_local"
	DiagKindComponentAccess      contract.DiagKind = "component_accessor"
	DiagKindFieldSelfInit        contract.DiagKind = "field_self_init"
	// DiagKindPropInitNotConst: field initializer is a
	// qualified cross-graph field reference (stock
	// Error_PropInitNotConst; own-graph bare refs are legal).
	DiagKindPropInitNotConst contract.DiagKind = "prop_init_not_const"
	// DiagKindDomainPassedAsValue: a component/graph
	// domain name used as a value (stock
	// Error_DomainPassedAsValue at the name token).
	DiagKindDomainPassedAsValue contract.DiagKind = "domain_passed_as_value"
	// DiagKindEnumValueAccess: member access on an enum
	// typed value (stock Error_NotSupportFeature).
	DiagKindEnumValueAccess contract.DiagKind = "enum_value_access"
	DiagKindSwitchOperands  contract.DiagKind = "switch_operands"
	DiagKindForRange        contract.DiagKind = "for_range"
	DiagKindForIndex        contract.DiagKind = "for_index"
	// DiagKindForStepOmitted: two-part for-index whose
	// bounds are not both constant literals (stock
	// Error_ForLoopStepValueOmitted).
	DiagKindForStepOmitted  contract.DiagKind = "for_step_omitted"
	DiagKindIncrement       contract.DiagKind = "increment"
	DiagKindUnknownCompound contract.DiagKind = "unknown_compound"

	// RuleSemaAssignMismatch shapes.
	DiagKindModifyScriptFunc  contract.DiagKind = "modify_script_func"
	DiagKindModifyScriptEvent contract.DiagKind = "modify_script_event"
	DiagKindReadonly          contract.DiagKind = "readonly"
	DiagKindUnsupportedTarget contract.DiagKind = "unsupported_target"
	DiagKindIndexKey          contract.DiagKind = "index_key"
	DiagKindInitializer       contract.DiagKind = "initializer"
	DiagKindGraphWrite        contract.DiagKind = "graph_write"
	DiagKindValueNotFit       contract.DiagKind = "value_not_fit"
	DiagKindResultNotFit      contract.DiagKind = "result_not_fit"

	// RuleSemaReturnMismatch shapes.
	DiagKindMustReturn    contract.DiagKind = "must_return"
	DiagKindMissingReturn contract.DiagKind = "missing_return"
	DiagKindAsyncReturn   contract.DiagKind = "async_return"
	DiagKindVoidReturn    contract.DiagKind = "void_return"
	// DiagKindEventReturnValue: return with a value inside
	// an event listener (stock Error_NoReturnValueInEvent,
	// anchored at the value).
	DiagKindEventReturnValue contract.DiagKind = "event_return_value"

	// RuleSemaJumpOutsideLoop shapes.
	DiagKindBreak    contract.DiagKind = "break"
	DiagKindContinue contract.DiagKind = "continue"

	// RuleSemaCallNone shapes.
	DiagKindCallMemberNonstatic contract.DiagKind = "call_member_nonstatic"
	DiagKindCallArity           contract.DiagKind = "call_arity"
	DiagKindCallGeneric         contract.DiagKind = "call_generic"
	// DiagKindCallArgNotFit: a unique call candidate whose
	// argument does not fit its parameter (stock presents
	// this as an assignment mismatch at the argument).
	DiagKindCallArgNotFit contract.DiagKind = "call_arg_not_fit"
	// DiagKindParamIsOut/NotOut: call argument out-shape
	// mismatches in either direction (stock
	// Error_ParamIsOut / Error_ParamIsNotOut).
	DiagKindParamIsOut        contract.DiagKind = "param_is_out"
	DiagKindParamIsNotOut     contract.DiagKind = "param_is_not_out"
	DiagKindValueFuncNonValue contract.DiagKind = "value_func_non_value"
	DiagKindCallUndefAPI      contract.DiagKind = "call_undef_api"
	DiagKindNotAGraph         contract.DiagKind = "not_a_graph"
	// DiagKindCallFuncByInvalidFuncExp: call through an
	// expression whose type is not a function (stock
	// Error_CallFuncByInvalidFuncExp at the callee).
	DiagKindCallFuncByInvalidFuncExp contract.DiagKind = "call_func_by_invalid_func_exp"

	// RuleSemaCallMode shapes.
	DiagKindListenerArity contract.DiagKind = "listener_arity"
	// DiagKindCallUndefEvent: listener bound to an event
	// header that does not exist (stock
	// Error_CallUndefEvent at the event name).
	DiagKindCallUndefEvent       contract.DiagKind = "call_undef_event"
	DiagKindOutParam             contract.DiagKind = "out_param"
	DiagKindRequiredAfterDefault contract.DiagKind = "required_after_default"
	DiagKindDefaultNotSupported  contract.DiagKind = "default_not_supported"
	DiagKindOutParamMiss         contract.DiagKind = "out_param_miss"
	DiagKindAsyncCallNotAsync    contract.DiagKind = "async_call_not_async"
	DiagKindFuncDefMissAsync     contract.DiagKind = "func_def_miss_async"

	// RuleSemaUnresolvedName shapes.
	DiagKindUndefined                 contract.DiagKind = "undefined"
	DiagKindUndefinedDomain           contract.DiagKind = "undefined_in_domain"
	DiagKindSymbolIdentifierUndefined contract.DiagKind = "symbol_identifier_undefined"
	DiagKindPartialTypeMismatch       contract.DiagKind = "partial_type_mismatch"
	// DiagKindNotAGraphOrComponent: entity<Arg> accessor
	// whose Arg is neither graph nor component (stock
	// Error_NotAGraphOrComponent at the Arg type token).
	DiagKindNotAGraphOrComponent contract.DiagKind = "not_a_graph_or_component"
	// DiagKindPartialDuplicate: second partial declaration
	// of a type that already has a partial in the same
	// file (stock Error_PartialDuplicate).
	DiagKindPartialDuplicate contract.DiagKind = "partial_duplicate"
	// DiagKindDuplicateIdentifier: second declaration of
	// the same name within one graph-member collection
	// (fields, funcs, event listeners; stock
	// Error_DuplicateIdentifier, REA sweep 2027-01-02).
	// Emitted alongside the redefinition diagnostic for
	// field/func duplicates; alone for listener duplicates.
	DiagKindDuplicateIdentifier contract.DiagKind = "duplicate_identifier"
	// DiagKindUserAPIInFCC: func header declaration in a
	// project .fcc file (stock Error_UserAPIInFCC).
	DiagKindUserAPIInFCC contract.DiagKind = "user_api_in_fcc"

	// RuleSemaPlatform shapes (by stock meaning).
	DiagKindPlatformClientOnly contract.DiagKind = "platform_client_only"
	DiagKindPlatformServerOnly contract.DiagKind = "platform_server_only"
)

func (c *checker) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	c.bag.Errorf(rule, contract.PhaseSema, span, format, args...)
}

// diagk is diag with a typed sub-classification; the
// presentation layer maps (rule, kind) to stock codes.
func (c *checker) diagk(rule contract.RuleID, kind contract.DiagKind, span contract.Span, format string, args ...any) {
	c.bag.ErrorKind(rule, kind, contract.PhaseSema, span, format, args...)
}

// diagUnresolvedName reports an unresolved bare name at
// most once per function (unresolvedSeen): stock's binder
// aborts the function at the first unresolved name, so
// later failures in the same body stay silent.
func (c *checker) diagUnresolvedName(name string, span contract.Span) {
	if c.unresolvedSeen {
		return
	}
	c.unresolvedSeen = true
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, span, "unresolved name %s", name)
}

// diagUncompilable reports an uncompilable literal at
// bind, at most once per function (litErrSeen): stock's
// binder aborts the function at the first bad spelling.
func (c *checker) diagUncompilable(span contract.Span, msg string) {
	if c.litErrSeen {
		return
	}
	c.litErrSeen = true
	c.diagk(RuleSemaOperandInvalid, DiagKindUncompilable, span, "%s", msg)
}

func (c *checker) record(n ast.Node, r Resolved) {
	if n == nil {
		return
	}
	c.res.ByNode[n] = r
	if r.HasType && r.Type.Valid() {
		c.res.TypeOrder = append(c.res.TypeOrder, r.Type)
	}
}
