package generation

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/compwire"
)

// A body edit may introduce a built-in overload not present in the old
// graph. Require an independent witness in the same compiler generation.
// A return of -2 is the compiler sentinel on void calls. Never use it as a scalar.
func BuiltinCall(ctx *Context, f *compwire.Msg) (uint64, string) {
	id, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
	name := compwire.MsgStr(f, compwire.FuncCallerFieldName)
	if id == 0 || !ctx.ReservedID(id) || !strings.HasPrefix(name, "Invoke ") || ctx.RoleOf(f).Space != "" {
		return 0, ""
	}
	ret, _ := compwire.MsgVar(f, compwire.FuncCallerFieldReturnType)
	params := msgPacked(f, compwire.FuncCallerFieldParamTypes)
	arity := len(compwire.MsgList(f, compwire.FuncCallerFieldParams))
	typeName := func(id uint64) string {
		if id == ^uint64(1) {
			return "void"
		}
		return ctx.ScalarNames()[id]
	}
	result := typeName(ret)
	if result == "" {
		return 0, ""
	}
	resolved := make([]string, len(params))
	for i, p := range params {
		resolved[i] = typeName(p)
		if resolved[i] == "" {
			return 0, ""
		}
	}
	// A declaration and its emitted call are different pieces of evidence.
	// Keep both shapes: an object parameter can accept a string expression.
	var declarationKey string
	if ctx != nil {
		a, ok := ctx.Registry.APIs[APIKey(id, strings.TrimPrefix(name, "Invoke "))]
		if !ok || a.Name == "" {
			return 0, ""
		}
		var matches []Declaration
		for _, d := range a.Signatures {
			if len(d.Params) != arity {
				continue
			}
			if d.Return != "" && d.Return != result || d.Return == "" && result != "void" {
				continue
			}
			matches = append(matches, d)
		}
		if len(matches) != 1 {
			return 0, ""
		}
		declarationKey = JsonDigest(matches[0])
	}
	return id, fmt.Sprintf("%s|%s|%q|%d|%s", name, result, resolved, arity, declarationKey)
}

// BuiltinPlan is the slice of the wrapper remap plan that builtin
// call seeding needs. The wrapper supplies an adapter over its
// *remapPlan (see internal/wrapper/generation_shim.go); the plan's
// merge policy stays wrapper-side.
type BuiltinPlan interface {
	Add(space string, from, to uint64, origin string) error
	IDs() map[string]map[uint64]uint64
}

// SeedBuiltinCalls seeds identity pairs for builtin calls that have
// no paired witness yet. bodyPairs is the changed graph's paired
// body-space map, isoG its isolated graph, rel its source path, and
// plan the remap plan being built.
func SeedBuiltinCalls(ctx *Context, bodyPairs map[string]map[uint64]uint64, isoG *compwire.Msg, rel, dir string, plan BuiltinPlan) error {
	flat := plan.IDs()
	local := bodyPairs["sigtype"]
	need := map[uint64]map[string]bool{}

	returns := map[uint64]map[uint64]bool{}
	ScanGraphIDs(ctx, isoG, nil, nil, nil, func(f *compwire.Msg) {
		id, s := BuiltinCall(ctx, f)
		if id == 0 {
			return
		}
		ret, _ := compwire.MsgVar(f, compwire.FuncCallerFieldReturnType)
		known := ctx != nil
		if ret == ^uint64(1) && !known {
			return
		}
		if known && ret != 0 && ctx.ScalarNames()[ret] != "" && bodyPairs["rtype"][ret] == 0 {
			if returns[id] == nil {
				returns[id] = map[uint64]bool{}
			}
			returns[id][ret] = true
		} else if local[id] != 0 {
			return
		}
		if v, ok := flat["sigtype"][id]; ok && v != id {
			return
		}
		if need[id] == nil {
			need[id] = map[string]bool{}
		}
		need[id][s] = true
	})
	if len(need) == 0 {
		return nil
	}
	m, err := LoadManifest(filepath.Join(dir, ScriptManifestName))
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, sigs := range need {
		for s := range sigs {
			names[strings.SplitN(s, "|", 2)[0]] = true
		}
	}
	for gid, rel := range GraphID2Path(m) {
		if !strings.HasSuffix(rel, ".fcg") {
			continue
		}
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid {
			return nil
		}
		b, err := os.ReadFile(filepath.Join(dir, gid))
		if err != nil {
			return nil
		}
		match := false
		for name := range names {
			if bytes.Contains(b, []byte(name)) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		g := compwire.DecodeMsg(compwire.UnwrapBlob(b), "Graph")
		if g == nil {
			return nil
		}
		ScanGraphIDs(ctx, g, nil, nil, nil, func(f *compwire.Msg) {
			raw, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
			if need[raw] == nil {
				return
			}
			id, s := BuiltinCall(ctx, f)
			if _, ok := need[id][s]; ok {
				need[id][s] = false
			}
		})
	}
	for id, sigs := range need {
		complete := true
		for _, missing := range sigs {
			if missing {
				complete = false
			}
		}
		for src, dst := range flat["sigtype"] {
			if src != id && dst == id {
				complete = false
			}
		}
		if complete {
			if val, ok := local[id]; ok && val != id {
				continue
			}
			for r := range returns[id] {
				if dst, ok := flat["rtype"][r]; ok && dst != r {
					continue
				}
				conflict := false
				for src, dst := range flat["rtype"] {
					if dst == r && src != r {
						conflict = true
					}
				}
				if conflict {
					continue
				}
				if _, ok := bodyPairs["rtype"][r]; ok {
					continue
				}
				if err := plan.Add("rtype", r, r, rel+" builtin return witness"); err != nil {
					return err
				}
				if bodyPairs["rtype"] == nil {
					bodyPairs["rtype"] = map[uint64]uint64{}
				}
				bodyPairs["rtype"][r] = r
			}
			if local == nil {
				local = map[uint64]uint64{}
				bodyPairs["sigtype"] = local
			}
			if err := plan.Add("sigtype", id, id, rel+" builtin call witness"); err != nil {
				return err
			}
			local[id] = id
		}
	}
	return nil
}
