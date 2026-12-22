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
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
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
	return blobcodec.DiskCacheKey(parts...)
}

func loadEditorSnapshot(ctx *generation.Context, contract emitterContract, dir string, disk *blobcodec.DiskCache, keySalt string) (*editorSnapshot, error) {
	file := filepath.Join(dir, generation.EditorGenSymbolName)
	key := ""
	if disk != nil {
		key = editorDiskKey(ctx, contract, keySalt)
		if data, err := disk.Get(key); err == nil {
			if payload, err := blobcodec.DecodeDiskEntry(editorDiskMagic, editorDiskFormat, data, key); err == nil {
				if e, err := decodeEditorSnapshot(payload, ctx, contract, dir, keySalt); err == nil {
					if verifyEditorFiles(e, dir) {
						return e, nil
					}
				}
			}
			disk.Remove(key)
		} else if !os.IsNotExist(err) {
			disk.Remove(key)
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
			disk.Put(key, blobcodec.EncodeDiskEntry(editorDiskMagic, editorDiskFormat, key, payload))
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
	return blobcodec.DiskCacheKey(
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
	var w blobcodec.Writer
	w.PutString(keySalt)
	w.PutString(e.profile.ProfileHash)
	w.PutString(e.profile.RegistryHash)
	w.PutString(e.profile.Symbol.Stable)
	w.PutString(e.profile.Symbol.Volatile)
	w.PutUvarint(e.profile.Symbol.Seed)
	w.PutBytes(e.prefix)
	if err := w.PutStringStringMap(e.files); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.types); err != nil {
		return nil, err
	}
	if err := blobcodec.PutUint64Values(&w, e.reserved, func(_ uint64, v bool) error {
		w.PutBool(v)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := blobcodec.PutUint64Values(&w, e.props, func(_ uint64, p editorProperty) error {
		w.PutUvarint(p.owner)
		w.PutUvarint(p.id)
		w.PutString(p.component)
		w.PutString(p.name)
		w.PutString(p.typ)
		w.PutString(p.library)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := blobcodec.PutStringValues(&w, e.enums, func(items map[string]alloc.EnumValue) error {
		return blobcodec.PutStringValues(&w, items, func(v alloc.EnumValue) error {
			w.PutString(v.Name)
			w.PutInt64(v.Integer)
			w.PutString(v.Str)
			w.PutBool(v.IsString)
			w.PutUvarint(v.LocalType)
			w.PutString(v.Literal)
			w.PutString(v.Carrier)
			return nil
		})
	}); err != nil {
		return nil, err
	}
	if err := w.PutStringStringMap(e.enumBases); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.enumStorage); err != nil {
		return nil, err
	}
	if err := loader.PutUint64StringMap(&w, e.enumTypes); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.components); err != nil {
		return nil, err
	}
	if err := putEditorEventMap(&w, e.events); err != nil {
		return nil, err
	}
	if err := putEditorGraphMap(&w, e.graphs); err != nil {
		return nil, err
	}
	if err := putEditorGraphMap(&w, e.graphIDs); err != nil {
		return nil, err
	}
	nodes := 0
	if err := w.PutDeclarationFiles(e.declarationFiles, &nodes); err != nil {
		return nil, err
	}
	return w.Buf, nil
}

func decodeEditorSnapshot(data []byte, ctx *generation.Context, contract emitterContract, dir, keySalt string) (*editorSnapshot, error) {
	r := blobcodec.Reader{Data: data}
	e := &editorSnapshot{profile: ctx, contract: contract, directory: dir}
	var err error
	var gotSalt, profileHash, registryHash, stable, volatile string
	if gotSalt, err = r.ReadString(); err != nil {
		return nil, err
	}
	if profileHash, err = r.ReadString(); err != nil {
		return nil, err
	}
	if registryHash, err = r.ReadString(); err != nil {
		return nil, err
	}
	if stable, err = r.ReadString(); err != nil {
		return nil, err
	}
	if volatile, err = r.ReadString(); err != nil {
		return nil, err
	}
	seed, err := r.ReadUvarint()
	if err != nil {
		return nil, err
	}
	if gotSalt != keySalt || profileHash != ctx.ProfileHash || registryHash != ctx.RegistryHash ||
		stable != ctx.Symbol.Stable || volatile != ctx.Symbol.Volatile || seed != ctx.Symbol.Seed {
		return nil, errors.New("editor cache context mismatch")
	}
	if e.prefix, err = r.ReadBytes(); err != nil {
		return nil, err
	}
	if e.files, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if e.types, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.reserved, err = blobcodec.ReadUint64Values(&r, r.ReadBool); err != nil {
		return nil, err
	}
	if e.props, err = blobcodec.ReadUint64Values(&r, func() (editorProperty, error) {
		var p editorProperty
		if p.owner, err = r.ReadUvarint(); err != nil {
			return p, err
		}
		if p.id, err = r.ReadUvarint(); err != nil {
			return p, err
		}
		if p.component, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.name, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.typ, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.library, err = r.ReadString(); err != nil {
			return p, err
		}
		return p, nil
	}); err != nil {
		return nil, err
	}
	if e.enums, err = blobcodec.ReadStringValues(&r, func() (map[string]alloc.EnumValue, error) {
		return blobcodec.ReadStringValues(&r, func() (alloc.EnumValue, error) {
			var v alloc.EnumValue
			if v.Name, err = r.ReadString(); err != nil {
				return v, err
			}
			if v.Integer, err = r.ReadInt64(); err != nil {
				return v, err
			}
			if v.Str, err = r.ReadString(); err != nil {
				return v, err
			}
			if v.IsString, err = r.ReadBool(); err != nil {
				return v, err
			}
			if v.LocalType, err = r.ReadUvarint(); err != nil {
				return v, err
			}
			if v.Literal, err = r.ReadString(); err != nil {
				return v, err
			}
			if v.Carrier, err = r.ReadString(); err != nil {
				return v, err
			}
			return v, nil
		})
	}); err != nil {
		return nil, err
	}
	if e.enumBases, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if e.enumStorage, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.enumTypes, err = loader.ReadUint64StringMap(&r); err != nil {
		return nil, err
	}
	if e.components, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.events, err = readEditorEventMap(&r); err != nil {
		return nil, err
	}
	if e.graphs, err = readEditorGraphMap(&r); err != nil {
		return nil, err
	}
	if e.graphIDs, err = readEditorGraphMap(&r); err != nil {
		return nil, err
	}
	nodes := 0
	if e.declarationFiles, err = r.ReadDeclarationFiles(&nodes); err != nil {
		return nil, err
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("editor cache trailing data")
	}
	if e.prefix == nil || e.files == nil || e.types == nil || e.reserved == nil || e.props == nil ||
		e.enums == nil || e.enumBases == nil || e.enumStorage == nil || e.enumTypes == nil ||
		e.components == nil || e.events == nil || e.graphs == nil || e.graphIDs == nil {
		return nil, errors.New("editor cache incomplete")
	}
	return e, nil
}

func putEditorEventMap(w *blobcodec.Writer, m map[string]loader.ListenerSignature) error {
	return blobcodec.PutStringValues(w, m, func(l loader.ListenerSignature) error {
		w.PutString(l.Module)
		w.PutUvarint(l.ID)
		nodes := 0
		if err := w.PutParams(l.Params, &nodes); err != nil {
			return err
		}
		w.PutString(l.Platform)
		return nil
	})
}

func readEditorEventMap(r *blobcodec.Reader) (map[string]loader.ListenerSignature, error) {
	return blobcodec.ReadStringValues(r, func() (loader.ListenerSignature, error) {
		var l loader.ListenerSignature
		var err error
		if l.Module, err = r.ReadString(); err != nil {
			return l, err
		}
		if l.ID, err = r.ReadUvarint(); err != nil {
			return l, err
		}
		nodes := 0
		if l.Params, err = r.ReadParams(&nodes); err != nil {
			return l, err
		}
		if l.Platform, err = r.ReadString(); err != nil {
			return l, err
		}
		return l, nil
	})
}

func putEditorGraphMap(w *blobcodec.Writer, m map[string]editorGraph) error {
	return blobcodec.PutStringValues(w, m, func(g editorGraph) error {
		w.PutString(g.id)
		w.PutString(g.library)
		if err := blobcodec.PutStringValues(w, g.fields, func(f editorGraphField) error {
			w.PutString(f.id)
			w.PutString(f.typ)
			return nil
		}); err != nil {
			return err
		}
		return w.PutBoolMap(g.fieldIDs)
	})
}

func readEditorGraphMap(r *blobcodec.Reader) (map[string]editorGraph, error) {
	return blobcodec.ReadStringValues(r, func() (editorGraph, error) {
		var g editorGraph
		var err error
		if g.id, err = r.ReadString(); err != nil {
			return g, err
		}
		if g.library, err = r.ReadString(); err != nil {
			return g, err
		}
		if g.fields, err = blobcodec.ReadStringValues(r, func() (editorGraphField, error) {
			var f editorGraphField
			if f.id, err = r.ReadString(); err != nil {
				return f, err
			}
			if f.typ, err = r.ReadString(); err != nil {
				return f, err
			}
			return f, nil
		}); err != nil {
			return g, err
		}
		if g.fieldIDs, err = r.ReadBoolMap(); err != nil {
			return g, err
		}
		return g, nil
	})
}
