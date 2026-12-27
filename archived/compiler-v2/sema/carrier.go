package sema

import (
	"strconv"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
)

// CarrierRegistry owns every carrier fact and operator ABI decision. Facts
// come from the pinned descriptor + mirror, never from string switches spread
// across bind/lower/emit (docs/ARCHITECTURE.md:26, V1 carrier/carrier.go:301).
type CarrierRegistry struct {
	lookup *dialect.Lookup
	mirror *builtin.Index
	byID   map[uint64]dialect.CarrierSpec
	byName map[string]dialect.CarrierSpec
	vector map[uint64]map[string]string // mirror carrier ID -> operator -> Math.fcc API
}

// NewCarrierRegistry builds the immutable actor from the pinned generation.
func NewCarrierRegistry(lookup *dialect.Lookup, mirror *builtin.Index) *CarrierRegistry {
	r := &CarrierRegistry{
		lookup: lookup, mirror: mirror,
		byID: map[uint64]dialect.CarrierSpec{}, byName: map[string]dialect.CarrierSpec{},
		vector: map[uint64]map[string]string{},
	}
	if lookup == nil {
		return r
	}
	for _, c := range lookup.Descriptor().Carriers {
		r.byID[uint64(c.ID)] = c
		r.byName[c.Name] = c
	}
	for _, v := range lookup.Descriptor().VectorABIs {
		// Only accept intrinsics whose API ID is pinned by the paired Math.fcc mirror.
		abi := map[string]string{}
		for op, name := range v.Binary {
			if mirror != nil {
				if _, ok := mirror.APIsByFile["Math.fcc"][name]; ok {
					abi[op] = name
				}
			}
		}
		if len(abi) > 0 {
			r.vector[v.CarrierID] = abi
		}
	}
	return r
}

// IsVector reports whether a carrier ID has a verified vector intrinsic ABI.
func (r *CarrierRegistry) IsVector(id uint64) bool {
	_, ok := r.vector[id]
	return ok
}

// VectorIntrinsic returns the Math.fcc API name and mirror ID for a vector
// binary operator, if pinned (V1 bind/vector_expr.go:48-55,136-146).
func (r *CarrierRegistry) VectorIntrinsic(id uint64, op ast.BinaryOp) (string, uint64, bool) {
	text := binaryOpText(op)
	if text == "" {
		return "", 0, false
	}
	name, ok := r.vector[id][text]
	if !ok || r.mirror == nil {
		return "", 0, false
	}
	apiID, ok := r.mirror.APIsByFile["Math.fcc"][name]
	return name, apiID, ok
}

func binaryOpText(op ast.BinaryOp) string {
	switch op {
	case ast.BinAdd:
		return "+"
	case ast.BinSub:
		return "-"
	case ast.BinMul:
		return "*"
	}
	return ""
}

// BinaryCarrier resolves the result carrier of an arithmetic/bitwise operator
// from the two operand carriers (V1 bind/operators.go:85-140,
// bind/vector_expr.go:136-146). Returns ("", false) when invalid.
func (r *CarrierRegistry) BinaryCarrier(op ast.BinaryOp, left, right string) (string, bool) {
	lid := r.typeID(left)
	rid := r.typeID(right)
	// Vector ABI takes priority over scalar promotion.
	if lid != 0 || rid != 0 {
		for id := range r.vector {
			if lid == id || rid == id {
				if _, _, ok := r.VectorIntrinsic(id, op); ok {
					return r.carrierName(id), true
				}
			}
		}
	}
	if op == ast.BinAnd || op == ast.BinOr || op == ast.BinXor ||
		op == ast.BinShl || op == ast.BinShr {
		if left == "int" && right == "int" {
			return "int", true
		}
		return "", false
	}
	if op != ast.BinAdd && op != ast.BinSub && op != ast.BinMul &&
		op != ast.BinDiv && op != ast.BinMod {
		return "", false
	}
	if op == ast.BinAdd && (left == "string" || right == "string") {
		return "string", true
	}
	if !r.isNumeric(left) || !r.isNumeric(right) {
		return "", false
	}
	if op == ast.BinMod && (left == "BigFloat" || right == "BigFloat") {
		return "", false
	}
	for _, c := range []string{"BigFloat", "float", "Number"} {
		if left == c || right == c {
			return c, true
		}
	}
	return "int", true
}

