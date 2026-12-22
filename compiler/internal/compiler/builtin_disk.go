package compiler

// Machine-local disk cache for the parsed toolchain library index. The key
// is derived from the exact compiler/library/mirror hashes recorded in
// PreparedInputs; entries are checksummed, corrupt entries are removed and
// rebuilt from the pinned toolchain files fail-closed.

import (
	"craftland/compiler/internal/blobcodec"
	"errors"
	"os"
	"path/filepath"
)

const (
	builtinDiskMagic   = "FCL1BSYM"
	builtinDiskFormat  = uint8(2)
	builtinDiskVersion = "builtin-index-v3"
)

func builtinDiskKey(key builtinCacheKey) string {
	return blobcodec.DiskCacheKey(builtinDiskVersion, key.compilerHash, key.librariesHash, key.mirrorHash)
}

func parseBuiltinIndex(toolchainDir string) (*builtinSymbol, error) {
	bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return nil, err
	}
	if err := loadCallables(toolchainDir, bs); err != nil {
		return nil, err
	}
	return bs, nil
}

func loadBuiltinIndexFromDisk(toolchainDir string, key builtinCacheKey, disk *blobcodec.DiskCache) (*builtinSymbol, error) {
	dk := builtinDiskKey(key)
	if disk != nil {
		if data, err := disk.Get(dk); err == nil {
			if payload, err := blobcodec.DecodeDiskEntry(builtinDiskMagic, builtinDiskFormat, data, dk); err == nil {
				if bs, err := decodeBuiltinSymbol(payload); err == nil {
					return bs, nil
				}
			}
			disk.Remove(dk)
		} else if !os.IsNotExist(err) {
			disk.Remove(dk)
		}
	}
	bs, err := parseBuiltinIndex(toolchainDir)
	if err != nil {
		return nil, err
	}
	if disk != nil {
		if payload, err := encodeBuiltinSymbol(bs); err == nil {
			disk.Put(dk, blobcodec.EncodeDiskEntry(builtinDiskMagic, builtinDiskFormat, dk, payload))
		}
	}
	return bs, nil
}

func encodeBuiltinSymbol(bs *builtinSymbol) ([]byte, error) {
	if bs == nil {
		return nil, errors.New("nil builtin symbol")
	}
	var w blobcodec.Writer
	nodes := 0
	if err := w.PutStringMap(bs.TypesByName); err != nil {
		return nil, err
	}
	if err := w.PutStringMap(bs.EnumsByName); err != nil {
		return nil, err
	}
	if err := putNestedStringMap(&w, bs.EnumsByFile); err != nil {
		return nil, err
	}
	if err := putNestedStringMap(&w, bs.APIsByFile); err != nil {
		return nil, err
	}
	if err := putNestedStringMap(&w, bs.EventsByFile); err != nil {
		return nil, err
	}
	if err := putCallableMap(&w, bs.callables, &nodes); err != nil {
		return nil, err
	}
	if err := w.PutBoolMap(bs.libraries); err != nil {
		return nil, err
	}
	if err := w.PutBoolMap(bs.components); err != nil {
		return nil, err
	}
	if err := w.PutStringListMap(bs.componentBases); err != nil {
		return nil, err
	}
	if err := putListenerMap(&w, bs.listeners, &nodes); err != nil {
		return nil, err
	}
	if err := w.PutStringStringMap(bs.nominalBases); err != nil {
		return nil, err
	}
	if err := putComponentMirror(&w, bs.componentMirror); err != nil {
		return nil, err
	}
	if err := putPropertyMap(&w, bs.properties); err != nil {
		return nil, err
	}
	if err := putUint64StringMap(&w, bs.propertyNames); err != nil {
		return nil, err
	}
	if err := w.PutDeclarationFiles(bs.declarationFiles, &nodes); err != nil {
		return nil, err
	}
	return w.Buf, nil
}

