package dialect

import (
	"fmt"

	"craftland/compiler-v3/internal/contract"
)

// ScalarKind is the typed scalar/carrier vocabulary. Names map to language/ABI
// concepts; actual stock IDs come from descriptor/catalog data.
type ScalarKind uint8

const (
	ScalarUnknown ScalarKind = iota
	ScalarInt
	ScalarFloat
	ScalarBool
	ScalarString
	ScalarEntity
	ScalarNil
	ScalarObject
	ScalarList
	ScalarMap
)

func (k ScalarKind) String() string {
	switch k {
	case ScalarInt:
		return "int"
	case ScalarFloat:
		return "float"
	case ScalarBool:
		return "bool"
	case ScalarString:
		return "string"
	case ScalarEntity:
		return "entity"
	case ScalarNil:
		return "nil"
	case ScalarObject:
		return "object"
	case ScalarList:
		return "List"
	case ScalarMap:
		return "Map"
	default:
		return "unknown"
	}
}

// BuiltinType is the typed vocabulary of builtin/reserved type
// names (GRAMMAR §2.4/§9.1). This table is the single source for
// name -> scalar-kind and name -> pinned wire ID mappings:
// toolchain mirror validation and sema wire-ID lookups both read
// it, so the two can never drift apart. Pins are the OB56 values
// validated against BuiltinSymbol.json on load (V1 scalar pins,
// V2 builtin scalarPins); runtime IDs always come from the
// mirror itself, never from this table alone.
type BuiltinType uint8

const (
	BuiltinUnknown BuiltinType = iota
	BuiltinObject
	BuiltinBool
	BuiltinInt
	BuiltinInt64
	BuiltinFloat
	BuiltinString
	BuiltinColor
	BuiltinTypeType
	BuiltinLocString
	BuiltinBigFloat
	BuiltinNumber
	BuiltinVector2
	BuiltinVector3
	BuiltinQuaternion
	BuiltinEntity
	BuiltinList
	BuiltinMap
	BuiltinEventID
	BuiltinPropID
	BuiltinProperty
	BuiltinScriptID
	BuiltinStaticScriptID
	BuiltinComponent
)

type builtinInfo struct {
	name     string
	scalar   ScalarKind
	pin      int64
	hasPin   bool
	required bool
}

// builtinInfos is indexed by BuiltinType; order must match the
// const block above.
var builtinInfos = []builtinInfo{
	BuiltinUnknown:        {"", ScalarUnknown, 0, false, false},
	BuiltinObject:         {"object", ScalarObject, 0, true, true},
	BuiltinBool:           {"bool", ScalarBool, 2, true, true},
	BuiltinInt:            {"int", ScalarInt, 3, true, true},
	BuiltinInt64:          {"int64", ScalarInt, 108, true, false},
	BuiltinFloat:          {"float", ScalarFloat, 4, true, true},
	BuiltinString:         {"string", ScalarString, 5, true, true},
	BuiltinColor:          {"Color", ScalarUnknown, 87, true, false},
	BuiltinTypeType:       {"Type", ScalarUnknown, 1027, true, false},
	BuiltinLocString:      {"LocString", ScalarString, 0, false, false},
	BuiltinBigFloat:       {"BigFloat", ScalarFloat, 69, true, false},
	BuiltinNumber:         {"Number", ScalarUnknown, 0, false, false},
	BuiltinVector2:        {"Vector2", ScalarUnknown, 159, true, false},
	BuiltinVector3:        {"Vector3", ScalarUnknown, 6, true, false},
	BuiltinQuaternion:     {"Quaternion", ScalarUnknown, 0, false, false},
	BuiltinEntity:         {"entity", ScalarEntity, 240, true, false},
	BuiltinList:           {"List", ScalarList, 19, true, false},
	BuiltinMap:            {"Map", ScalarMap, 217, true, false},
	BuiltinEventID:        {"EventID", ScalarUnknown, 358, true, false},
	BuiltinPropID:         {"PropID", ScalarUnknown, 0, false, false},
	BuiltinProperty:       {"Property", ScalarUnknown, 180, true, false},
	BuiltinScriptID:       {"ScriptID", ScalarUnknown, 286, true, false},
	BuiltinStaticScriptID: {"StaticScriptID", ScalarUnknown, 287, true, false},
	BuiltinComponent:      {"Component", ScalarUnknown, 164, true, false},
}