// numericCarrierNames is the single numeric-carrier set for the package
// (V1 carrier/carrier.go numeric carriers); storageCarrierNames is the
// single set of names that project to themselves as wire storage.
var (
	numericCarrierNames = map[string]bool{
		"int": true, "float": true, "Number": true, "BigFloat": true, "int64": true,
	}
	storageCarrierNames = map[string]bool{
		"bool": true, "int": true, "int64": true, "float": true, "string": true,
		"Number": true, "Vector3": true, "Vector2": true,
	}
	// scalarCarrierNames is the full primitive set for carrier resolution
	// (V1 carrier Table.IsValueCarrier names plus Type/Color/object).
	scalarCarrierNames = map[string]bool{
		"bool": true, "int": true, "int64": true, "float": true, "string": true,
		"Number": true, "BigFloat": true, "Color": true, "Type": true,
		"Vector2": true, "Vector3": true, "Quaternion": true, "object": true,
	}
)

func (r *CarrierRegistry) isNumeric(name string) bool {
	return numericCarrierNames[name]
}

func (r *CarrierRegistry) typeID(name string) uint64 {
	if r.mirror == nil {
		return 0
	}
	return r.mirror.TypesByName[name]
}

func (r *CarrierRegistry) carrierName(id uint64) string {
	if r.mirror == nil {
		return ""
	}
	for name, tid := range r.mirror.TypesByName {
		if tid == id {
			return name
		}
	}
	return ""
}

// IsVectorCarrier reports whether name resolves to a vector mirror ID.
func (r *CarrierRegistry) IsVectorCarrier(name string) bool {
	return r.IsVector(r.typeID(name))
}

// ZeroValue returns the stock wire zero for a carrier (V1
// carrier/carrier.go:241-248, 301-442; F-M4B-006 float as f32).
func (r *CarrierRegistry) ZeroValue(name string) contract.FieldValue {
	switch name {
	case "bool", "int":
		return contract.IntVal(0)
	case "string":
		return contract.StrVal("")
	case "float", "Number":
		return contract.FloatVal(0)
	case "int64":
		// Stock omits f17 for boxed int64 zero (V1 compwire/value.go:46-52).
		return contract.MsgVal(contract.WireMessage{})
	case "Vector2", "Vector3", "Quaternion", "BigFloat":
		// Vector/BigFloat zero payloads drop every zero component (V1
		// compwire/value.go:57-82), i.e. an empty sub-message.
		return contract.MsgVal(contract.WireMessage{})
	default:
		return contract.IntVal(0)
	}
}

// LiteralKind classifies an atomic literal by carrier (V1
// carrier/carrier.go:141-153, 305-442).
func (r *CarrierRegistry) LiteralKind(lit *ast.LitExpr) string {
	if lit == nil {
		return ""
	}
	switch lit.Kind {
	case ast.LitInt:
		return "int"
	case ast.LitFloat:
		return "float"
	case ast.LitBool:
		return "bool"
	case ast.LitString:
		return "string"
	case ast.LitColor:
		return "Color"
	}
	return ""
}

// VectorArity returns the component count of a vector carrier kind
// (V1 carrier matchVectorEnum arities).
func VectorArity(kind string) (int, bool) {
	switch kind {
	case "Vector2":
		return 2, true
	case "Vector3":
		return 3, true
	case "Quaternion":
		return 4, true
	}
	return 0, false
}

// LiteralTextOf returns the source text of a literal expression,
// reattaching a unary minus (vector components parse as unary nodes).
func LiteralTextOf(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.LitExpr:
		if e == nil {
			return "", false
		}
		return e.Text, true
	case *ast.UnaryExpr:
		if e.Op == ast.UnNeg {
			if lit, ok := e.Operand.(*ast.LitExpr); ok {
				return "-" + lit.Text, true
			}
		}
	}
	return "", false
}

