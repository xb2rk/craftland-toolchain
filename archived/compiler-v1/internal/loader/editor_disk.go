package loader

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/generation"
)

const (
	editorDiskMagic   = "FCL1EDGN"
	editorDiskFormat  = uint8(3)
	editorDiskVersion = "editorgen-snapshot-v4"
)

func EditorGenKeySalt(files []contract.SourceFile) string {
	parts := []string{editorDiskVersion}
	for _, f := range files {
		parts = append(parts, f.Path, f.SHA256, strconv.FormatInt(f.Size, 10))
	}
	return blobcodec.DiskCacheKey(parts...)
}

func LoadEditorSnapshot(ctx *generation.Context, contract EmitterContract, dir string, disk *blobcodec.DiskCache, keySalt string) (*EditorSnapshot, error) {
	file := filepath.Join(dir, generation.EditorGenSymbolName)
	key := ""
	if disk != nil {
		key = EditorDiskKey(ctx, contract, keySalt)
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
	library, err := os.ReadFile(filepath.Join(dir, EditorGenLibrary))
	if err != nil {
		return nil, err
	}
	e, err := ParseEditorSnapshot(ctx, data, library, dir)
	if err != nil {
		return nil, err
	}
	e.Directory = dir
	e.Contract = contract
	for name, digest := range e.Files {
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

func verifyEditorFiles(e *EditorSnapshot, dir string) bool {
	if len(e.Files) == 0 || e.Files[generation.EditorGenSymbolName] == "" || e.Files[EditorGenLibrary] == "" {
		return false
	}
	for name, digest := range e.Files {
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

func EditorDiskKey(ctx *generation.Context, contract EmitterContract, keySalt string) string {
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

// SemanticDigest hashes the compiler-consumed semantic content of the editor
// snapshot. It intentionally excludes raw EditorGen file hashes and symbol
// volatile/stable fingerprint strings; those can change when Studio regenerates
// editorGen without changing the parsed semantic snapshot. Any semantic field
// that affects bind/emit/validate must be included (fail-closed by inclusion).
func (e *EditorSnapshot) SemanticDigest() (string, error) {
	if e == nil {
		return "", errors.New("nil editor snapshot")
	}
	var w blobcodec.Writer
	w.PutString(editorDiskVersion)
	if e.Profile != nil {
		w.PutUvarint(e.Profile.Symbol.Seed)
		w.PutString(e.Profile.ProfileHash)
		w.PutString(e.Profile.RegistryHash)
	}
	w.PutBool(e.Contract.TupleAssembly)
	w.PutBool(e.Contract.EnforcePlatform)
	w.PutBool(e.Contract.IndexedUpdate)
	w.PutBytes(e.Prefix)
	// NOTE: deliberately NOT including e.Files (raw editorGen file hashes).
	if err := w.PutStringMap(e.Types); err != nil {
		return "", err
	}
	if err := blobcodec.PutUint64Values(&w, e.Reserved, func(_ uint64, v bool) error { w.PutBool(v); return nil }); err != nil {
		return "", err
	}
	if err := blobcodec.PutUint64Values(&w, e.Props, func(_ uint64, p EditorProperty) error {
		w.PutUvarint(p.Owner)
		w.PutUvarint(p.ID)
		w.PutString(p.Component)
		w.PutString(p.Name)
		w.PutString(p.Typ)
		w.PutString(p.Library)
		return nil
	}); err != nil {
		return "", err
	}
	if err := blobcodec.PutStringValues(&w, e.Enums, func(items map[string]alloc.EnumValue) error {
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
		return "", err
	}
	if err := w.PutStringStringMap(e.EnumBases); err != nil {
		return "", err
	}
	if err := w.PutStringMap(e.EnumStorage); err != nil {
		return "", err
	}
	if err := PutUint64StringMap(&w, e.EnumTypes); err != nil {
		return "", err
	}
	if err := w.PutStringMap(e.Components); err != nil {
		return "", err
	}
	if err := putEditorEventMap(&w, e.Events); err != nil {
		return "", err
	}
	if err := putEditorGraphMap(&w, e.Graphs); err != nil {
		return "", err
	}
	if err := putEditorGraphMap(&w, e.GraphIDs); err != nil {
		return "", err
	}
	nodes := 0
	if err := w.PutDeclarationFiles(e.DeclarationFiles, &nodes); err != nil {
		return "", err
	}
	sum := sha256.Sum256(w.Buf)
	return hex.EncodeToString(sum[:]), nil
}

func encodeEditorSnapshot(e *EditorSnapshot, keySalt string) ([]byte, error) {
	if e == nil {
		return nil, errors.New("nil editor snapshot")
	}
	var w blobcodec.Writer
	w.PutString(keySalt)
	w.PutString(e.Profile.ProfileHash)
	w.PutString(e.Profile.RegistryHash)
	w.PutString(e.Profile.Symbol.Stable)
	w.PutString(e.Profile.Symbol.Volatile)
	w.PutUvarint(e.Profile.Symbol.Seed)
	w.PutBytes(e.Prefix)
	if err := w.PutStringStringMap(e.Files); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.Types); err != nil {
		return nil, err
	}
	if err := blobcodec.PutUint64Values(&w, e.Reserved, func(_ uint64, v bool) error {
		w.PutBool(v)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := blobcodec.PutUint64Values(&w, e.Props, func(_ uint64, p EditorProperty) error {
		w.PutUvarint(p.Owner)
		w.PutUvarint(p.ID)
		w.PutString(p.Component)
		w.PutString(p.Name)
		w.PutString(p.Typ)
		w.PutString(p.Library)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := blobcodec.PutStringValues(&w, e.Enums, func(items map[string]alloc.EnumValue) error {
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
	if err := w.PutStringStringMap(e.EnumBases); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.EnumStorage); err != nil {
		return nil, err
	}
	if err := PutUint64StringMap(&w, e.EnumTypes); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(e.Components); err != nil {
		return nil, err
	}
	if err := putEditorEventMap(&w, e.Events); err != nil {
		return nil, err
	}
	if err := putEditorGraphMap(&w, e.Graphs); err != nil {
		return nil, err
	}
	if err := putEditorGraphMap(&w, e.GraphIDs); err != nil {
		return nil, err
	}
	nodes := 0
	if err := w.PutDeclarationFiles(e.DeclarationFiles, &nodes); err != nil {
		return nil, err
	}
	return w.Buf, nil
}

func decodeEditorSnapshot(data []byte, ctx *generation.Context, contract EmitterContract, dir, keySalt string) (*EditorSnapshot, error) {
	r := blobcodec.Reader{Data: data}
	e := &EditorSnapshot{Profile: ctx, Contract: contract, Directory: dir}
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
	if e.Prefix, err = r.ReadBytes(); err != nil {
		return nil, err
	}
	if e.Files, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if e.Types, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.Reserved, err = blobcodec.ReadUint64Values(&r, r.ReadBool); err != nil {
		return nil, err
	}
	if e.Props, err = blobcodec.ReadUint64Values(&r, func() (EditorProperty, error) {
		var p EditorProperty
		if p.Owner, err = r.ReadUvarint(); err != nil {
			return p, err
		}
		if p.ID, err = r.ReadUvarint(); err != nil {
			return p, err
		}
		if p.Component, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.Name, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.Typ, err = r.ReadString(); err != nil {
			return p, err
		}
		if p.Library, err = r.ReadString(); err != nil {
			return p, err
		}
		return p, nil
	}); err != nil {
		return nil, err
	}
	if e.Enums, err = blobcodec.ReadStringValues(&r, func() (map[string]alloc.EnumValue, error) {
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
	if e.EnumBases, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if e.EnumStorage, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.EnumTypes, err = ReadUint64StringMap(&r); err != nil {
		return nil, err
	}
	if e.Components, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if e.Events, err = readEditorEventMap(&r); err != nil {
		return nil, err
	}
	if e.Graphs, err = readEditorGraphMap(&r); err != nil {
		return nil, err
	}
	if e.GraphIDs, err = readEditorGraphMap(&r); err != nil {
		return nil, err
	}
	nodes := 0
	if e.DeclarationFiles, err = r.ReadDeclarationFiles(&nodes); err != nil {
		return nil, err
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("editor cache trailing data")
	}
	if e.Prefix == nil || e.Files == nil || e.Types == nil || e.Reserved == nil || e.Props == nil ||
		e.Enums == nil || e.EnumBases == nil || e.EnumStorage == nil || e.EnumTypes == nil ||
		e.Components == nil || e.Events == nil || e.Graphs == nil || e.GraphIDs == nil {
		return nil, errors.New("editor cache incomplete")
	}
	return e, nil
}

func putEditorEventMap(w *blobcodec.Writer, m map[string]ListenerSignature) error {
	return blobcodec.PutStringValues(w, m, func(l ListenerSignature) error {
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

func readEditorEventMap(r *blobcodec.Reader) (map[string]ListenerSignature, error) {
	return blobcodec.ReadStringValues(r, func() (ListenerSignature, error) {
		var l ListenerSignature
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

func putEditorGraphMap(w *blobcodec.Writer, m map[string]EditorGraph) error {
	return blobcodec.PutStringValues(w, m, func(g EditorGraph) error {
		w.PutString(g.ID)
		w.PutString(g.Library)
		if err := blobcodec.PutStringValues(w, g.Fields, func(f EditorGraphField) error {
			w.PutString(f.ID)
			w.PutString(f.Typ)
			return nil
		}); err != nil {
			return err
		}
		return w.PutBoolMap(g.FieldIDs)
	})
}

func readEditorGraphMap(r *blobcodec.Reader) (map[string]EditorGraph, error) {
	return blobcodec.ReadStringValues(r, func() (EditorGraph, error) {
		var g EditorGraph
		var err error
		if g.ID, err = r.ReadString(); err != nil {
			return g, err
		}
		if g.Library, err = r.ReadString(); err != nil {
			return g, err
		}
		if g.Fields, err = blobcodec.ReadStringValues(r, func() (EditorGraphField, error) {
			var f EditorGraphField
			if f.ID, err = r.ReadString(); err != nil {
				return f, err
			}
			if f.Typ, err = r.ReadString(); err != nil {
				return f, err
			}
			return f, nil
		}); err != nil {
			return g, err
		}
		if g.FieldIDs, err = r.ReadBoolMap(); err != nil {
			return g, err
		}
		return g, nil
	})
}
