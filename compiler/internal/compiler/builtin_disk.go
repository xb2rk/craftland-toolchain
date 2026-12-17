package compiler

// Machine-local disk cache for the parsed toolchain library index. The key
// is derived from the exact compiler/library/mirror hashes recorded in
// PreparedInputs; entries are checksummed, corrupt entries are removed and
// rebuilt from the pinned toolchain files fail-closed.

import (
	"errors"
	"os"
	"path/filepath"
)

const (
	builtinDiskMagic   = "FCL1BSYM"
	builtinDiskFormat  = uint8(1)
	builtinDiskVersion = "builtin-index-v1"
)

func builtinDiskKey(key builtinCacheKey) string {
	return diskCacheKey(builtinDiskVersion, key.compilerHash, key.librariesHash, key.mirrorHash)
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

func loadBuiltinIndexFromDisk(toolchainDir string, key builtinCacheKey, disk *l1DiskCache) (*builtinSymbol, error) {
	dk := builtinDiskKey(key)
	if disk != nil {
		if data, err := disk.get(dk); err == nil {
			if payload, err := decodeDiskEntry(builtinDiskMagic, builtinDiskFormat, data, dk); err == nil {
				if bs, err := decodeBuiltinSymbol(payload); err == nil {
					return bs, nil
				}
			}
			disk.remove(dk)
		} else if !os.IsNotExist(err) {
			disk.remove(dk)
		}
	}
	bs, err := parseBuiltinIndex(toolchainDir)
	if err != nil {
		return nil, err
	}
	if disk != nil {
		if payload, err := encodeBuiltinSymbol(bs); err == nil {
			disk.put(dk, encodeDiskEntry(builtinDiskMagic, builtinDiskFormat, dk, payload))
		}
	}
	return bs, nil
}

func encodeBuiltinSymbol(bs *builtinSymbol) ([]byte, error) {
	if bs == nil {
		return nil, errors.New("nil builtin symbol")
	}
	var w treeWriter
	nodes := 0
	if err := w.putStringMap(bs.TypesByName); err != nil {
		return nil, err
	}
	if err := w.putStringMap(bs.EnumsByName); err != nil {
		return nil, err
	}
	if err := w.putNestedStringMap(bs.APIsByFile); err != nil {
		return nil, err
	}
	if err := w.putNestedStringMap(bs.EventsByFile); err != nil {
		return nil, err
	}
	if err := w.putCallableMap(bs.callables, &nodes); err != nil {
		return nil, err
	}
	if err := w.putBoolMap(bs.libraries); err != nil {
		return nil, err
	}
	if err := w.putBoolMap(bs.components); err != nil {
		return nil, err
	}
	if err := w.putStringListMap(bs.componentBases); err != nil {
		return nil, err
	}
	if err := w.putListenerMap(bs.listeners, &nodes); err != nil {
		return nil, err
	}
	if err := w.putBuiltinEnumMap(bs.enumDecls, &nodes); err != nil {
		return nil, err
	}
	if err := w.putStringStringListMap(bs.aliases); err != nil {
		return nil, err
	}
	if err := w.putStringStringMap(bs.nominalBases); err != nil {
		return nil, err
	}
	if err := w.putComponentMirror(bs.componentMirror); err != nil {
		return nil, err
	}
	if err := w.putPropertyMap(bs.properties); err != nil {
		return nil, err
	}
	if err := w.putUint64StringMap(bs.propertyNames); err != nil {
		return nil, err
	}
	return w.buf, nil
}

func decodeBuiltinSymbol(data []byte) (*builtinSymbol, error) {
	r := treeReader{data: data}
	bs := &builtinSymbol{}
	var err error
	if bs.TypesByName, err = r.readStringMap(); err != nil {
		return nil, err
	}
	if bs.EnumsByName, err = r.readStringMap(); err != nil {
		return nil, err
	}
	if bs.APIsByFile, err = r.readNestedStringMap(); err != nil {
		return nil, err
	}
	if bs.EventsByFile, err = r.readNestedStringMap(); err != nil {
		return nil, err
	}
	nodes := 0
	if bs.callables, err = r.readCallableMap(&nodes); err != nil {
		return nil, err
	}
	if bs.libraries, err = r.readBoolMap(); err != nil {
		return nil, err
	}
	if bs.components, err = r.readBoolMap(); err != nil {
		return nil, err
	}
	if bs.componentBases, err = r.readStringListMap(); err != nil {
		return nil, err
	}
	if bs.listeners, err = r.readListenerMap(&nodes); err != nil {
		return nil, err
	}
	if bs.enumDecls, err = r.readBuiltinEnumMap(&nodes); err != nil {
		return nil, err
	}
	if bs.aliases, err = r.readStringStringListMap(); err != nil {
		return nil, err
	}
	if bs.nominalBases, err = r.readStringStringMap(); err != nil {
		return nil, err
	}
	if bs.componentMirror, err = r.readComponentMirror(); err != nil {
		return nil, err
	}
	if bs.properties, err = r.readPropertyMap(); err != nil {
		return nil, err
	}
	if bs.propertyNames, err = r.readUint64StringMap(); err != nil {
		return nil, err
	}
	if r.pos != len(r.data) {
		return nil, errors.New("builtin cache trailing data")
	}
	if bs.TypesByName == nil || bs.EnumsByName == nil || bs.APIsByFile == nil || bs.EventsByFile == nil ||
		bs.callables == nil || bs.libraries == nil || bs.components == nil || bs.componentBases == nil ||
		bs.listeners == nil || bs.enumDecls == nil || bs.aliases == nil || bs.nominalBases == nil ||
		bs.componentMirror == nil || bs.properties == nil || bs.propertyNames == nil {
		return nil, errors.New("builtin cache incomplete")
	}
	return bs, nil
}

func (w *treeWriter) putNestedStringMap(m map[string]map[string]uint64) error {
	return putStringValues(w, m, func(v map[string]uint64) error {
		return w.putStringMap(v)
	})
}

func (r *treeReader) readNestedStringMap() (map[string]map[string]uint64, error) {
	return readStringValues(r, r.readStringMap)
}

func (w *treeWriter) putUint64StringMap(m map[uint64]string) error {
	return putUint64Values(w, m, func(_ uint64, v string) error {
		w.putString(v)
		return nil
	})
}

func (r *treeReader) readUint64StringMap() (map[uint64]string, error) {
	return readUint64Values(r, r.readString)
}

func (w *treeWriter) putCallableMap(m map[string][]callable, nodes *int) error {
	return putStringValues(w, m, func(list []callable) error {
		w.putCount(len(list), list == nil)
		for _, c := range list {
			w.putString(c.file)
			w.putString(c.owner)
			w.putString(c.name)
			w.putString(c.position)
			w.putString(c.result)
			w.putString(c.graphID)
			if err := w.putParams(c.params, nodes); err != nil {
				return err
			}
			w.putUvarint(c.apiID)
			w.putBool(c.builtin)
			w.putBool(c.async)
			if err := w.putMaybeNode(c.resultType, nodes); err != nil {
				return err
			}
			w.putString(c.platform)
		}
		return nil
	})
}

func (r *treeReader) readCallableMap(nodes *int) (map[string][]callable, error) {
	return readStringValues(r, func() ([]callable, error) {
		n, isNil, err := r.readCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.data)-r.pos {
			return nil, errors.New("builtin cache callables invalid")
		}
		list := make([]callable, n)
		for i := range list {
			c := &list[i]
			if c.file, err = r.readString(); err != nil {
				return nil, err
			}
			if c.owner, err = r.readString(); err != nil {
				return nil, err
			}
			if c.name, err = r.readString(); err != nil {
				return nil, err
			}
			if c.position, err = r.readString(); err != nil {
				return nil, err
			}
			if c.result, err = r.readString(); err != nil {
				return nil, err
			}
			if c.graphID, err = r.readString(); err != nil {
				return nil, err
			}
			if c.params, err = r.readParams(nodes); err != nil {
				return nil, err
			}
			if c.apiID, err = r.readUvarint(); err != nil {
				return nil, err
			}
			if c.builtin, err = r.readBool(); err != nil {
				return nil, err
			}
			if c.async, err = r.readBool(); err != nil {
				return nil, err
			}
			if c.resultType, err = r.readMaybeNode(nodes); err != nil {
				return nil, err
			}
			if c.platform, err = r.readString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func (w *treeWriter) putListenerMap(m map[string][]listenerSignature, nodes *int) error {
	return putStringValues(w, m, func(list []listenerSignature) error {
		w.putCount(len(list), list == nil)
		for _, l := range list {
			w.putString(l.module)
			w.putUvarint(l.id)
			if err := w.putParams(l.params, nodes); err != nil {
				return err
			}
			w.putString(l.platform)
		}
		return nil
	})
}

func (r *treeReader) readListenerMap(nodes *int) (map[string][]listenerSignature, error) {
	return readStringValues(r, func() ([]listenerSignature, error) {
		n, isNil, err := r.readCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.data)-r.pos {
			return nil, errors.New("builtin cache listeners invalid")
		}
		list := make([]listenerSignature, n)
		for i := range list {
			l := &list[i]
			if l.module, err = r.readString(); err != nil {
				return nil, err
			}
			if l.id, err = r.readUvarint(); err != nil {
				return nil, err
			}
			if l.params, err = r.readParams(nodes); err != nil {
				return nil, err
			}
			if l.platform, err = r.readString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func (w *treeWriter) putBuiltinEnumMap(m map[string][]builtinEnum, nodes *int) error {
	return putStringValues(w, m, func(list []builtinEnum) error {
		w.putCount(len(list), list == nil)
		for _, e := range list {
			w.putString(e.file)
			if err := w.putDecl(e.decl, nodes); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *treeReader) readBuiltinEnumMap(nodes *int) (map[string][]builtinEnum, error) {
	return readStringValues(r, func() ([]builtinEnum, error) {
		n, isNil, err := r.readCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.data)-r.pos {
			return nil, errors.New("builtin cache enums invalid")
		}
		list := make([]builtinEnum, n)
		for i := range list {
			if list[i].file, err = r.readString(); err != nil {
				return nil, err
			}
			if list[i].decl, err = r.readDecl(nodes); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func (w *treeWriter) putComponentMirror(m map[string]map[string]builtinComponent) error {
	return putStringValues(w, m, func(inner map[string]builtinComponent) error {
		return putStringValues(w, inner, func(c builtinComponent) error {
			w.putString(c.Name)
			w.putUvarint(c.ID)
			w.putCount(len(c.Props), c.Props == nil)
			for _, p := range c.Props {
				w.putString(p.Name)
				w.putInt64(p.ID)
			}
			return nil
		})
	})
}

func (r *treeReader) readComponentMirror() (map[string]map[string]builtinComponent, error) {
	return readStringValues(r, func() (map[string]builtinComponent, error) {
		return readStringValues(r, func() (builtinComponent, error) {
			var c builtinComponent
			var err error
			if c.Name, err = r.readString(); err != nil {
				return c, err
			}
			if c.ID, err = r.readUvarint(); err != nil {
				return c, err
			}
			n, isNil, err := r.readCount()
			if err != nil {
				return c, err
			}
			if !isNil {
				if n > len(r.data)-r.pos {
					return c, errors.New("builtin cache props invalid")
				}
				c.Props = make([]struct {
					Name string
					ID   int64
				}, n)
				for i := range c.Props {
					if c.Props[i].Name, err = r.readString(); err != nil {
						return c, err
					}
					if c.Props[i].ID, err = r.readInt64(); err != nil {
						return c, err
					}
				}
			}
			return c, nil
		})
	})
}

func (w *treeWriter) putPropertyMap(m map[string][]builtinProperty) error {
	return putStringValues(w, m, func(list []builtinProperty) error {
		w.putCount(len(list), list == nil)
		for _, p := range list {
			w.putString(p.library)
			w.putString(p.component)
			w.putString(p.member)
			w.putString(p.typ)
			w.putUvarint(p.owner)
			w.putUvarint(p.id)
			w.putBool(p.readOnly)
			w.putString(p.platform)
		}
		return nil
	})
}

func (r *treeReader) readPropertyMap() (map[string][]builtinProperty, error) {
	return readStringValues(r, func() ([]builtinProperty, error) {
		n, isNil, err := r.readCount()
		if err != nil {
			return nil, err
		}
		if isNil {
			return nil, nil
		}
		if n > len(r.data)-r.pos {
			return nil, errors.New("builtin cache properties invalid")
		}
		list := make([]builtinProperty, n)
		for i := range list {
			p := &list[i]
			if p.library, err = r.readString(); err != nil {
				return nil, err
			}
			if p.component, err = r.readString(); err != nil {
				return nil, err
			}
			if p.member, err = r.readString(); err != nil {
				return nil, err
			}
			if p.typ, err = r.readString(); err != nil {
				return nil, err
			}
			if p.owner, err = r.readUvarint(); err != nil {
				return nil, err
			}
			if p.id, err = r.readUvarint(); err != nil {
				return nil, err
			}
			if p.readOnly, err = r.readBool(); err != nil {
				return nil, err
			}
			if p.platform, err = r.readString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}