func (b BuiltinType) info() builtinInfo {
	if int(b) < len(builtinInfos) {
		return builtinInfos[b]
	}
	return builtinInfo{}
}

// Name returns the canonical spelling of the builtin type.
func (b BuiltinType) Name() string { return b.info().name }

// ScalarKind returns the dialect scalar category for storage.
func (b BuiltinType) ScalarKind() ScalarKind { return b.info().scalar }

// WirePin returns the pinned OB56 wire ID, if this profile pins one.
func (b BuiltinType) WirePin() (int64, bool) {
	i := b.info()
	return i.pin, i.hasPin
}

// Required reports whether a conforming mirror must declare this
// builtin (used by toolchain scalar validation).
func (b BuiltinType) Required() bool { return b.info().required }

// AllBuiltins returns every builtin type in declaration order.
func AllBuiltins() []BuiltinType {
	out := make([]BuiltinType, 0, len(builtinInfos)-1)
	for b := BuiltinUnknown + 1; int(b) < len(builtinInfos); b++ {
		out = append(out, b)
	}
	return out
}

var builtinByName = func() map[string]BuiltinType {
	m := map[string]BuiltinType{}
	for _, b := range AllBuiltins() {
		m[b.Name()] = b
	}
	return m
}()

// BuiltinByName resolves a canonical builtin spelling to its type.
func BuiltinByName(name string) (BuiltinType, bool) {
	b, ok := builtinByName[name]
	return b, ok
}

// VectorAxis is one typed vector axis member (grammar-closed:
// X/Y/Z — V1 bind/vector_expr.go bindVectorAddress accepts exactly
// these names at the syntax boundary).
type VectorAxis uint8

const (
	VectorAxisNone VectorAxis = iota
	VectorAxisX
	VectorAxisY
	VectorAxisZ
)

func (a VectorAxis) String() string {
	switch a {
	case VectorAxisX:
		return "X"
	case VectorAxisY:
		return "Y"
	case VectorAxisZ:
		return "Z"
	}
	return ""
}

// ParseVectorAxis converts a written member name to its typed axis.
// This is the single spelling->typed boundary for axis names.
func ParseVectorAxis(name string) (VectorAxis, bool) {
	switch name {
	case "X":
		return VectorAxisX, true
	case "Y":
		return VectorAxisY, true
	case "Z":
		return VectorAxisZ, true
	}
	return VectorAxisNone, false
}

// vectorAxesByBuiltin is the per-carrier axis table (V1
// VectorExpressions in bind/vector_expr.go: Vector2 X/Y, Vector3
// X/Y/Z). Quaternion intentionally has no entry: V1 defines no
// axis ABI for it, so axis reads on Quaternion do not resolve.
// Sema asks this table; it never hardcodes axis names itself.
var vectorAxesByBuiltin = map[BuiltinType][]VectorAxis{
	BuiltinVector2: {VectorAxisX, VectorAxisY},
	BuiltinVector3: {VectorAxisX, VectorAxisY, VectorAxisZ},
}

// CarrierSpec is the data row for one builtin carrier: the single
// place consumers ask name/pin/scalar/numeric/vector properties
// instead of switching on BuiltinType at each site (inventory S1/S11
// seam). Zero/encode behavior joins this row with emit (inc6), when
// a real consumer exists; today the row is pure data derived from
// builtinInfos above.
type CarrierSpec struct {
	Type          BuiltinType
	Name          string
	Scalar        ScalarKind
	Pin           int64
	HasPin        bool
	Required      bool
	Numeric       bool
	VectorCarrier bool
	// Boxed reports whether values of this carrier encode in the
	// boxed-int64 VarValue form (IsInt64 + Int64Value).
	Boxed bool
}

// CarrierOf returns the spec row for b.
func CarrierOf(b BuiltinType) CarrierSpec {
	info := b.info()
	return CarrierSpec{
		Type:          b,
		Name:          info.name,
		Scalar:        info.scalar,
		Pin:           info.pin,
		HasPin:        info.hasPin,
		Required:      info.required,
		Numeric:       b.NumericCarrier(),
		VectorCarrier: b.IsVectorCarrier(),
		Boxed:         b == BuiltinInt64,
	}
}