// ParseColorLiteral decodes a #RRGGBB[AA] color literal into its packed
// integer form (GRAMMAR §2.11/§10.1).
func ParseColorLiteral(text string) (int64, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(text), "#")
	s = strings.ReplaceAll(s, "_", "")
	n, err := strconv.ParseInt(s, 16, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// enumValueCarrier classifies one explicit enum member value by carrier.
func enumValueCarrier(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.LitExpr:
		if e == nil {
			return "", false
		}
		switch e.Kind {
		case ast.LitString:
			return "string", true
		case ast.LitFloat:
			return "float", true
		case ast.LitBool:
			return "bool", true
		case ast.LitColor:
			return "Color", true
		case ast.LitInt:
			return "int", true
		}
	case *ast.VectorLitExpr:
		if _, ok := VectorArity(e.Kind); ok {
			return e.Kind, true
		}
	}
	return "", false
}

// EnumCarrierOf is the single enum carrier inference shared by sema and
// assembly (GRAMMAR §4.4, FCGParser.g4:28; V1 carrier.EnumCarrierKind).
// Explicit members must agree on one carrier; implicit members are valid
// only on the auto-increment int path; no explicit value means int.
func EnumCarrierOf(d *ast.EnumDecl) (string, bool) {
	kind := ""
	sawImplicit := false
	for _, m := range d.Members {
		if m.Value == nil {
			sawImplicit = true
			continue
		}
		next, ok := enumValueCarrier(m.Value)
		if !ok {
			return "", false
		}
		if kind == "" {
			kind = next
		} else if kind != next {
			return "", false
		}
	}
	if kind == "" {
		kind = "int"
	}
	if sawImplicit && kind != "int" {
		return "", false
	}
	return kind, true
}

// ScalarStorage maps a scalar type name to its wire carrier.
func ScalarStorage(name string) string {
	if storageCarrierNames[name] {
		return name
	}
	return ""
}

// ParseIntLiteral parses an FC integer literal (GRAMMAR §2.8: decimal, 0x hex,
// 0b binary, 0o octal, underscores between digits) with optional sign.
// Leading-zero decimals stay decimal; anything unparseable reports ok=false
// instead of silently becoming 0.
func ParseIntLiteral(text string) (int64, bool) {
	s := strings.TrimSpace(text)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	s = strings.ReplaceAll(s, "_", "")
	base := 10
	digits := s
	switch {
	case strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X"):
		base, digits = 16, s[2:]
	case strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B"):
		base, digits = 2, s[2:]
	case strings.HasPrefix(s, "0o") || strings.HasPrefix(s, "0O"):
		base, digits = 8, s[2:]
	}
	if digits == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(digits, base, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// ParseFloatLiteral parses an FC float literal (GRAMMAR §2.9/§2.10 rejects
// imaginary suffixes here; hex floats keep their p-exponent).
func ParseFloatLiteral(text string) (float64, bool) {
	s := strings.TrimSpace(text)
	if strings.HasSuffix(s, "i") || strings.HasSuffix(s, "I") {
		return 0, false
	}
	s = strings.ReplaceAll(s, "_", "")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// BigFloatParts decomposes a decimal literal into mantissa×10^exp form
// (V1 carrier/carrier.go:530-578). Overflow reports ok=false.
func BigFloatParts(text string) (int64, int32, bool) {
	s := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return 0, 0, false
		}
		exp = e
		s = s[:i]
	}
	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
	}
	digits := intPart + fracPart
	if digits == "" {
		return 0, 0, false
	}
	mantissa, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	if neg {
		mantissa = -mantissa
	}
	return mantissa, int32(exp - len(fracPart)), true
}

// UnquoteFCString decodes an interpreted string literal (GRAMMAR §2.12),
// falling back to quote-trimmed text for malformed escapes.
func UnquoteFCString(text string) string {
	if s, err := strconv.Unquote(text); err == nil {
		return s
	}
	return strings.Trim(text, "\"")
}