func decodeBuiltinSymbol(data []byte) (*builtinSymbol, error) {
	r := blobcodec.Reader{Data: data}
	bs := &builtinSymbol{}
	var err error
	if bs.TypesByName, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if bs.EnumsByName, err = r.ReadStringMap(); err != nil {
		return nil, err
	}
	if bs.EnumsByFile, err = readNestedStringMap(&r); err != nil {
		return nil, err
	}
	if bs.APIsByFile, err = readNestedStringMap(&r); err != nil {
		return nil, err
	}
	if bs.EventsByFile, err = readNestedStringMap(&r); err != nil {
		return nil, err
	}
	nodes := 0
	if bs.callables, err = readCallableMap(&r, &nodes); err != nil {
		return nil, err
	}
	if bs.libraries, err = r.ReadBoolMap(); err != nil {
		return nil, err
	}
	if bs.components, err = r.ReadBoolMap(); err != nil {
		return nil, err
	}
	if bs.componentBases, err = r.ReadStringListMap(); err != nil {
		return nil, err
	}
	if bs.listeners, err = readListenerMap(&r, &nodes); err != nil {
		return nil, err
	}
	if bs.nominalBases, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if bs.componentMirror, err = readComponentMirror(&r); err != nil {
		return nil, err
	}
	if bs.properties, err = readPropertyMap(&r); err != nil {
		return nil, err
	}
	if bs.propertyNames, err = readUint64StringMap(&r); err != nil {
		return nil, err
	}
	if bs.declarationFiles, err = r.ReadDeclarationFiles(&nodes); err != nil {
		return nil, err
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("builtin cache trailing data")
	}
	if bs.TypesByName == nil || bs.EnumsByName == nil || bs.APIsByFile == nil || bs.EventsByFile == nil ||
		bs.callables == nil || bs.libraries == nil || bs.components == nil || bs.componentBases == nil ||
		bs.listeners == nil || bs.nominalBases == nil || bs.declarationFiles == nil ||
		bs.componentMirror == nil || bs.properties == nil || bs.propertyNames == nil {
		return nil, errors.New("builtin cache incomplete")
	}
	if err := validateBuiltinScalars(bs); err != nil {
		return nil, err
	}
	if err := validateIntrinsics(bs); err != nil {
		return nil, err
	}
	return bs, nil
}

func putNestedStringMap(w *blobcodec.Writer, m map[string]map[string]uint64) error {
	return blobcodec.PutStringValues(w, m, func(v map[string]uint64) error {
		return w.PutStringMap(v)
	})
}

func readNestedStringMap(r *blobcodec.Reader) (map[string]map[string]uint64, error) {
	return blobcodec.ReadStringValues(r, r.ReadStringMap)
}

func putUint64StringMap(w *blobcodec.Writer, m map[uint64]string) error {
	return blobcodec.PutUint64Values(w, m, func(_ uint64, v string) error {
		w.PutString(v)
		return nil
	})
}

func readUint64StringMap(r *blobcodec.Reader) (map[uint64]string, error) {
	return blobcodec.ReadUint64Values(r, r.ReadString)
}

func putCallableMap(w *blobcodec.Writer, m map[string][]callable, nodes *int) error {
	return blobcodec.PutStringValues(w, m, func(list []callable) error {
		w.PutCount(len(list), list == nil)
		for _, c := range list {
			w.PutString(c.file)
			w.PutString(c.owner)
			w.PutString(c.name)
			w.PutString(c.position)
			w.PutString(c.result)
			w.PutString(c.graphID)
			if err := w.PutParams(c.params, nodes); err != nil {
				return err
			}
			w.PutUvarint(c.apiID)
			w.PutBool(c.builtin)
			w.PutBool(c.async)
			if err := w.PutMaybeNode(c.resultType, nodes); err != nil {
				return err
			}
			w.PutString(c.platform)
		}
		return nil
	})
}

