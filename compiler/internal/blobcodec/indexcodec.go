package blobcodec

import (
	"errors"

	"craftland/compiler/internal/syntax"
)

func (w *Writer) PutParam(p syntax.Param, nodes *int) error {
	w.PutString(p.Name)
	w.PutString(p.Type)
	w.PutBool(p.IsOut)
	w.PutInt(p.Line)
	w.PutInt(p.Col)
	if err := w.PutMaybeNode(p.DefaultExpr, nodes); err != nil {
		return err
	}
	return w.PutMaybeNode(p.TypeNode, nodes)
}

func (r *Reader) ReadParam(nodes *int) (syntax.Param, error) {
	var p syntax.Param
	var err error
	if p.Name, err = r.ReadString(); err != nil {
		return p, err
	}
	if p.Type, err = r.ReadString(); err != nil {
		return p, err
	}
	if p.IsOut, err = r.ReadBool(); err != nil {
		return p, err
	}
	if p.Line, err = r.ReadInt(); err != nil {
		return p, err
	}
	if p.Col, err = r.ReadInt(); err != nil {
		return p, err
	}
	if p.DefaultExpr, err = r.ReadMaybeNode(nodes); err != nil {
		return p, err
	}
	if p.TypeNode, err = r.ReadMaybeNode(nodes); err != nil {
		return p, err
	}
	return p, nil
}

