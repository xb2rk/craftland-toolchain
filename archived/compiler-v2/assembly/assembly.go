package assembly

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/wire"
)

// EmitAssembly encodes one .fcc header file into a stock-shaped .fccb envelope
// (F-M4B-004/005): top-level f2 -> {f1 TypeTree, f2 CustomEnumData,
// f3 CustomEventData, f5 display path}. Header files always get an assembly;
// graph files only when they declare assembly-shaped decls (V1 assembly.go).
func EmitAssembly(f *ast.File, bf *sema.BoundFile, lookup *dialect.Lookup, displayPath string) (string, []byte, []contract.Diagnostic) {
	c := &diag.Collector{}
	abi := lookup.ABI()
	out := &asmOut{}
	for _, d := range f.Decls {
		switch v := d.(type) {
		case *ast.EnumDecl:
			emitEnum(lookup, bf, v, c, out)
		case *ast.AliasDecl:
			emitAlias(lookup, bf, v, out)
		case *ast.DefineFuncPointDecl:
			// Function-point declarations carry no runtime type entry (V1).
		case *ast.TupleDecl:
			emitTuple(lookup, bf, v, c, out)
		case *ast.ComponentDecl:
			emitComponent(lookup, bf, v, c, out)
		case *ast.EventDecl:
			if v.Body == nil {
				emitEvent(lookup, bf, v, out)
			}
		}
	}
	isHeader := strings.HasSuffix(displayPath, ".fcc") || strings.HasSuffix(displayPath, ".fcgt")
	if !isHeader && len(out.typeMap) == 0 && len(out.enums) == 0 && len(out.events) == 0 {
		return "", nil, c.Sorted()
	}
	tt := schemaOf(lookup, "TypeTree")
	for _, m := range out.typeMap {
		tt.Fields = append(tt.Fields, contract.Field{No: fieldNoOf(lookup, "TypeTree", "TypeMap"), Value: contract.MsgVal(m)})
	}
	for _, m := range out.props {
		tt.Fields = append(tt.Fields, contract.Field{No: fieldNoOf(lookup, "TypeTree", "CmpProps"), Value: contract.MsgVal(m)})
	}
	for _, m := range out.comps {
		tt.Fields = append(tt.Fields, contract.Field{No: fieldNoOf(lookup, "TypeTree", "Components"), Value: contract.MsgVal(m)})
	}
	asm := schemaOf(lookup, "Assembly")
	if len(tt.Fields) > 0 {
		setField(&asm, lookup, "Assembly", "CustomTypeMap", contract.MsgVal(tt))
	}
	for _, m := range out.enums {
		asm.Fields = append(asm.Fields, contract.Field{No: fieldNoOf(lookup, "Assembly", "CustomEnumData"), Value: contract.MsgVal(m)})
	}
	for _, m := range out.events {
		asm.Fields = append(asm.Fields, contract.Field{No: fieldNoOf(lookup, "Assembly", "CustomEventData"), Value: contract.MsgVal(m)})
	}
	setField(&asm, lookup, "Assembly", "OriginalScriptPath", contract.StrVal(displayPath))
	inner, err := wire.Encode(asm, lookup)
	if err != nil {
		_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError, Phase: contract.PhaseEmit, Message: err.Error()})
		return "", nil, c.Sorted()
	}
	blob := wire.WrapBlob(inner, abi.GraphEnvelopeNo)
	name := emit.GraphIDFromPath(displayPath, abi.GraphIDPrefixHex) + abi.FCCBSuffix
	return name, blob, c.Sorted()
}