func readCallableMap(r *blobcodec.Reader, nodes *int) (map[string][]callable, error) {
	return blobcodec.ReadStringValues(r, func() ([]callable, error) {
		n, isNil, err := r.ReadCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("builtin cache callables invalid")
		}
		list := make([]callable, n)
		for i := range list {
			c := &list[i]
			if c.file, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.owner, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.name, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.position, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.result, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.graphID, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.params, err = r.ReadParams(nodes); err != nil {
				return nil, err
			}
			if c.apiID, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if c.builtin, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if c.async, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if c.resultType, err = r.ReadMaybeNode(nodes); err != nil {
				return nil, err
			}
			if c.platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func putListenerMap(w *blobcodec.Writer, m map[string][]listenerSignature, nodes *int) error {
	return blobcodec.PutStringValues(w, m, func(list []listenerSignature) error {
		w.PutCount(len(list), list == nil)
		for _, l := range list {
			w.PutString(l.module)
			w.PutUvarint(l.id)
			if err := w.PutParams(l.params, nodes); err != nil {
				return err
			}
			w.PutString(l.platform)
		}
		return nil
	})
}

func readListenerMap(r *blobcodec.Reader, nodes *int) (map[string][]listenerSignature, error) {
	return blobcodec.ReadStringValues(r, func() ([]listenerSignature, error) {
		n, isNil, err := r.ReadCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("builtin cache listeners invalid")
		}
		list := make([]listenerSignature, n)
		for i := range list {
			l := &list[i]
			if l.module, err = r.ReadString(); err != nil {
				return nil, err
			}
			if l.id, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if l.params, err = r.ReadParams(nodes); err != nil {
				return nil, err
			}
			if l.platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func putComponentMirror(w *blobcodec.Writer, m map[string]map[string]builtinComponent) error {
	return blobcodec.PutStringValues(w, m, func(inner map[string]builtinComponent) error {
		return blobcodec.PutStringValues(w, inner, func(c builtinComponent) error {
			w.PutString(c.Name)
			w.PutUvarint(c.ID)
			w.PutCount(len(c.Props), c.Props == nil)
			for _, p := range c.Props {
				w.PutString(p.Name)
				w.PutInt64(p.ID)
			}
			return nil
		})
	})
}

func readComponentMirror(r *blobcodec.Reader) (map[string]map[string]builtinComponent, error) {
	return blobcodec.ReadStringValues(r, func() (map[string]builtinComponent, error) {
		return blobcodec.ReadStringValues(r, func() (builtinComponent, error) {
			var c builtinComponent
			var err error
			if c.Name, err = r.ReadString(); err != nil {
				return c, err
			}
			if c.ID, err = r.ReadUvarint(); err != nil {
				return c, err
			}
			n, isNil, err := r.ReadCount()
			if err != nil {
				return c, err
			}
			if !isNil {
				if n > len(r.Data)-r.Pos {
					return c, errors.New("builtin cache props invalid")
				}
				c.Props = make([]struct {
					Name string
					ID   int64
				}, n)
				for i := range c.Props {
					if c.Props[i].Name, err = r.ReadString(); err != nil {
						return c, err
					}
					if c.Props[i].ID, err = r.ReadInt64(); err != nil {
						return c, err
					}
				}
			}
			return c, nil
		})
	})
}

func putPropertyMap(w *blobcodec.Writer, m map[string][]builtinProperty) error {
	return blobcodec.PutStringValues(w, m, func(list []builtinProperty) error {
		w.PutCount(len(list), list == nil)
		for _, p := range list {
			w.PutString(p.library)
			w.PutString(p.component)
			w.PutString(p.member)
			w.PutString(p.typ)
			w.PutUvarint(p.owner)
			w.PutUvarint(p.id)
			w.PutBool(p.readOnly)
			w.PutString(p.platform)
		}
		return nil
	})
}

func readPropertyMap(r *blobcodec.Reader) (map[string][]builtinProperty, error) {
	return blobcodec.ReadStringValues(r, func() ([]builtinProperty, error) {
		n, isNil, err := r.ReadCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("builtin cache properties invalid")
		}
		list := make([]builtinProperty, n)
		for i := range list {
			p := &list[i]
			if p.library, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.component, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.member, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.typ, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.owner, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if p.id, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if p.readOnly, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if p.platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}
