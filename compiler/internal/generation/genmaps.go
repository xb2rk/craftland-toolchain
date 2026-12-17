// genmaps: per-generation type/enum identity maps split from graphpair.go (mechanical move; bodies v1-verbatim).

package generation

import (
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/pathutil"
)

// ---------- generation maps (type/enum identity per compiled generation) ----------

type EnumInfo struct {
	Name string
	Rev  map[uint64]string // enum int value -> item name
}

type GenMaps struct {
	TypeByID  map[uint64]string
	EnumByTID map[uint64]EnumInfo
}

// BuildGenMaps builds type/enum indexes for one compiled generation from its .fccb assemblies.
func BuildGenMaps(compiledDir string) GenMaps {
	gm := GenMaps{TypeByID: map[uint64]string{}, EnumByTID: map[uint64]EnumInfo{}}
	entries, err := os.ReadDir(compiledDir)
	if err != nil {
		return gm
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ExtFCCB) {
			continue
		}
		asm := compwire.DecodeMsg(compwire.UnwrapBlob(pathutil.ReadFileBytes(filepath.Join(compiledDir, e.Name()))), "Assembly")
		tt := compwire.MsgFirst(asm, compwire.AssemblyFieldCustomTypeMap)
		if tt != nil {
			for _, t := range compwire.MsgList(tt, compwire.TypeTreeFieldTypeMap) {
				if id, ok1 := compwire.MsgVar(t, compwire.UgcTypeFieldID); ok1 {
					if nm := compwire.MsgStr(t, compwire.UgcTypeFieldName); nm != "" {
						gm.TypeByID[id] = nm
					}
				}
			}
		}
		for _, en := range compwire.MsgList(asm, compwire.AssemblyFieldCustomEnumData) {
			tid, ok := compwire.MsgVar(en, compwire.EnumTypeFieldTypeID)
			if !ok {
				continue
			}
			rev := map[uint64]string{}
			for _, it := range compwire.MsgList(en, compwire.EnumTypeFieldItemData) {
				if vv := compwire.MsgFirst(it, compwire.EnumItemFieldValue); vv != nil {
					if iv, ok2 := compwire.MsgVar(vv, compwire.VarValueFieldIntValue); ok2 {
						rev[iv] = compwire.MsgStr(it, compwire.EnumItemFieldName)
					}
				}
			}
			gm.EnumByTID[tid] = EnumInfo{Name: compwire.MsgStr(en, compwire.EnumTypeFieldName), Rev: rev}
		}
	}
	return gm
}
