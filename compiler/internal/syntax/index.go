package syntax

// Index model produced by the compiler front end (moved from
// internal/compiler in V2-3a, D-047/D-048): declarations, members and
// file indexes are pure data over Node, so every later zone (alloc,
// bind, emit, incremental codecs) depends on this package instead of
// on the pipeline package. JSON tags are the parse-cache/snapshot
// contract and must not change without a cache format bump.
//
// The *Node fields are pre-ID syntax pointers populated by the index
// builders: bind resolves types and defaults through them. They are
// exported because their consumers live in sibling zones; treat them
// as read-only outside the builders.

// Member is one declared member of a type, component, tuple or graph.
type Member struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // func|field|event|enum-member|tuple-field
	SigHash  string `json:"sigHash,omitempty"`
	BodyHash string `json:"bodyHash,omitempty"`
	InitHash string `json:"initHash,omitempty"`
	InitText string `json:"initText,omitempty"`
	TypeText string `json:"typeText,omitempty"`
	TypeNode *Node
	InitNode *Node
	// func/event members only:
	Params     []Param `json:"params,omitempty"`
	Result     string  `json:"result,omitempty"`
	ResultNode *Node
	FuncHeader *Node
	Line       int    `json:"line,omitempty"`
	Col        int    `json:"col,omitempty"`
	Owner      string `json:"owner,omitempty"`
	IsAsync    bool   `json:"isAsync,omitempty"`
	Platform   string
	ReadOnly   bool
}

// Param is one declared function or event parameter.
type Param struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	IsOut       bool   `json:"isOut,omitempty"`
	Line        int    `json:"line,omitempty"`
	Col         int    `json:"col,omitempty"`
	DefaultExpr *Node
	TypeNode    *Node
}

// Decl is one top-level declaration in a source file.
type Decl struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"` // type|enum|tuple|alias|funcpoint|component|graph|func|event
	SigHash        string `json:"sigHash,omitempty"`
	TargetText     string `json:"targetText,omitempty"`
	AliasExpr      *Node
	FunctionHeader *Node
	File           string
	NominalBase    string
	ComponentBases []string
	AcceptedTypes  []string
	NotNull        bool
	IsStatic       bool     `json:"isStatic,omitempty"`
	Platform       string   `json:"platform,omitempty"` // client|server from [platform_*] decorator
	Members        []Member `json:"members,omitempty"`
	Params         []Param  `json:"params,omitempty"`
	ElementType    string   `json:"elementType,omitempty"`
}

// Import is one import declaration of a source file.
type Import struct {
	Alias  string `json:"alias"`
	Target string `json:"target"`
	Ident  string `json:"ident,omitempty"`
}

// FileIndex is the indexed declaration surface of one source file.
type FileIndex struct {
	Path         string   `json:"path"`
	Imports      []Import `json:"imports,omitempty"`
	Decls        []Decl   `json:"decls,omitempty"`
	RefNames     []string `json:"refNames,omitempty"`
	RefChains    []string `json:"refChains,omitempty"`
	ParseErrs    int      `json:"parseErrs"`
	SourceDigest string
	GraphTree    *Node
}
