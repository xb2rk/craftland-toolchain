package compiler

// Binary codecs for the machine-local L1 caches. These formats are private
// to the compiler: every entry carries a format/version tag and a SHA-256
// over its body, and any mismatch is treated as a miss (the corrupt file is
// removed and rebuilt fail-closed).

import (
	"craftland/compiler/internal/syntax"
	"errors"
	"slices"
)

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (w *treeWriter) putBool(v bool) {
	if v {
		w.putUvarint(1)
	} else {
		w.putUvarint(0)
	}
}

func (w *treeWriter) putInt64(v int64) {
	w.putUvarint(uint64(v))
}

func (w *treeWriter) putCount(n int, isNil bool) {
	if isNil {
		w.putUvarint(0)
		return
	}
	w.putUvarint(uint64(n) + 1)
}

func (w *treeWriter) putStringSlice(ss []string) {
	w.putCount(len(ss), ss == nil)
	for _, s := range ss {
		w.putString(s)
	}
}

func (w *treeWriter) putStringMap(m map[string]uint64) error {
	return putStringValues(w, m, func(v uint64) error {
		w.putUvarint(v)
		return nil
	})
}

func putStringValues[V any](w *treeWriter, m map[string]V, putVal func(V) error) error {
	if m == nil {
		w.putUvarint(0)
		return nil
	}
	w.putUvarint(uint64(len(m)) + 1)
	for _, k := range sortedKeys(m) {
		w.putString(k)
		if err := putVal(m[k]); err != nil {
			return err
		}
	}
	return nil
}