// OperatorResult is the resolved wire shape of one binary operation.
type OperatorResult struct {
	Opcode   dialect.OpcodeName // descriptor opcode constant, Math.fcc intrinsic name, or IntrinsicConnect
	Selector int                // OpCompare/OpArithmetic/OpBitwiseCommon selector (V1 operators.go:10-28)
	Carrier  string             // result carrier name
	Indirect bool               // true for Invoke-style calls (Connect, vector intrinsics)
}

// Wire operator selector tables (V1 bind/operators.go:10-28), centralized
// here as the single owner of operator ABI facts.
var (
	compareSelectors = map[ast.BinaryOp]int{
		ast.BinLt: 1, ast.BinLe: 2, ast.BinGe: 3, ast.BinGt: 4,
		ast.BinEq: 5, ast.BinNeq: 6, ast.BinLogAnd: 7, ast.BinLogOr: 8,
	}
	arithmeticSelectors = map[ast.BinaryOp]int{
		ast.BinAdd: 1, ast.BinSub: 2, ast.BinMul: 3, ast.BinDiv: 4, ast.BinMod: 5,
	}
	bitwiseSelectors = map[ast.BinaryOp]int{
		ast.BinAnd: 6, ast.BinOr: 7, ast.BinXor: 8, ast.BinShl: 9, ast.BinShr: 10,
	}
)

// ArithmeticSelector returns the wire selector for an arithmetic
// operator (used by compound-assignment lowering where int64 is
// admitted through the setter-mode path).
func ArithmeticSelector(op ast.BinaryOp) (int, bool) {
	sel, ok := arithmeticSelectors[op]
	return sel, ok
}

// OperatorABI resolves the wire operator for (op, left, right) from carrier
// facts (V1 bind/operators.go:85-140,193). int64 arithmetic and BigFloat
// modulo are rejected here; compound indexed updates are handled by callers.
func (r *CarrierRegistry) OperatorABI(op ast.BinaryOp, left, right string) (OperatorResult, bool) {
	// Vector intrinsic ABI (mirror Math.fcc IDs) takes priority.
	if carrier, ok := r.BinaryCarrier(op, left, right); ok && (r.IsVectorCarrier(left) || r.IsVectorCarrier(right)) {
		lid := r.typeID(left)
		if lid == 0 {
			lid = r.typeID(right)
		}
		if name, _, ok := r.VectorIntrinsic(lid, op); ok {
			return OperatorResult{Opcode: dialect.OpcodeName(name), Carrier: carrier, Indirect: true}, true
		}
	}
	if sel, ok := bitwiseSelectors[op]; ok {
		if left != "int" || right != "int" {
			return OperatorResult{}, false
		}
		return OperatorResult{Opcode: dialect.OpBitwiseCommon, Selector: sel, Carrier: "int"}, true
	}
	if sel, ok := compareSelectors[op]; ok {
		return OperatorResult{Opcode: dialect.OpCompare, Selector: sel, Carrier: "bool"}, true
	}
	if op == ast.BinAdd && (left == "string" || right == "string") {
		return OperatorResult{Opcode: dialect.IntrinsicConnect, Carrier: "string", Indirect: true}, true
	}
	if left == "int64" || right == "int64" {
		return OperatorResult{}, false
	}
	if op == ast.BinMod && (left == "BigFloat" || right == "BigFloat") {
		return OperatorResult{}, false
	}
	carrier, ok := r.BinaryCarrier(op, left, right)
	if !ok {
		return OperatorResult{}, false
	}
	return OperatorResult{Opcode: dialect.OpArithmetic, Selector: arithmeticSelectors[op], Carrier: carrier}, true
}

func scalarStorageFromEnum(mirror *builtin.Index, enum string) string {
	if mirror == nil {
		return "int"
	}
	storage := "int"
	for _, member := range mirror.EnumItems[enum] {
		if strings.TrimSpace(member) != "" {
			return "string"
		}
	}
	return storage
}
