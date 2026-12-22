package compiler

// Machine-local disk cache for the parsed EditorGen snapshot. The key pins
// the reviewed generation context, emitter contract and the exact EditorGen
// directory content digests; every cached file digest is re-verified against
// the directory before use, and corrupt/stale entries are removed and rebuilt
// fail-closed from the EditorGen declaration files.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/generation"
)

const (
	editorDiskMagic   = "FCL1EDGN"
	editorDiskFormat  = uint8(3)
	editorDiskVersion = "editorgen-snapshot-v4"
)

func editorGenKeySalt(files []contract.SourceFile) string {
	parts := []string{editorDiskVersion}
	for _, f := range files {
		parts = append(parts, f.Path, f.SHA256, strconv.FormatInt(f.Size, 10))
	}
	return diskCacheKey(parts...)
}

func loadEditorSnapshot(ctx *generation.Context, contract emitterContract, dir string, disk *l1DiskCache, keySalt string) (*editorSnapshot, error) {
	file := filepath.Join(dir, generation.EditorGenSymbolName)
	key := ""
	if disk != nil {
		key = editorDiskKey(ctx, contract, keySalt)
		if data, err := disk.get(key); err == nil {
			if payload, err := decodeDiskEntry(editorDiskMagic, editorDiskFormat, data, key); err == nil {
				if e, err := decodeEditorSnapshot(payload, ctx, contract, dir, keySalt); err == nil {
					if verifyEditorFiles(e, dir) {
						return e, nil
					}
				}
			}
			disk.remove(key)
		} else if !os.IsNotExist(err) {
			disk.remove(key)
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	s, v := generation.SymbolFingerprintParts(data)
	if s != ctx.Symbol.Stable || v != ctx.Symbol.Volatile {
		return nil, fmt.Errorf("EditorGen symbol changed while pairing")
	}
	library, err := os.ReadFile(filepath.Join(dir, editorGenLibrary))
	if err != nil {
		return nil, err
	}
	e, err := parseEditorSnapshot(ctx, data, library, dir)
	if err != nil {
		return nil, err
	}
	e.directory = dir
	e.contract = contract
	for name, digest := range e.files {
		verified, err := generation.HashFileHex(filepath.Join(dir, name))
		if err != nil || verified != digest {
			return nil, fmt.Errorf("EditorGen input changed while pairing: %s", name)
		}
	}
	if disk != nil {
		if payload, err := encodeEditorSnapshot(e, keySalt); err == nil {
			disk.put(key, encodeDiskEntry(editorDiskMagic, editorDiskFormat, key, payload))
		}
	}
	return e, nil
}

func verifyEditorFiles(e *editorSnapshot, dir string) bool {
	if len(e.files) == 0 || e.files[generation.EditorGenSymbolName] == "" || e.files[editorGenLibrary] == "" {
		return false
	}
	for name, digest := range e.files {
		if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
			return false
		}
		verified, err := generation.HashFileHex(filepath.Join(dir, name))
		if err != nil || verified != digest {
			return false
		}
	}
	return true
}

func editorDiskKey(ctx *generation.Context, contract emitterContract, keySalt string) string {
	return diskCacheKey(
		editorDiskVersion,
		ctx.ProfileHash,
		ctx.RegistryHash,
		ctx.Symbol.Stable,
		ctx.Symbol.Volatile,
		strconv.FormatUint(ctx.Symbol.Seed, 10),
		strconv.FormatBool(contract.TupleAssembly),
		strconv.FormatBool(contract.EnforcePlatform),
		strconv.FormatBool(contract.IndexedUpdate),
		keySalt,
	)
}

func encodeEditorSnapshot(e *editorSnapshot, keySalt string) ([]byte, error) {
	if e == nil {
		return nil, errors.New("nil editor snapshot")
	}
	var w treeWriter
	w.putString(keySalt)
	w.putString(e.profile.ProfileHash)
	w.putString(e.profile.RegistryHash)
	w.putString(e.profile.Symbol.Stable)
	w.putString(e.profile.Symbol.Volatile)
	w.putUvarint(e.profile.Symbol.Seed)
	w.putBytes(e.prefix)
	if err := w.putStringStringMap(e.files); err != nil {
		return nil, err
	}
	if err := w.putStringMap(e.types); err != nil {
		return nil, err
	}
	if err := putUint64Values(&w, e.reserved, func(_ uint64, v bool) error {
		w.putBool(v)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := putUint64Values(&w, e.props, func(_ uint64, p editorProperty) error {
		w.putUvarint(p.owner)
		w.putUvarint(p.id)
		w.putString(p.component)
		w.putString(p.name)
		w.putString(p.typ)
		w.putString(p.library)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := putStringValues(&w, e.enums, func(items map[string]alloc.EnumValue) error {
		return putStringValues(&w, items, func(v alloc.EnumValue) error {
			w.putString(v.Name)
			w.putInt64(v.Integer)
			w.putString(v.Str)
			w.putBool(v.IsString)
			w.putUvarint(v.LocalType)
			w.putString(v.Literal)
			w.putString(v.Carrier)
			return nil
		})
	}); err != nil {
		return nil, err
	}
	if err := w.putStringStringMap(e.enumBases); err != nil {
		return nil, err
	}
	if err := w.putStringMap(e.enumStorage); err != nil {
		return nil, err
	}
	if err := w.putUint64StringMap(e.enumTypes); err != nil {
		return nil, err
	}
	if err := w.putStringMap(e.components); err != nil {
		return nil, err
	}
	if err := w.putEditorEventMap(e.events); err != nil {
		return nil, err
	}
	if err := w.putEditorGraphMap(e.graphs); err != nil {
		return nil, err
	}
	if err := w.putEditorGraphMap(e.graphIDs); err != nil {
		return nil, err
	}
	nodes := 0
	if err := w.putDeclarationFiles(e.declarationFiles, &nodes); err != nil {
		return nil, err
	}
	return w.buf, nil
}

func decodeEditorSnapshot(data []byte, ctx *generation.Context, contract emitterContract, dir, keySalt string) (*editorSnapshot, error) {
	r := treeReader{data: data}
	e := &editorSnapshot{profile: ctx, contract: contract, directory: dir}
	var err error
	var gotSalt, profileHash, registryHash, stable, volatile string
	if gotSalt, err = r.readString(); err != nil {
		return nil, err
	}
	if profileHash, err = r.readString(); err != nil {
		return nil, err
	}
	if registryHash, err = r.readString(); err != nil {
		return nil, err
	}
	if stable, err = r.readString(); err != nil {
		return nil, err
	}
	if volatile, err = r.readString(); err != nil {
		return nil, err
	}
	seed, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	if gotSalt != keySalt || profileHash != ctx.ProfileHash || registryHash != ctx.RegistryHash ||
		stable != ctx.Symbol.Stable || volatile != ctx.Symbol.Volatile || seed != ctx.Symbol.Seed {
		return nil, errors.New("editor cache context mismatch")
	}
	if e.prefix, err = r.readBytes(); err != nil {
		return nil, err
	}
	if e.files, err = r.readStringStringMap(); err != nil {
		return nil, err
	}
	if e.types, err = r.readStringMap(); err != nil {
		return nil, err
	}
	if e.reserved, err = readUint64Values(&r, r.readBool); err != nil {
		return nil, err
	}
	if e.props, err = readUint64Values(&r, func() (editorProperty, error) {
		var p editorProperty
		if p.owner, err = r.readUvarint(); err != nil {
			return p, err
		}
		if p.id, err = r.readUvarint(); err != nil {
			return p, err
		}
		if p.component, err = r.readString(); err != nil {
			return p, err
		}
		if p.name, err = r.readString(); err != nil {
			return p, err
		}
		if p.typ, err = r.readString(); err != nil {
			return p, err
		}
		if p.library, err = r.readString(); err != nil {
			return p, err
		}
		return p, nil
	}); err != nil {
		return nil, err
	}
	if e.enums, err = readStringValues(&r, func() (map[string]alloc.EnumValue, error) {
		return readStringValues(&r, func() (alloc.EnumValue, error) {
			var v alloc.EnumValue
			if v.Name, err = r.readString(); err != nil {
				return v, err
			}
			if v.Integer, err = r.readInt64(); err != nil {
				return v, err
			}
			if v.Str, err = r.readString(); err != nil {
				return v, err
			}
			if v.IsString, err = r.readBool(); err != nil {
				return v, err
			}
			if v.LocalType, err = r.readUvarint(); err != nil {
				return v, err
			}
			if v.Literal, err = r.readString(); err != nil {
				return v, err
			}
			if v.Carrier, err = r.readString(); err != nil {
				return v, err
			}
			return v, nil
		})
	}); err != nil {
		return nil, err
	}
	if e.enumBases, err = r.readStringStringMap(); err != nil {
		return nil, err
	}
	if e.enumStorage, err = r.readStringMap(); err != nil {
		return nil, err
	}
	if e.enumTypes, err = r.readUint64StringMap(); err != nil {
		return nil, err
	}
	if e.components, err = r.readStringMap(); err != nil {
		return nil, err
	}
	if e.events, err = r.readEditorEventMap(); err != nil {
		return nil, err
	}
	if e.graphs, err = r.readEditorGraphMap(); err != nil {
		return nil, err
	}
	if e.graphIDs, err = r.readEditorGraphMap(); err != nil {
		return nil, err
	}
	nodes := 0
	if e.declarationFiles, err = r.readDeclarationFiles(&nodes); err != nil {
		return nil, err
	}
	if r.pos != len(r.data) {
		return nil, errors.New("editor cache trailing data")
	}
	if e.prefix == nil || e.files == nil || e.types == nil || e.reserved == nil || e.props == nil ||
		e.enums == nil || e.enumBases == nil || e.enumStorage == nil || e.enumTypes == nil ||
		e.components == nil || e.events == nil || e.graphs == nil || e.graphIDs == nil {
		return nil, errors.New("editor cache incomplete")
	}
	return e, nil
}

func (w *treeWriter) putEditorEventMap(m map[string]listenerSignature) error {
	return putStringValues(w, m, func(l listenerSignature) error {
		w.putString(l.module)
		w.putUvarint(l.id)
		nodes := 0
		if err := w.putParams(l.params, &nodes); err != nil {
			return err
		}
		w.putString(l.platform)
		return nil
	})
}

func (r *treeReader) readEditorEventMap() (map[string]listenerSignature, error) {
	return readStringValues(r, func() (listenerSignature, error) {
		var l listenerSignature
		var err error
		if l.module, err = r.readString(); err != nil {
			return l, err
		}
		if l.id, err = r.readUvarint(); err != nil {
			return l, err
		}
		nodes := 0
		if l.params, err = r.readParams(&nodes); err != nil {
			return l, err
		}
		if l.platform, err = r.readString(); err != nil {
			return l, err
		}
		return l, nil
	})
}

func (w *treeWriter) putEditorGraphMap(m map[string]editorGraph) error {
	return putStringValues(w, m, func(g editorGraph) error {
		w.putString(g.id)
		w.putString(g.library)
		if err := putStringValues(w, g.fields, func(f editorGraphField) error {
			w.putString(f.id)
			w.putString(f.typ)
			return nil
		}); err != nil {
			return err
		}
		return w.putBoolMap(g.fieldIDs)
	})
}

func (r *treeReader) readEditorGraphMap() (map[string]editorGraph, error) {
	return readStringValues(r, func() (editorGraph, error) {
		var g editorGraph
		var err error
		if g.id, err = r.readString(); err != nil {
			return g, err
		}
		if g.library, err = r.readString(); err != nil {
			return g, err
		}
		if g.fields, err = readStringValues(r, func() (editorGraphField, error) {
			var f editorGraphField
			if f.id, err = r.readString(); err != nil {
				return f, err
			}
			if f.typ, err = r.readString(); err != nil {
				return f, err
			}
			return f, nil
		}); err != nil {
			return g, err
		}
		if g.fieldIDs, err = r.readBoolMap(); err != nil {
			return g, err
		}
		return g, nil
	})
}
