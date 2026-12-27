package generation

import "craftland/compiler/internal/compwire"

// Protobuf field numbers for the graph shapes consumed by signature
// validation. Values mirror the compiler's wire schema.
const (
	graphFieldRules     = 2
	graphFieldFunctions = 4

	ruleFieldCallerData = 2

	funcCallerFieldName          = 2
	funcCallerFieldType          = 3
	funcCallerFieldParams        = 4
	funcCallerFieldSubCallerData = 5
	funcCallerFieldParamTypes    = 7
	funcCallerFieldDefParamInfos = 8
	funcCallerFieldReturnType    = 9

	funcDefParamFieldType    = 2
	funcDefParamFieldOutType = 3

	varValueFieldListValue = 2
	varValueFieldFuncValue = 3
	varValueFieldMapValue  = 14

	mapValueFieldKeys   = 1
	mapValueFieldValues = 2
)

// msgPacked returns the packed varint list stored as field f, or nil.
func msgPacked(m *compwire.Msg, f int) []uint64 {
	if m == nil {
		return nil
	}
	if vs := m.V[f]; len(vs) > 0 {
		if p, ok := vs[0].([]uint64); ok {
			return p
		}
	}
	return nil
}

// WalkFuncTree visits f (unless fn is nil), then walks every param
// value and subcaller in order. The first callback error stops the
// walk and is returned.
func WalkFuncTree(f *compwire.Msg, declared bool, fn func(f *compwire.Msg, declared bool) error) error {
	if f == nil {
		return nil
	}
	if fn != nil {
		if err := fn(f, declared); err != nil {
			return err
		}
	}
	for _, p := range compwire.MsgList(f, funcCallerFieldParams) {
		if err := WalkVVTree(p, fn); err != nil {
			return err
		}
	}
	for _, s := range compwire.MsgList(f, funcCallerFieldSubCallerData) {
		if err := WalkFuncTree(s, false, fn); err != nil {
			return err
		}
	}
	return nil
}

// walkVVTree walks a VarValue subtree: list entries, then every
// FuncValue entry, then map keys and values.
func WalkVVTree(v *compwire.Msg, fn func(f *compwire.Msg, declared bool) error) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, varValueFieldListValue) {
		if err := WalkVVTree(x, fn); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, varValueFieldFuncValue) {
		if err := WalkFuncTree(x, false, fn); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, varValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, mapValueFieldKeys) {
			if err := WalkVVTree(x, fn); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, mapValueFieldValues) {
			if err := WalkVVTree(x, fn); err != nil {
				return err
			}
		}
	}
	return nil
}
