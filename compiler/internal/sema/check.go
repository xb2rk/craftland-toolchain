package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// Diagnostic rules emitted by the checker. Declared here beside
// the checker that emits them (contract.RuleID stays Phase 1-2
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
	// outputs + deferOut implement V1 commitOutputs timing:
	// while deferOut > 0 (checking a control header), out-var
	// declarations queue instead of defining; endHeader commits
	// them into the current scope before the body is checked.
	outputs  *OutputBuffer
	deferOut int
	// graphs resolves cross-graph field types (declared, then
	// memoized on-demand inference via inferGraphField).
	graphs *GraphResolver
}

// CheckProgram walks already-parsed files once and records a
// Resolved verdict per node. It consumes the Phase 3 pure cores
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
		if s.ID.Owner != "" || s.ID.Origin == OriginProject {
			continue
		}
		var sig ast.Signature
		switch d := s.Decl.(type) {
		case *ast.FuncHeaderDecl:
			sig = d.Sig
		case *ast.FuncDecl:
			sig = d.Sig
		case *ast.DeclareFuncDecl:
			sig = d.Sig
		default:
			continue
		}
		c.mod = moduleOf(s.ID)
		for _, prm := range sig.Params {
			h, ok := c.resolveType(prm.Type)
			if prm.Default != nil && ok {
				c.checkExprExpected(prm.Default, h)
			}
		}
	}
	c.mod = saveMod
}

func (c *checker) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	c.bag.Errorf(rule, contract.PhaseSema, span, format, args...)
}

func (c *checker) record(n ast.Node, r Resolved) {
	if n == nil {
		return
	}
	c.res.ByNode[n] = r
}