// AllCarriers returns every carrier row in declaration order.
func AllCarriers() []CarrierSpec {
	out := make([]CarrierSpec, 0, len(builtinInfos)-1)
	for _, b := range AllBuiltins() {
		out = append(out, CarrierOf(b))
	}
	return out
}

// NumericCarrier reports whether b is an arithmetic-domain carrier
// (int/int64/float/BigFloat/Number; data property of the row).
func (b BuiltinType) NumericCarrier() bool {
	switch b {
	case BuiltinInt, BuiltinInt64, BuiltinFloat, BuiltinBigFloat, BuiltinNumber:
		return true
	}
	return false
}

// IsVectorCarrier reports whether b is a vector-shaped carrier
// (Vector2/Vector3/Quaternion), regardless of axis ABI.
func (b BuiltinType) IsVectorCarrier() bool {
	switch b {
	case BuiltinVector2, BuiltinVector3, BuiltinQuaternion:
		return true
	}
	return false
}

// VectorABI is the Math.fcc intrinsic table for one vector carrier
// (V1 bind/vector_expr.go VectorExpressions): constructor, per-axis
// read/write intrinsic names, and binary operator intrinsic names
// keyed by operator token ("+", "-", "*"). IDs are resolved from the
// mirror by emit; this table is pure name data.
type VectorABI struct {
	Constructor string
	Read        map[VectorAxis]string
	Write       map[VectorAxis]string
	Binary      map[string]string
}

var vectorABIs = map[BuiltinType]VectorABI{
	BuiltinVector2: {
		Constructor: "NewVector2",
		Read:        map[VectorAxis]string{VectorAxisX: "Vector2GetX", VectorAxisY: "Vector2GetY"},
		Write:       map[VectorAxis]string{VectorAxisX: "Vector2SetX", VectorAxisY: "Vector2SetY"},
		Binary:      map[string]string{"+": "Vector2Add", "-": "Vector2Sub", "*": "Vector2Scale"},
	},
	BuiltinVector3: {
		Constructor: "NewVector3",
		Read:        map[VectorAxis]string{VectorAxisX: "GetX", VectorAxisY: "GetY", VectorAxisZ: "GetZ"},
		Write:       map[VectorAxis]string{VectorAxisX: "SetX", VectorAxisY: "SetY", VectorAxisZ: "SetZ"},
		Binary:      map[string]string{"+": "Add", "-": "Sub", "*": "Mul"},
	},
}

// VectorABIOf returns the intrinsic table for carrier b (false for
// Quaternion and non-vectors: V1 defines no axis/constructor ABI).
func VectorABIOf(b BuiltinType) (VectorABI, bool) {
	spec, ok := vectorABIs[b]
	return spec, ok
}

// CollectionSpec is the stock intrinsic names for one collection
// carrier (V1 CollectionAPIs): library file plus read/write names.
type CollectionSpec struct {
	Lib   string
	Read  string
	Write string
}

var collectionSpecs = map[BuiltinType]CollectionSpec{
	BuiltinList: {Lib: "List.fcc", Read: "ListGetElement", Write: "ListSetElement"},
	BuiltinMap:  {Lib: "Map.fcc", Read: "MapGetValue", Write: "SetElement"},
}

// CollectionSpecOf returns the intrinsic spec for carrier b.
func CollectionSpecOf(b BuiltinType) (CollectionSpec, bool) {
	spec, ok := collectionSpecs[b]
	return spec, ok
}

// HasVectorAxis reports whether builtin b carries axis a.
func (b BuiltinType) HasVectorAxis(a VectorAxis) bool {
	if a == VectorAxisNone {
		return false
	}
	for _, x := range vectorAxesByBuiltin[b] {
		if x == a {
			return true
		}
	}
	return false
}

// OpcodeName identifies an opcode by stable name. Wire field layouts
// are owned by the wire package (wire.Schemas is the single source);
// the descriptor owns opcodes, carriers, features and pins only —
// there is intentionally no second schema table here.
type OpcodeName string

