package gen

// closingBracket mirrors the handwritten FCGParserBase helper in
// the vendor grammar: the eos/statementList semantic predicate is
// true when the next token cannot continue a statement, i.e. it is
// a closing brace or closing paren. JS original:
//
//	closingBracket() {
//	    const la = this._input.LA(1);
//	    return la === FCGParser.R_CURLY || la === FCGParser.R_PAREN;
//	}
func (p *FCGParser) closingBracket() bool {
	la := p.GetInputStream().LA(1)
	return la == FCGParserR_CURLY || la == FCGParserR_PAREN
}
