package loader

import (
	"craftland/compiler/internal/blobcodec"
	"errors"
)

// EncodeBuiltinSymbol serializes the full builtin index (mirror IDs,
// callables, listeners, properties and declaration files) into one
// payload for the machine-local disk cache.
func EncodeBuiltinSymbol(bs *BuiltinSymbol) ([]byte, error) {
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
	if err := putCallableMap(&w, bs.Callables, &nodes); err != nil {
		return nil, err
	}
	if err := w.PutBoolMap(bs.Libraries); err != nil {
		return nil, err
	}
	if err := w.PutBoolMap(bs.Components); err != nil {
		return nil, err
	}
	if err := w.PutStringListMap(bs.ComponentBases); err != nil {
		return nil, err
	}
	if err := putListenerMap(&w, bs.Listeners, &nodes); err != nil {
		return nil, err
	}
	if err := w.PutStringStringMap(bs.NominalBases); err != nil {
		return nil, err
	}
	if err := putComponentMirror(&w, bs.ComponentMirror); err != nil {
		return nil, err
	}
	if err := putPropertyMap(&w, bs.Properties); err != nil {
		return nil, err
	}
	if err := PutUint64StringMap(&w, bs.PropertyNames); err != nil {
		return nil, err
	}
	if err := w.PutDeclarationFiles(bs.DeclarationFiles, &nodes); err != nil {
		return nil, err
	}
	return w.Buf, nil
}