// Pinned opcode names (V1 bind/opcodes.go values, tabled in OB56Opcodes).
const (
	OpSetLocalVarByIndex   OpcodeName = "SetLocalVarByIndex"
	OpGetLocalVarByIndex   OpcodeName = "GetLocalVarByIndex"
	OpBitwiseCommon        OpcodeName = "BitwiseCommon"
	OpBitwiseNot           OpcodeName = "BitwiseNot"
	OpProcessCtlIf         OpcodeName = "ProcessCtlIf"
	OpProcessCtlForIndex   OpcodeName = "ProcessCtlForIndex"
	OpProcessCtlBreak      OpcodeName = "ProcessCtlBreak"
	OpProcessCtlContinue   OpcodeName = "ProcessCtlContinue"
	OpProcessCtlReturn     OpcodeName = "ProcessCtlReturn"
	OpProcessCtlWhile      OpcodeName = "ProcessCtlWhile"
	OpCodeBlock            OpcodeName = "CodeBlock"
	OpInvokeGraphFunc      OpcodeName = "InvokeGraphFunc"
	OpStartGraphFunc       OpcodeName = "StartGraphFunc"
	OpInvokeLocalFunc      OpcodeName = "InvokeLocalFunc"
	OpInvokeLocalFuncAsync OpcodeName = "InvokeLocalFuncAsync"
	OpInvokeFunctionValue  OpcodeName = "InvokeFunctionValue"
	OpStartFunctionValue   OpcodeName = "StartFunctionValue"
	OpProcessCtlForRange   OpcodeName = "ProcessCtlForLoopRange"
	OpCompare              OpcodeName = "Compare"
	OpArithmetic           OpcodeName = "Arithmetic"
	OpNot                  OpcodeName = "Not"
	OpSetGraphField        OpcodeName = "SetGraphProperty"
	OpGetGraphField        OpcodeName = "GetGraphProperty"
	OpDefLocalVar          OpcodeName = "DefLocalVar"
	OpSetSelfGraphProperty OpcodeName = "SetSelfGraphProperty"
	OpGetSelfGraphProperty OpcodeName = "GetSelfGraphProperty"
	OpThisEntity           OpcodeName = "ThisEntity"
	OpGlobalEntity         OpcodeName = "GlobalEntity"
)

// OB56Opcodes returns the pinned OB56 opcode table (single source;
// ValidatePins fails closed when it drifts from these values).
func OB56Opcodes() []OpcodeSpec {
	return []OpcodeSpec{
		{OpSetLocalVarByIndex, 94},
		{OpGetLocalVarByIndex, 95},
		{OpBitwiseCommon, 117},
		{OpBitwiseNot, 118},
		{OpProcessCtlIf, 1001},
		{OpProcessCtlForIndex, 1002},
		{OpProcessCtlBreak, 1004},
		{OpProcessCtlContinue, 1005},
		{OpProcessCtlReturn, 1006},
		{OpProcessCtlWhile, 1007},
		{OpCodeBlock, 1011},
		{OpInvokeGraphFunc, 1012},
		{OpStartGraphFunc, 1013},
		{OpInvokeLocalFunc, 1014},
		{OpInvokeLocalFuncAsync, 1015},
		{OpInvokeFunctionValue, 55},
		{OpStartFunctionValue, 56},
		{OpProcessCtlForRange, 1020},
		{OpCompare, 1060},
		{OpArithmetic, 1061},
		{OpNot, 1065},
		{OpSetGraphField, 2002},
		{OpGetGraphField, 2003},
		{OpDefLocalVar, 2004},
		{OpSetSelfGraphProperty, 2013},
		{OpGetSelfGraphProperty, 2014},
		{OpThisEntity, 10000},
		{OpGlobalEntity, 10002},
	}
}

// ThisEntityOwner and GlobalEntityOwner are the owner spellings
// inside entity<T> singleton types (mirror component names, V1
// runtime:thisEntity/globalEntity classes). Single source shared
// by sema and emit.
const (
	ThisEntityOwner   = "Entity"
	GlobalEntityOwner = "Global"
)