func readStringValues[V any](r *treeReader, readVal func() (V, error)) (map[string]V, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[string]V, n)
	for range n {
		key, err := r.readString()
		if err != nil {
			return nil, err
		}
		val, err := readVal()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func sortedUint64Keys[V any](m map[uint64]V) []uint64 {
	keys := make([]uint64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func putUint64Values[V any](w *treeWriter, m map[uint64]V, putVal func(uint64, V) error) error {
	if m == nil {
		w.putUvarint(0)
		return nil
	}
	w.putUvarint(uint64(len(m)) + 1)
	for _, k := range sortedUint64Keys(m) {
		w.putUvarint(k)
		if err := putVal(k, m[k]); err != nil {
			return err
		}
	}
	return nil
}

func readUint64Values[V any](r *treeReader, readVal func() (V, error)) (map[uint64]V, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[uint64]V, n)
	for range n {
		key, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		val, err := readVal()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func (w *treeWriter) putBoolMap(m map[string]bool) error {
	return putStringValues(w, m, func(v bool) error {
		w.putBool(v)
		return nil
	})
}

func (r *treeReader) readBoolMap() (map[string]bool, error) {
	return readStringValues(r, r.readBool)
}

func (w *treeWriter) putStringListMap(m map[string][]string) error {
	return putStringValues(w, m, func(v []string) error {
		w.putStringSlice(v)
		return nil
	})
}

func (r *treeReader) readStringListMap() (map[string][]string, error) {
	return readStringValues(r, r.readStringSlice)
}

func (w *treeWriter) putStringStringMap(m map[string]string) error {
	return putStringValues(w, m, func(v string) error {
		w.putString(v)
		return nil
	})
}

func (r *treeReader) readStringStringMap() (map[string]string, error) {
	return readStringValues(r, r.readString)
}

func (w *treeWriter) putBytes(b []byte) {
	w.putCount(len(b), b == nil)
	w.buf = append(w.buf, b...)
}

func (r *treeReader) readBytes() ([]byte, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache bytes truncated")
	}
	out := make([]byte, n)
	copy(out, r.data[r.pos:r.pos+n])
	r.pos += n
	return out, nil
}

func (w *treeWriter) putMaybeNode(n *syntax.Node, nodes *int) error {
	if n == nil {
		w.putUvarint(0)
		return nil
	}
	w.putUvarint(1)
	return w.putNode(n, 0, nodes)
}

func (r *treeReader) readBool() (bool, error) {
	v, err := r.readUvarint()
	if err != nil {
		return false, err
	}
	switch v {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, errors.New("cache bool invalid")
	}
}

func (r *treeReader) readInt64() (int64, error) {
	v, err := r.readUvarint()
	if err != nil {
		return 0, err
	}
	return int64(v), nil
}

func (r *treeReader) readCount() (int, bool, error) {
	v, err := r.readUvarint()
	if err != nil {
		return 0, false, err
	}
	if v == 0 {
		return 0, true, nil
	}
	n := v - 1
	if n > uint64(maxParseCacheNodes) {
		return 0, false, errors.New("cache slice too large")
	}
	return int(n), false, nil
}

func (r *treeReader) readStringSlice() ([]string, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache string slice invalid")
	}
	out := make([]string, n)
	for i := range out {
		if out[i], err = r.readString(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *treeReader) readStringMap() (map[string]uint64, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[string]uint64, n)
	for range n {
		key, err := r.readString()
		if err != nil {
			return nil, err
		}
		val, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func (r *treeReader) readMaybeNode(nodes *int) (*syntax.Node, error) {
	flag, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	switch flag {
	case 0:
		return nil, nil
	case 1:
		return r.readNode(0, nodes)
	default:
		return nil, errors.New("cache node flag invalid")
	}
}

func (w *treeWriter) putParam(p syntax.Param, nodes *int) error {
	w.putString(p.Name)
	w.putString(p.Type)
	w.putBool(p.IsOut)
	w.putInt(p.Line)
	w.putInt(p.Col)
	if err := w.putMaybeNode(p.DefaultExpr, nodes); err != nil {
		return err
	}
	return w.putMaybeNode(p.TypeNode, nodes)
}

func (r *treeReader) readParam(nodes *int) (syntax.Param, error) {
	var p syntax.Param
	var err error
	if p.Name, err = r.readString(); err != nil {
		return p, err
	}
	if p.Type, err = r.readString(); err != nil {
		return p, err
	}
	if p.IsOut, err = r.readBool(); err != nil {
		return p, err
	}
	if p.Line, err = r.readInt(); err != nil {
		return p, err
	}
	if p.Col, err = r.readInt(); err != nil {
		return p, err
	}
	if p.DefaultExpr, err = r.readMaybeNode(nodes); err != nil {
		return p, err
	}
	if p.TypeNode, err = r.readMaybeNode(nodes); err != nil {
		return p, err
	}
	return p, nil
}

func (w *treeWriter) putParams(ps []syntax.Param, nodes *int) error {
	w.putCount(len(ps), ps == nil)
	for _, p := range ps {
		if err := w.putParam(p, nodes); err != nil {
			return err
		}
	}
	return nil
}

func (r *treeReader) readParams(nodes *int) ([]syntax.Param, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache params invalid")
	}
	out := make([]syntax.Param, n)
	for i := range out {
		if out[i], err = r.readParam(nodes); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (w *treeWriter) putMember(m syntax.Member, nodes *int) error {
	w.putString(m.Name)
	w.putString(m.Kind)
	w.putString(m.SigHash)
	w.putString(m.BodyHash)
	w.putString(m.InitHash)
	w.putString(m.InitText)
	w.putString(m.TypeText)
	if err := w.putMaybeNode(m.TypeNode, nodes); err != nil {
		return err
	}
	if err := w.putMaybeNode(m.InitNode, nodes); err != nil {
		return err
	}
	if err := w.putParams(m.Params, nodes); err != nil {
		return err
	}
	w.putString(m.Result)
	if err := w.putMaybeNode(m.ResultNode, nodes); err != nil {
		return err
	}
	if err := w.putMaybeNode(m.FuncHeader, nodes); err != nil {
		return err
	}
	w.putInt(m.Line)
	w.putInt(m.Col)
	w.putString(m.Owner)
	w.putBool(m.IsAsync)
	w.putBool(m.ReadOnly)
	w.putString(m.Platform)
	return nil
}

func (r *treeReader) readMember(nodes *int) (syntax.Member, error) {
	var m syntax.Member
	var err error
	if m.Name, err = r.readString(); err != nil {
		return m, err
	}
	if m.Kind, err = r.readString(); err != nil {
		return m, err
	}
	if m.SigHash, err = r.readString(); err != nil {
		return m, err
	}
	if m.BodyHash, err = r.readString(); err != nil {
		return m, err
	}
	if m.InitHash, err = r.readString(); err != nil {
		return m, err
	}
	if m.InitText, err = r.readString(); err != nil {
		return m, err
	}
	if m.TypeText, err = r.readString(); err != nil {
		return m, err
	}
	if m.TypeNode, err = r.readMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.InitNode, err = r.readMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.Params, err = r.readParams(nodes); err != nil {
		return m, err
	}
	if m.Result, err = r.readString(); err != nil {
		return m, err
	}
	if m.ResultNode, err = r.readMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.FuncHeader, err = r.readMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.Line, err = r.readInt(); err != nil {
		return m, err
	}
	if m.Col, err = r.readInt(); err != nil {
		return m, err
	}
	if m.Owner, err = r.readString(); err != nil {
		return m, err
	}
	if m.IsAsync, err = r.readBool(); err != nil {
		return m, err
	}
	if m.ReadOnly, err = r.readBool(); err != nil {
		return m, err
	}
	if m.Platform, err = r.readString(); err != nil {
		return m, err
	}
	return m, nil
}

func (w *treeWriter) putDecl(d syntax.Decl, nodes *int) error {
	w.putString(d.Name)
	w.putString(d.Kind)
	w.putString(d.SigHash)
	w.putString(d.TargetText)
	if err := w.putMaybeNode(d.AliasExpr, nodes); err != nil {
		return err
	}
	if err := w.putMaybeNode(d.FunctionHeader, nodes); err != nil {
		return err
	}
	w.putString(d.NominalBase)
	w.putStringSlice(d.ComponentBases)
	w.putStringSlice(d.AcceptedTypes)
	w.putBool(d.NotNull)
	w.putBool(d.IsStatic)
	w.putString(d.Platform)
	w.putCount(len(d.Members), d.Members == nil)
	for _, m := range d.Members {
		if err := w.putMember(m, nodes); err != nil {
			return err
		}
	}
	if err := w.putParams(d.Params, nodes); err != nil {
		return err
	}
	w.putString(d.ElementType)
	return nil
}

func (r *treeReader) readDecl(nodes *int) (syntax.Decl, error) {
	var d syntax.Decl
	var err error
	if d.Name, err = r.readString(); err != nil {
		return d, err
	}
	if d.Kind, err = r.readString(); err != nil {
		return d, err
	}
	if d.SigHash, err = r.readString(); err != nil {
		return d, err
	}
	if d.TargetText, err = r.readString(); err != nil {
		return d, err
	}
	if d.AliasExpr, err = r.readMaybeNode(nodes); err != nil {
		return d, err
	}
	if d.FunctionHeader, err = r.readMaybeNode(nodes); err != nil {
		return d, err
	}
	if d.NominalBase, err = r.readString(); err != nil {
		return d, err
	}
	if d.ComponentBases, err = r.readStringSlice(); err != nil {
		return d, err
	}
	if d.AcceptedTypes, err = r.readStringSlice(); err != nil {
		return d, err
	}
	if d.NotNull, err = r.readBool(); err != nil {
		return d, err
	}
	if d.IsStatic, err = r.readBool(); err != nil {
		return d, err
	}
	if d.Platform, err = r.readString(); err != nil {
		return d, err
	}
	members, isNil, err := r.readCount()
	if err != nil {
		return d, err
	}
	if isNil {
		d.Members = nil
	} else {
		if members > len(r.data)-r.pos {
			return d, errors.New("cache members invalid")
		}
		d.Members = make([]syntax.Member, members)
		for i := range d.Members {
			if d.Members[i], err = r.readMember(nodes); err != nil {
				return d, err
			}
		}
	}
	if d.Params, err = r.readParams(nodes); err != nil {
		return d, err
	}
	if d.ElementType, err = r.readString(); err != nil {
		return d, err
	}
	return d, nil
}

func (w *treeWriter) putDeclarationFiles(files map[string]*syntax.FileIndex, nodes *int) error {
	return putStringValues(w, files, func(fi *syntax.FileIndex) error { return w.putFileIndex(fi, nodes) })
}

func (r *treeReader) readDeclarationFiles(nodes *int) (map[string]*syntax.FileIndex, error) {
	return readStringValues(r, func() (*syntax.FileIndex, error) { return r.readFileIndex(nodes) })
}

func (w *treeWriter) putFileIndex(fi *syntax.FileIndex, nodes *int) error {
	if fi == nil {
		return errors.New("nil file index")
	}
	w.putString(fi.Path)
	w.putCount(len(fi.Imports), fi.Imports == nil)
	for _, im := range fi.Imports {
		w.putString(im.Alias)
		w.putString(im.Target)
		w.putString(im.Ident)
	}
	w.putCount(len(fi.Decls), fi.Decls == nil)
	for _, d := range fi.Decls {
		if err := w.putDecl(d, nodes); err != nil {
			return err
		}
	}
	w.putStringSlice(fi.RefNames)
	w.putStringSlice(fi.RefChains)
	w.putInt(fi.ParseErrs)
	w.putString(fi.SourceDigest)
	return nil
}

func (r *treeReader) readFileIndex(nodes *int) (*syntax.FileIndex, error) {
	fi := &syntax.FileIndex{}
	var err error
	if fi.Path, err = r.readString(); err != nil {
		return nil, err
	}
	imports, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if !isNil {
		if imports > len(r.data)-r.pos {
			return nil, errors.New("cache imports invalid")
		}
		fi.Imports = make([]syntax.Import, imports)
		for i := range fi.Imports {
			if fi.Imports[i].Alias, err = r.readString(); err != nil {
				return nil, err
			}
			if fi.Imports[i].Target, err = r.readString(); err != nil {
				return nil, err
			}
			if fi.Imports[i].Ident, err = r.readString(); err != nil {
				return nil, err
			}
		}
	}
	decls, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if !isNil {
		if decls > len(r.data)-r.pos {
			return nil, errors.New("cache decls invalid")
		}
		fi.Decls = make([]syntax.Decl, decls)
		for i := range fi.Decls {
			if fi.Decls[i], err = r.readDecl(nodes); err != nil {
				return nil, err
			}
			fi.Decls[i].File = fi.Path
		}
	}
	if fi.RefNames, err = r.readStringSlice(); err != nil {
		return nil, err
	}
	if fi.RefChains, err = r.readStringSlice(); err != nil {
		return nil, err
	}
	if fi.ParseErrs, err = r.readInt(); err != nil {
		return nil, err
	}
	if fi.SourceDigest, err = r.readString(); err != nil {
		return nil, err
	}
	return fi, nil
}
