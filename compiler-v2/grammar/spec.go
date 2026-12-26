// Package grammar owns the single declarative FC grammar specification
// embedded from fc.grammar.json (derived from FCGLexer.g4, FCGParser.g4 and
// fc-format docs/GRAMMAR.md). Lexer and parser engines consume this data; no
// grammar decision is hardcoded into scattered functions.
package grammar

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

//go:embed fc.grammar.json
var specJSON []byte

// PrecedenceLevel is one expression precedence tier in weakest→strongest order.
type PrecedenceLevel struct {
	Level int      `json:"level"`
	Name  string   `json:"name"`
	Ops   []string `json:"ops"`
	Assoc string   `json:"assoc"`
}

type specData struct {
	SchemaVersion int               `json:"schemaVersion"`
	Provenance    map[string]string `json:"provenance"`
	Lexer         struct {
		Modes           []string          `json:"modes"`
		Mode1Tokens     []string          `json:"mode1Tokens"`
		LiteralPatterns map[string]string `json:"literalPatterns"`
		Channel1        []string          `json:"channel1"`
		EOS             []string          `json:"eos"`
		Keywords        []string          `json:"keywords"`
		KeywordText     map[string]string `json:"keywordText"`
		Operators       []string          `json:"operatorsLongestFirst"`
		Punctuators     []string          `json:"punctuators"`
	} `json:"lexer"`
	Precedence []PrecedenceLevel `json:"precedence"`
	TypeWords  struct {
		Reserved    []string `json:"reserved"`
		General     []string `json:"general"`
		VectorWords []string `json:"vectorWords"`
	} `json:"typeWords"`
	AssignOps  []string `json:"assignOps"`
	Decorators struct {
		Custom   []string `json:"custom"`
		WithArgs []string `json:"withArgs"`
	} `json:"decorators"`
	Composites struct {
		InBraceSeparator map[string]string `json:"inBraceSeparator"`
		Typed            []string          `json:"typed"`
	} `json:"composites"`
	Decisions struct {
		Document string `json:"document"`
		Count    int    `json:"count"`
		Range    string `json:"range"`
	} `json:"decisions"`
	Rules []string `json:"rules"`
}

// Spec is the immutable runtime view of the declarative grammar.
type Spec struct {
	data          specData
	keywords      map[string]TokenKind
	mode1         map[TokenKind]bool
	channel1      map[TokenKind]bool
	operators     []TokenPattern // longest-first
	punctuators   []TokenPattern
	literals      []LiteralPattern // .g4 order
	precedence    map[string]int   // operator spelling → level
	precedenceRaw []PrecedenceLevel
	assignOps     map[string]bool
	typeReserved  map[TokenKind]bool
	typeGeneral   map[TokenKind]bool
	vectorWords   map[TokenKind]bool
	rules         map[string]bool
}

// TokenPattern pairs an operator/punctuator spelling with its typed kind.
type TokenPattern struct {
	Kind TokenKind
	Text string
}

// LiteralPattern pairs a compiled .g4 literal regex with its typed kind.
type LiteralPattern struct {
	Kind    TokenKind
	Pattern *regexp.Regexp
}

// Default loads the embedded reviewed grammar spec.
func Default() (*Spec, error) {
	return Parse(specJSON)
}

// Parse compiles a declarative grammar spec and validates its vocabulary.
func Parse(raw []byte) (*Spec, error) {
	var d specData
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("grammar: decode: %w", err)
	}
	if d.SchemaVersion != 1 || len(d.Rules) == 0 || len(d.Precedence) == 0 {
		return nil, fmt.Errorf("grammar: incomplete spec")
	}
	s := &Spec{
		data: d, keywords: map[string]TokenKind{}, mode1: map[TokenKind]bool{},
		channel1: map[TokenKind]bool{}, precedence: map[string]int{},
		assignOps: map[string]bool{}, typeReserved: map[TokenKind]bool{},
		typeGeneral: map[TokenKind]bool{}, vectorWords: map[TokenKind]bool{}, rules: map[string]bool{},
		precedenceRaw: d.Precedence,
	}
	for _, name := range d.TypeWords.Reserved {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown reserved type word %q", name)
		}
		s.typeReserved[k] = true
	}
	for _, name := range d.TypeWords.General {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown general type word %q", name)
		}
		s.typeGeneral[k] = true
	}
	for _, name := range d.TypeWords.VectorWords {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown vector type word %q", name)
		}
		s.vectorWords[k] = true
	}
	for _, name := range d.Lexer.Mode1Tokens {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown MODE1 token %q", name)
		}
		s.mode1[k] = true
	}
	for _, name := range d.Lexer.Channel1 {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown channel1 token %q", name)
		}
		s.channel1[k] = true
	}
	for _, name := range d.Lexer.Keywords {
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown keyword %q", name)
		}
		s.keywords[name] = k
	}
	for rule, text := range d.Lexer.KeywordText {
		k, ok := TokenKindByName(rule)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown keyword rule %q", rule)
		}
		s.keywords[text] = k
	}
	for _, op := range d.Lexer.Operators {
		// Longest-first order from spec; tie broken by earlier .g4 rule.
		k, ok := TokenKindByOperator(op)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown operator %q", op)
		}
		s.operators = append(s.operators, TokenPattern{Kind: k, Text: op})
	}
	for _, p := range d.Lexer.Punctuators {
		k, ok := TokenKindByOperator(p)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown punctuator %q", p)
		}
		s.punctuators = append(s.punctuators, TokenPattern{Kind: k, Text: p})
	}
	// Literal patterns follow FCGLexer.g4 rule order (longest match wins,
	// ties go to earlier rule).
	literalOrder := []string{
		"DECIMAL_LIT", "BINARY_LIT", "OCTAL_LIT", "HEX_LIT", "COLOR_HEX_LIT",
		"FLOAT_LIT", "HEX_FLOAT_LIT", "IMAGINARY_LIT",
		"RUNE_LIT", "RAW_STRING_LIT", "INTERPRETED_STRING_LIT", "IDENTIFIER",
	}
	for _, name := range literalOrder {
		pat, ok := d.Lexer.LiteralPatterns[name]
		if !ok {
			return nil, fmt.Errorf("grammar: missing literal pattern %q", name)
		}
		k, ok := TokenKindByName(name)
		if !ok {
			return nil, fmt.Errorf("grammar: unknown literal kind %q", name)
		}
		re, err := regexp.Compile(`\A(?:` + pat + `)`)
		if err != nil {
			return nil, fmt.Errorf("grammar: bad literal regex %s: %w", name, err)
		}
		s.literals = append(s.literals, LiteralPattern{Kind: k, Pattern: re})
	}
	for _, lvl := range d.Precedence {
		for _, op := range lvl.Ops {
			s.precedence[op] = lvl.Level
		}
	}
	for _, op := range d.AssignOps {
		s.assignOps[op] = true
	}
	for _, r := range d.Rules {
		s.rules[r] = true
	}
	return s, nil
}

