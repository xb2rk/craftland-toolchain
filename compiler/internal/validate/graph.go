package validate

// Graph role, caller and dependency validation.

import (
	"fmt"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
)

func validateForceExports(manifest manifestDoc, files map[string][]byte) error {
	for gid, list := range manifest.ForceExportScripts {
		if manifest.GraphID2Path[gid] == "" {
			return fmt.Errorf("validate: ForceExportScripts references unknown graph %q", gid)
		}
		for _, item := range list {
			if item != gid && manifest.GraphID2Path[item] == "" {
				return fmt.Errorf("validate: ForceExportScripts references unknown script %q", item)
			}
		}
	}
	return nil
}

func checkCallerRoles(f *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	return walkFuncTree(f, false, ctx, events, allowed, rel)
}

func checkVVRoles(v *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldListValue) {
		if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldFuncValue) {
		if err := checkCallerRoles(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, compwire.VarValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldKeys) {
			if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldValues) {
			if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

func walkFuncTree(f *compwire.Msg, declared bool, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if f == nil {
		return nil
	}
	if ctx != nil {
		role := ctx.RoleOf(f)
		if role.Space != "" && role.Position >= 0 {
			args := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			if role.Position < len(args) {
				arg := args[role.Position]
				if id, ok := compwire.MsgVar(arg, compwire.VarValueFieldInt64Value); ok {
					switch role.Space {
					case "event":
						if !resolvesEvent(events, id, ctx) {
							return fmt.Errorf("validate: %s: unresolved event operand %d (%s)", rel, id, compwire.MsgStr(f, compwire.FuncCallerFieldName))
						}
					case "prop":
						if int64(id) > 0 && !ctx.ReservedID(id) && !allowed[id] {
							return fmt.Errorf("validate: %s: unbound property operand %d (%s)", rel, id, compwire.MsgStr(f, compwire.FuncCallerFieldName))
						}
					}
				}
			}
		}
	}
	for _, p := range compwire.MsgList(f, compwire.FuncCallerFieldParams) {
		if err := checkVVSub(p, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, sub := range compwire.MsgList(f, compwire.FuncCallerFieldSubCallerData) {
		if err := walkFuncTree(sub, false, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	return nil
}

func checkVVSub(v *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldListValue) {
		if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldFuncValue) {
		if err := walkFuncTree(x, false, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, compwire.VarValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldKeys) {
			if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldValues) {
			if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
	}
	return nil
}
