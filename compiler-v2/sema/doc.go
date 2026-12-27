// Package sema is the single semantic analysis and symbol-resolution package
// for compiler-v2. It replaces the earlier ad-hoc bind package with four
// explicit, immutable structures derived from the reviewed authority:
//
//   - Registry: four-layer declaration registry (mirror, EditorGen, headers, project)
//   - CarrierRegistry: data-driven carrier/operator/vector ABI actor
//   - TypeSystem: recursive TypeRef identity and context-specific conversion
//   - CallTable: owner-scoped signatures, out parameters, overload ambiguity
//
// Authority: GRAMMAR.md (§3-§11), FCGParser.g4, docs/OB56-COMPILER-REWRITE-SPEC.md
// §3, BuiltinSymbol.json, EditorGenSymbol.json/EditorGenLib.fcc, and stock
// compiler expected matrices. No project name, enum name, graph name or
// diagnostic-driven special case lives in this package.
package sema
