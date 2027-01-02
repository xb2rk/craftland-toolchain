package lexer

// Facts is the lexer's spelling surface exported
// for downstream consumers (the headless editorGen
// generator's grammar-facts.json, and through it the
// formatter's lexicon/TextMate grammar). Categories are
// presentation groupings only; the canonical spellings
// stay in keywordDefs/nonKeywordText.
type Facts struct {
	Control     []string
	Declaration []string
	Operator    []string
	Special     []string
	StorageType []string
	Constant    []string
	Operators   []string
	Punctuation []string
}

// GrammarFacts classifies the keyword/operator spelling
// tables in table order (deterministic).
func GrammarFacts() Facts {
	var f Facts
	for _, d := range keywordDefs {
		switch d.kind {
		case KwIf, KwElse, KwFor, KwIn, KwWhile, KwBreak, KwContinue,
			KwReturn, KwSwitch, KwCase, KwDefault, KwStart, KwWait:
			f.Control = append(f.Control, d.text)
		case KwAs, KwOut, KwTypeof:
			f.Operator = append(f.Operator, d.text)
		case KwThisEntity, KwGlobalEntity:
			f.Special = append(f.Special, d.text)
		case KwObject, KwType, KwBool, KwInt, KwInt64, KwFloat, KwString,
			KwColor, KwVector2, KwVector3, KwQuaternion, KwList, KwMap,
			KwLocString, KwEntity:
			f.StorageType = append(f.StorageType, d.text)
		case KwTrue, KwFalse, KwNil:
			f.Constant = append(f.Constant, d.text)
		default:
			f.Declaration = append(f.Declaration, d.text)
		}
	}
	for k := LParen; k <= Hash; k++ {
		f.Punctuation = append(f.Punctuation, kindText[k])
	}
	for k := Assign; k <= ShrEq; k++ {
		f.Operators = append(f.Operators, kindText[k])
	}
	return f
}
