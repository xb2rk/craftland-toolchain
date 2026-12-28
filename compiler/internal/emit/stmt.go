package emit

import (
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// emitStmts lowers a block's statements to caller messages.
// Statement kinds land incrementally (4.4); kinds without a
// registered shape diagnose instead of silently dropping.
func (b *builder) emitStmts(fc *fnCtx, block *ir.Block) []*wire.Msg {
	if block == nil {
		return nil
	}
	var out []*wire.Msg
	for _, s := range block.Stmts {
		out = append(out, b.emitStmt(fc, s)...)
	}
	return out
}

func (b *builder) emitStmt(fc *fnCtx, s *ir.Stmt) []*wire.Msg {
	if s == nil {
		return nil
	}
	b.unsupported(s.Span, "statement kind %v emit lands in 4.4", s.Kind)
	return nil
}