func (s *Spec) Mode1(k TokenKind) bool                { return s.mode1[k] }
func (s *Spec) Channel1(k TokenKind) bool             { return s.channel1[k] }
func (s *Spec) Keyword(name string) (TokenKind, bool) { k, ok := s.keywords[name]; return k, ok }
func (s *Spec) Operators() []TokenPattern             { return s.operators }
func (s *Spec) Punctuators() []TokenPattern           { return s.punctuators }
func (s *Spec) Literals() []LiteralPattern            { return s.literals }
func (s *Spec) Precedence() []PrecedenceLevel         { return s.precedenceRaw }
func (s *Spec) PrecedenceOf(op string) (int, bool)    { l, ok := s.precedence[op]; return l, ok }
func (s *Spec) IsAssignOp(op string) bool             { return s.assignOps[op] }
func (s *Spec) IsReservedType(k TokenKind) bool       { return s.typeReserved[k] }
func (s *Spec) IsGeneralType(k TokenKind) bool        { return s.typeGeneral[k] }
func (s *Spec) IsVectorWord(k TokenKind) bool         { return s.vectorWords[k] }
func (s *Spec) HasRule(name string) bool              { return s.rules[name] }
func (s *Spec) RuleCount() int                        { return len(s.rules) }
func (s *Spec) DecisionCount() int                    { return s.data.Decisions.Count }

// SortedKeywords returns keywords in canonical sorted order (for guards/tests).
func (s *Spec) SortedKeywords() []string {
	out := make([]string, 0, len(s.keywords))
	for k := range s.keywords {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TokenKindByOperator maps operator/punctuator spelling to its .g4 token kind.
func TokenKindByOperator(op string) (TokenKind, bool) {
	switch op {
	case "(":
		return TokL_PAREN, true
	case ")":
		return TokR_PAREN, true
	case "{":
		return TokL_CURLY, true
	case "}":
		return TokR_CURLY, true
	case "[":
		return TokL_BRACKET, true
	case "]":
		return TokR_BRACKET, true
	case ",":
		return TokCOMMA, true
	case ";":
		return TokSEMI, true
	case ":":
		return TokCOLON, true
	case ".":
		return TokDOT, true
	case ":=":
		return TokDECLARE_ASSIGN, true
	case "=":
		return TokASSIGN, true
	case "+=":
		return TokPLUS_ASSIGN, true
	case "-=":
		return TokMINUS_ASSIGN, true
	case "*=":
		return TokSTAR_ASSIGN, true
	case "/=":
		return TokDIV_ASSIGN, true
	case "%=":
		return TokMOD_ASSIGN, true
	case "&=":
		return TokAND_ASSIGN, true
	case "^=":
		return TokXOR_ASSIGN, true
	case "|=":
		return TokOR_ASSIGN, true
	case "<<=":
		return TokLSHIFT_ASSIGN, true
	case ">>=":
		return TokRSHIFT_ASSIGN, true
	case "++":
		return TokPLUS_PLUS, true
	case "--":
		return TokMINUS_MINUS, true
	case "#":
		return TokHASHTAG, true
	case "||":
		return TokLOGICAL_OR, true
	case "&&":
		return TokLOGICAL_AND, true
	case "==":
		return TokEQUALS, true
	case "!=":
		return TokNOT_EQUALS, true
	case "<":
		return TokLESS, true
	case "<=":
		return TokLESS_OR_EQUALS, true
	case ">":
		return TokGREATER, true
	case ">=":
		return TokGREATER_OR_EQUALS, true
	case "|":
		return TokOR, true
	case "/":
		return TokDIV, true
	case "%":
		return TokMOD, true
	case "&":
		return TokAND, true
	case "^":
		return TokXOR, true
	case "!":
		return TokEXCLAMATION, true
	case "~":
		return TokBIT_NOT, true
	case "+":
		return TokPLUS, true
	case "-":
		return TokMINUS, true
	case "*":
		return TokSTAR, true
	default:
		return TokUnknown, false
	}
}