// opcodeCallerNames maps an opcode to its stock caller display
// name (the FuncCaller Name field). Single source: emit builds
// opcode callers through CallerName instead of repeating literals.
var opcodeCallerNames = map[OpcodeName]string{
	OpSetLocalVarByIndex:   "Invoke SetLocalVarByIndex",
	OpGetLocalVarByIndex:   "Invoke GetLocalVarByIndex",
	OpBitwiseCommon:        "Invoke BitwiseCommon",
	OpBitwiseNot:           "Invoke BitwiseNot",
	OpProcessCtlIf:         "Invoke ProcessCtlIf",
	OpProcessCtlForIndex:   "Invoke ProcessCtlForIndex",
	OpProcessCtlBreak:      "Invoke ProcessCtlBreak",
	OpProcessCtlContinue:   "Invoke ProcessCtlContinue",
	OpProcessCtlReturn:     "Invoke ProcessCtlReturn",
	OpProcessCtlWhile:      "Invoke ProcessCtlWhile",
	OpCodeBlock:            "CodeBlock",
	OpInvokeGraphFunc:      "Invoke InvokeGraphFunc",
	OpStartGraphFunc:       "Invoke StartGraphFunc",
	OpInvokeLocalFunc:      "Invoke InvokeLocalFunc",
	OpInvokeLocalFuncAsync: "Invoke InvokeLocalFuncAsync",
	OpInvokeFunctionValue:  "Invoke InvokeFunctionValue",
	OpStartFunctionValue:   "Invoke StartFunctionValue",
	OpProcessCtlForRange:   "Invoke ProcessCtlForLoopRange",
	OpCompare:              "Invoke Compare",
	OpArithmetic:           "Invoke Arithmetic",
	OpNot:                  "Invoke Not",
	OpSetGraphField:        "Invoke SetGraphProperty",
	OpGetGraphField:        "Invoke GetGraphProperty",
	OpDefLocalVar:          "Invoke DefLocalVar",
	OpSetSelfGraphProperty: "Invoke SetSelfGraphProperty",
	OpGetSelfGraphProperty: "Invoke GetSelfGraphProperty",
	OpThisEntity:           "Invoke ThisEntity",
	OpGlobalEntity:         "Invoke GetGlobalEntity",
}

// CallerName returns the stock caller display name for an opcode.
func CallerName(op OpcodeName) string {
	if n, ok := opcodeCallerNames[op]; ok {
		return n
	}
	return "Invoke " + string(op)
}

// RequiredOpcodes are the opcodes emit depends on; a descriptor
// missing or renumbering any of them fails ValidatePins.
var RequiredOpcodes = []OpcodeName{
	OpArithmetic, OpCompare, OpBitwiseCommon, OpCodeBlock,
	OpProcessCtlForIndex, OpProcessCtlForRange, OpProcessCtlIf,
	OpProcessCtlWhile, OpProcessCtlReturn, OpProcessCtlBreak,
	OpProcessCtlContinue, OpDefLocalVar, OpSetLocalVarByIndex,
	OpGetLocalVarByIndex, OpSetSelfGraphProperty, OpGetSelfGraphProperty,
	OpInvokeLocalFunc, OpInvokeGraphFunc, OpGlobalEntity,
}

// OpcodeSpec describes one opcode.
type OpcodeSpec struct {
	Name OpcodeName
	Code int64
}

// ToolchainPins holds expected SHA-256 hex digests for reviewed
// toolchain artifacts (V2 desc.Pins shape). Empty means not pinned
// by this profile; the loader fails closed on any present mismatch.
type ToolchainPins struct {
	Compiler    string
	Libraries   string
	Mirror      string
	MetaTypeMap string
}

// Features are the OB56 emitter-contract flags (V1 dialect profile
// `Features`): tuple assembly emission, platform enforcement, and
// indexed-compound-update lowering.
type Features struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
	// Debug mirrors stock `-d` (debug mode): when false (release,
	// the default), stock elides LogInfo/LogWarning/LogError calls.
	Debug bool
}

// OB56Features returns the pinned OB56 1.14 emitter contract
// (all three features enabled in the pinned profile).
func OB56Features() Features {
	return Features{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}
}

// Erased collection type IDs for all-object generic shapes in
// typeof/return positions (V1 AssemblyGenericFamily pins).
const (
	ErasedListID = 1
	ErasedMapID  = 216
)