func DecodeBuiltinSymbol(data []byte) (*BuiltinSymbol, error) {
	r := blobcodec.Reader{Data: data}
	bs := &BuiltinSymbol{}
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
	if bs.Callables, err = readCallableMap(&r, &nodes); err != nil {
		return nil, err
	}
	if bs.Libraries, err = r.ReadBoolMap(); err != nil {
		return nil, err
	}
	if bs.Components, err = r.ReadBoolMap(); err != nil {
		return nil, err
	}
	if bs.ComponentBases, err = r.ReadStringListMap(); err != nil {
		return nil, err
	}
	if bs.Listeners, err = readListenerMap(&r, &nodes); err != nil {
		return nil, err
	}
	if bs.NominalBases, err = r.ReadStringStringMap(); err != nil {
		return nil, err
	}
	if bs.ComponentMirror, err = readComponentMirror(&r); err != nil {
		return nil, err
	}
	if bs.Properties, err = readPropertyMap(&r); err != nil {
		return nil, err
	}
	if bs.PropertyNames, err = ReadUint64StringMap(&r); err != nil {
		return nil, err
	}
	if bs.DeclarationFiles, err = r.ReadDeclarationFiles(&nodes); err != nil {
		return nil, err
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("builtin cache trailing data")
	}
	if bs.TypesByName == nil || bs.EnumsByName == nil || bs.APIsByFile == nil || bs.EventsByFile == nil ||
		bs.Callables == nil || bs.Libraries == nil || bs.Components == nil || bs.ComponentBases == nil ||
		bs.Listeners == nil || bs.NominalBases == nil || bs.DeclarationFiles == nil ||
		bs.ComponentMirror == nil || bs.Properties == nil || bs.PropertyNames == nil {
		return nil, errors.New("builtin cache incomplete")
	}
	// Pin validation intentionally lives in the pipeline wrappers
	// (loadBuiltinSymbol / loadBuiltinIndexFromDisk in
	// internal/compiler): the carrier pins it checks are compiler-owned.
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

func PutUint64StringMap(w *blobcodec.Writer, m map[uint64]string) error {
	return blobcodec.PutUint64Values(w, m, func(_ uint64, v string) error {
		w.PutString(v)
		return nil
	})
}

func ReadUint64StringMap(r *blobcodec.Reader) (map[uint64]string, error) {
	return blobcodec.ReadUint64Values(r, r.ReadString)
}

func putCallableMap(w *blobcodec.Writer, m map[string][]Callable, nodes *int) error {
	return blobcodec.PutStringValues(w, m, func(list []Callable) error {
		w.PutCount(len(list), list == nil)
		for _, c := range list {
			w.PutString(c.File)
			w.PutString(c.Owner)
			w.PutString(c.Name)
			w.PutString(c.Position)
			w.PutString(c.Result)
			w.PutString(c.GraphID)
			if err := w.PutParams(c.Params, nodes); err != nil {
				return err
			}
			w.PutUvarint(c.APIID)
			w.PutBool(c.Builtin)
			w.PutBool(c.Async)
			if err := w.PutMaybeNode(c.ResultType, nodes); err != nil {
				return err
			}
			w.PutString(c.Platform)
		}
		return nil
	})
}

func readCallableMap(r *blobcodec.Reader, nodes *int) (map[string][]Callable, error) {
	return blobcodec.ReadStringValues(r, func() ([]Callable, error) {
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
		list := make([]Callable, n)
		for i := range list {
			c := &list[i]
			if c.File, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.Owner, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.Name, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.Position, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.Result, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.GraphID, err = r.ReadString(); err != nil {
				return nil, err
			}
			if c.Params, err = r.ReadParams(nodes); err != nil {
				return nil, err
			}
			if c.APIID, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if c.Builtin, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if c.Async, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if c.ResultType, err = r.ReadMaybeNode(nodes); err != nil {
				return nil, err
			}
			if c.Platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func putListenerMap(w *blobcodec.Writer, m map[string][]ListenerSignature, nodes *int) error {
	return blobcodec.PutStringValues(w, m, func(list []ListenerSignature) error {
		w.PutCount(len(list), list == nil)
		for _, l := range list {
			w.PutString(l.Module)
			w.PutUvarint(l.ID)
			if err := w.PutParams(l.Params, nodes); err != nil {
				return err
			}
			w.PutString(l.Platform)
		}
		return nil
	})
}

func readListenerMap(r *blobcodec.Reader, nodes *int) (map[string][]ListenerSignature, error) {
	return blobcodec.ReadStringValues(r, func() ([]ListenerSignature, error) {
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
		list := make([]ListenerSignature, n)
		for i := range list {
			l := &list[i]
			if l.Module, err = r.ReadString(); err != nil {
				return nil, err
			}
			if l.ID, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if l.Params, err = r.ReadParams(nodes); err != nil {
				return nil, err
			}
			if l.Platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

func putComponentMirror(w *blobcodec.Writer, m map[string]map[string]BuiltinComponent) error {
	return blobcodec.PutStringValues(w, m, func(inner map[string]BuiltinComponent) error {
		return blobcodec.PutStringValues(w, inner, func(c BuiltinComponent) error {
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

func readComponentMirror(r *blobcodec.Reader) (map[string]map[string]BuiltinComponent, error) {
	return blobcodec.ReadStringValues(r, func() (map[string]BuiltinComponent, error) {
		return blobcodec.ReadStringValues(r, func() (BuiltinComponent, error) {
			var c BuiltinComponent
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

func putPropertyMap(w *blobcodec.Writer, m map[string][]BuiltinProperty) error {
	return blobcodec.PutStringValues(w, m, func(list []BuiltinProperty) error {
		w.PutCount(len(list), list == nil)
		for _, p := range list {
			w.PutString(p.Library)
			w.PutString(p.Component)
			w.PutString(p.Member)
			w.PutString(p.Type)
			w.PutUvarint(p.Owner)
			w.PutUvarint(p.ID)
			w.PutBool(p.ReadOnly)
			w.PutString(p.Platform)
		}
		return nil
	})
}

func readPropertyMap(r *blobcodec.Reader) (map[string][]BuiltinProperty, error) {
	return blobcodec.ReadStringValues(r, func() ([]BuiltinProperty, error) {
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
		list := make([]BuiltinProperty, n)
		for i := range list {
			p := &list[i]
			if p.Library, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.Component, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.Member, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.Type, err = r.ReadString(); err != nil {
				return nil, err
			}
			if p.Owner, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if p.ID, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if p.ReadOnly, err = r.ReadBool(); err != nil {
				return nil, err
			}
			if p.Platform, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}