func (w *Writer) PutParams(ps []syntax.Param, nodes *int) error {
	w.PutCount(len(ps), ps == nil)
	for _, p := range ps {
		if err := w.PutParam(p, nodes); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reader) ReadParams(nodes *int) ([]syntax.Param, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache params invalid")
	}
	out := make([]syntax.Param, n)
	for i := range out {
		if out[i], err = r.ReadParam(nodes); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (w *Writer) PutMember(m syntax.Member, nodes *int) error {
	w.PutString(m.Name)
	w.PutString(m.Kind)
	w.PutString(m.SigHash)
	w.PutString(m.BodyHash)
	w.PutString(m.InitHash)
	w.PutString(m.InitText)
	w.PutString(m.TypeText)
	if err := w.PutMaybeNode(m.TypeNode, nodes); err != nil {
		return err
	}
	if err := w.PutMaybeNode(m.InitNode, nodes); err != nil {
		return err
	}
	if err := w.PutParams(m.Params, nodes); err != nil {
		return err
	}
	w.PutString(m.Result)
	if err := w.PutMaybeNode(m.ResultNode, nodes); err != nil {
		return err
	}
	if err := w.PutMaybeNode(m.FuncHeader, nodes); err != nil {
		return err
	}
	w.PutInt(m.Line)
	w.PutInt(m.Col)
	w.PutString(m.Owner)
	w.PutBool(m.IsAsync)
	w.PutBool(m.ReadOnly)
	w.PutString(m.Platform)
	return nil
}

func (r *Reader) ReadMember(nodes *int) (syntax.Member, error) {
	var m syntax.Member
	var err error
	if m.Name, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.Kind, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.SigHash, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.BodyHash, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.InitHash, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.InitText, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.TypeText, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.TypeNode, err = r.ReadMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.InitNode, err = r.ReadMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.Params, err = r.ReadParams(nodes); err != nil {
		return m, err
	}
	if m.Result, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.ResultNode, err = r.ReadMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.FuncHeader, err = r.ReadMaybeNode(nodes); err != nil {
		return m, err
	}
	if m.Line, err = r.ReadInt(); err != nil {
		return m, err
	}
	if m.Col, err = r.ReadInt(); err != nil {
		return m, err
	}
	if m.Owner, err = r.ReadString(); err != nil {
		return m, err
	}
	if m.IsAsync, err = r.ReadBool(); err != nil {
		return m, err
	}
	if m.ReadOnly, err = r.ReadBool(); err != nil {
		return m, err
	}
	if m.Platform, err = r.ReadString(); err != nil {
		return m, err
	}
	return m, nil
}

func (w *Writer) PutDecl(d syntax.Decl, nodes *int) error {
	w.PutString(d.Name)
	w.PutString(d.Kind)
	w.PutString(d.SigHash)
	w.PutString(d.TargetText)
	if err := w.PutMaybeNode(d.AliasExpr, nodes); err != nil {
		return err
	}
	if err := w.PutMaybeNode(d.FunctionHeader, nodes); err != nil {
		return err
	}
	w.PutString(d.NominalBase)
	w.PutStringSlice(d.ComponentBases)
	w.PutStringSlice(d.AcceptedTypes)
	w.PutBool(d.NotNull)
	w.PutBool(d.IsStatic)
	w.PutString(d.Platform)
	w.PutCount(len(d.Members), d.Members == nil)
	for _, m := range d.Members {
		if err := w.PutMember(m, nodes); err != nil {
			return err
		}
	}
	if err := w.PutParams(d.Params, nodes); err != nil {
		return err
	}
	w.PutString(d.ElementType)
	return nil
}

func (r *Reader) ReadDecl(nodes *int) (syntax.Decl, error) {
	var d syntax.Decl
	var err error
	if d.Name, err = r.ReadString(); err != nil {
		return d, err
	}
	if d.Kind, err = r.ReadString(); err != nil {
		return d, err
	}
	if d.SigHash, err = r.ReadString(); err != nil {
		return d, err
	}
	if d.TargetText, err = r.ReadString(); err != nil {
		return d, err
	}
	if d.AliasExpr, err = r.ReadMaybeNode(nodes); err != nil {
		return d, err
	}
	if d.FunctionHeader, err = r.ReadMaybeNode(nodes); err != nil {
		return d, err
	}
	if d.NominalBase, err = r.ReadString(); err != nil {
		return d, err
	}
	if d.ComponentBases, err = r.ReadStringSlice(); err != nil {
		return d, err
	}
	if d.AcceptedTypes, err = r.ReadStringSlice(); err != nil {
		return d, err
	}
	if d.NotNull, err = r.ReadBool(); err != nil {
		return d, err
	}
	if d.IsStatic, err = r.ReadBool(); err != nil {
		return d, err
	}
	if d.Platform, err = r.ReadString(); err != nil {
		return d, err
	}
	members, isNil, err := r.ReadCount()
	if err != nil {
		return d, err
	}
	if isNil {
		d.Members = nil
	} else {
		if members > len(r.Data)-r.Pos {
			return d, errors.New("cache members invalid")
		}
		d.Members = make([]syntax.Member, members)
		for i := range d.Members {
			if d.Members[i], err = r.ReadMember(nodes); err != nil {
				return d, err
			}
		}
	}
	if d.Params, err = r.ReadParams(nodes); err != nil {
		return d, err
	}
	if d.ElementType, err = r.ReadString(); err != nil {
		return d, err
	}
	return d, nil
}

func (w *Writer) PutDeclarationFiles(files map[string]*syntax.FileIndex, nodes *int) error {
	return PutStringValues(w, files, func(fi *syntax.FileIndex) error { return w.PutFileIndex(fi, nodes) })
}

func (r *Reader) ReadDeclarationFiles(nodes *int) (map[string]*syntax.FileIndex, error) {
	return ReadStringValues(r, func() (*syntax.FileIndex, error) { return r.ReadFileIndex(nodes) })
}

func (w *Writer) PutFileIndex(fi *syntax.FileIndex, nodes *int) error {
	if fi == nil {
		return errors.New("nil file index")
	}
	w.PutString(fi.Path)
	w.PutCount(len(fi.Imports), fi.Imports == nil)
	for _, im := range fi.Imports {
		w.PutString(im.Alias)
		w.PutString(im.Target)
		w.PutString(im.Ident)
	}
	w.PutCount(len(fi.Decls), fi.Decls == nil)
	for _, d := range fi.Decls {
		if err := w.PutDecl(d, nodes); err != nil {
			return err
		}
	}
	w.PutStringSlice(fi.RefNames)
	w.PutStringSlice(fi.RefChains)
	w.PutInt(fi.ParseErrs)
	w.PutString(fi.SourceDigest)
	return nil
}

func (r *Reader) ReadFileIndex(nodes *int) (*syntax.FileIndex, error) {
	fi := &syntax.FileIndex{}
	var err error
	if fi.Path, err = r.ReadString(); err != nil {
		return nil, err
	}
	imports, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if !isNil {
		if imports > len(r.Data)-r.Pos {
			return nil, errors.New("cache imports invalid")
		}
		fi.Imports = make([]syntax.Import, imports)
		for i := range fi.Imports {
			if fi.Imports[i].Alias, err = r.ReadString(); err != nil {
				return nil, err
			}
			if fi.Imports[i].Target, err = r.ReadString(); err != nil {
				return nil, err
			}
			if fi.Imports[i].Ident, err = r.ReadString(); err != nil {
				return nil, err
			}
		}
	}
	decls, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if !isNil {
		if decls > len(r.Data)-r.Pos {
			return nil, errors.New("cache decls invalid")
		}
		fi.Decls = make([]syntax.Decl, decls)
		for i := range fi.Decls {
			if fi.Decls[i], err = r.ReadDecl(nodes); err != nil {
				return nil, err
			}
			fi.Decls[i].File = fi.Path
		}
	}
	if fi.RefNames, err = r.ReadStringSlice(); err != nil {
		return nil, err
	}
	if fi.RefChains, err = r.ReadStringSlice(); err != nil {
		return nil, err
	}
	if fi.ParseErrs, err = r.ReadInt(); err != nil {
		return nil, err
	}
	if fi.SourceDigest, err = r.ReadString(); err != nil {
		return nil, err
	}
	return fi, nil
}