// OB56Floor is the pinned allocator floor for OB56 profiles: derived
// IDs start above max(editor UIDSeed, Floor). Single source for the
// floor value: alloc and toolchain read it (or the descriptor built
// from it), never a local copy.
const OB56Floor = 100000

// MaxStableID is the top of the allocatable ID range (2^53-1, the
// largest safe-integer ID in the wire/JS-facing ID spaces). Single
// source: alloc.StableMaxID aliases it and toolchain UIDSeed
// validation reads it directly.
const MaxStableID = (uint64(1) << 53) - 1

// Descriptor is immutable dialect data for one compiler generation.
// Wire field layouts are owned by the wire package; this descriptor
// owns opcodes, pins, floor and feature flags.
type Descriptor struct {
	Name     string
	Opcodes  []OpcodeSpec
	Pins     ToolchainPins
	Floor    uint64
	Features Features
}

// OB56Descriptor returns the pinned OB56 1.14 descriptor. Session
// must construct generations with it (or an equivalent validated
// descriptor); a nil descriptor is rejected by ValidatePins.
func OB56Descriptor() *Descriptor {
	return &Descriptor{
		Name:    "ob56-1.14",
		Opcodes: OB56Opcodes(),
		// Mirror pin is enforced when set; keep empty until a canonical OB56
		// BuiltinSymbol digest is pinned for this toolchain line.
		Pins:     ToolchainPins{},
		Floor:    OB56Floor,
		Features: OB56Features(),
	}
}

// Validate checks structural integrity of the descriptor: no empty
// or duplicate opcode names. It performs no IO and does not consult
// stock data; pin verification lives in toolchain.ValidatePins.
func (d *Descriptor) Validate() error {
	if d == nil {
		return fmt.Errorf("dialect: nil descriptor")
	}
	opcodes := map[OpcodeName]bool{}
	for _, op := range d.Opcodes {
		if op.Name == "" {
			return fmt.Errorf("dialect: opcode with empty name")
		}
		if opcodes[op.Name] {
			return fmt.Errorf("dialect: duplicate opcode %q", op.Name)
		}
		opcodes[op.Name] = true
	}
	return nil
}

// Lookup provides typed lookups over a descriptor.
type Lookup struct {
	opcodes map[OpcodeName]int64
}

func NewLookup(d *Descriptor) *Lookup {
	l := &Lookup{opcodes: map[OpcodeName]int64{}}
	if d == nil {
		return l
	}
	for _, op := range d.Opcodes {
		l.opcodes[op.Name] = op.Code
	}
	return l
}

func (l *Lookup) Opcode(name OpcodeName) (int64, bool) {
	if l == nil {
		return 0, false
	}
	v, ok := l.opcodes[name]
	return v, ok
}

// Digest returns a deterministic digest of descriptor content.
func (d *Descriptor) Digest() contract.Digest {
	if d == nil {
		return contract.Digest{}
	}
	parts := [][]byte{
		[]byte(d.Name),
		[]byte("pin-compiler"), []byte(d.Pins.Compiler),
		[]byte("pin-libraries"), []byte(d.Pins.Libraries),
		[]byte("pin-mirror"), []byte(d.Pins.Mirror),
		[]byte("pin-meta"), []byte(d.Pins.MetaTypeMap),
		[]byte("floor"), i64be(int64(d.Floor)),
		[]byte("features"),
		featureByte(d.Features.TupleAssembly),
		featureByte(d.Features.EnforcePlatform),
		featureByte(d.Features.IndexedUpdate),
		featureByte(d.Features.Debug),
	}
	for _, op := range d.Opcodes {
		parts = append(parts, []byte("op"), []byte(op.Name), i64be(op.Code))
	}
	return contract.SumParts(parts...)
}

func featureByte(b bool) []byte {
	if b {
		return []byte{1}
	}
	return []byte{0}
}

func i64be(v int64) []byte {
	u := uint64(v)
	return []byte{byte(u >> 56), byte(u >> 48), byte(u >> 40), byte(u >> 32), byte(u >> 24), byte(u >> 16), byte(u >> 8), byte(u)}
}
