package editorgen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// Options carries the generator inputs: project root (for
// ProjectSettings assets and main.gproj), the builtin ECA
// description (stock resources/ECA/description.ecad; empty
// uses the vendored embedded copy), and the project source
// files (for the FCC custom-type scan).
type Options struct {
	ProjectRoot string
	Description string
	Files       []source.File
	// StockConfig is the stock resources Config directory
	// (csv/sound/WorkshopAudio.csv resolves library sound
	// ids). Empty derives it as the sibling Config dir of
	// the description's ECA dir; unreadable leaves lib
	// sound values deferred (counted in Result.Hits).
	StockConfig string
	// StockLib is the stock StreamingAssets webgl root
	// (its textures/ metas key library textures by
	// fileId). Empty derives it from StockConfig's parent
	// or the default Studio install location.
	StockLib string
}

// Result is the generated editorGen payload: the root
// EditorGenLib.fcc (HeaderFile), the symbol document
// (SymbolJSON, root + per-package FileSpaces), and any
// per-package library files (Files: "<pkg>.fcc" ->
// content, in package load order).
type Result struct {
	HeaderFile string
	SymbolJSON string
	Files      map[string]string
	Hits       map[string]SectionStats
}

// SectionStats counts generated vs deferred content per
// section for the diff harness.
type SectionStats struct {
	Generated int
	Deferred  int
}

// ---------- settings entries (ordered) ----------

type propEntry struct {
	propID     int64
	hasPropID  bool
	name       string
	label      string
	typ        string
	observable bool
}

type compEntry struct {
	key       string
	label     string
	bases     []string
	typeID    int64
	hasID     bool
	partial   bool
	moduleLib string
	props     []propEntry
}

type enumMemberEntry struct {
	key   string
	label string
	value any
	typ   string
}

type enumEntry struct {
	key       string
	label     string
	typ       string
	moduleLib string
	typeID    int64
	hasID     bool
	info      []enumMemberEntry
}

type eventProp struct {
	name string
	typ  string
	key  int64
}

type eventEntry struct {
	key        string
	name       string
	entityType string
	typeID     int64
	hasID      bool
	moduleLib  string
	props      []eventProp
	apiTarget  string
	hasTarget  bool
}

type tupleFieldEntry struct {
	label string
	name  string
	typ   string
	index int64
}

type tupleEntry struct {
	key        string
	label      string
	moduleLib  string
	assignedID int64
	info       []tupleFieldEntry
}

type aliasEntry struct {
	key       string
	label     string
	define    string
	moduleLib string
}

// ---------- generator state ----------

type orderedStrings struct {
	seen map[string]bool
	list []string
}

func (o *orderedStrings) add(s string) {
	if o.seen == nil {
		o.seen = map[string]bool{}
	}
	if !o.seen[s] {
		o.seen[s] = true
		o.list = append(o.list, s)
	}
}

func (o *orderedStrings) delete(s string) {
	if o == nil || o.seen == nil || !o.seen[s] {
		return
	}
	delete(o.seen, s)
	for i, v := range o.list {
		if v == s {
			o.list = append(o.list[:i], o.list[i+1:]...)
			break
		}
	}
}

type orderedAliasMap struct {
	seen map[string]bool
	keys []string
	vals map[string]string
}

func (o *orderedAliasMap) set(k, v string) {
	if o.seen == nil {
		o.seen = map[string]bool{}
		o.vals = map[string]string{}
	}
	if !o.seen[k] {
		o.seen[k] = true
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

type generator struct {
	desc        *Description
	customTypes map[string]*DescType
	labels      *labels
	hasLabels   bool

	fccComponents map[string]bool
	fccTuples     map[string]bool
	// fccCustomTypes is the registrar name set used by
	// type translation (IsFccCustomType).
	fccCustomTypes map[string]bool

	editorAliases map[string]aliasEntry
	editorTuples  map[string]tupleEntry

	aliasMap      orderedAliasMap
	usedModules   orderedStrings
	translateMemo map[string]fcTypeResult
	usedIDs       map[int64]bool
	specialIDs    map[string]int64
	hasSpecial    map[string]bool

	compEntries  []compEntry
	enumEntries  []enumEntry
	eventEntries []eventEntry
	tupleEntries []tupleEntry
	aliasOrder   []string

	// module is "" for the root file or the package name
	// for per-package files (stock Generate(e)).
	module   string
	loc      map[string]string
	specials *specialsData
	res      *resourceGen
	// pkgDesc is the package additional description
	// (Cache/<pkg>/description.ecad), nil for the root
	// module or when the package ships none.
	pkgDesc *Description
	// namedCursor is the probing cursor for named-type
	// IDs (specials/ACState) after resolveIDs.
	namedCursor int64

	stats map[string]*SectionStats
}

func (g *generator) inModule(mod string) bool { return mod == g.module }

func (g *generator) useModule(lib string) {
	if lib != "" {
		g.usedModules.add(lib)
	}
}

func (g *generator) stat(section string, generated bool) {
	if g.stats == nil {
		g.stats = map[string]*SectionStats{}
	}
	s := g.stats[section]
	if s == nil {
		s = &SectionStats{}
		g.stats[section] = s
	}
	if generated {
		s.Generated++
	} else {
		s.Deferred++
	}
}

// Generate runs the generator over a project: the root
// file (custom enums/components/events/tuples from
// settings, EDITOR_GEN_ aliases, ECAD declare graphs,
// resource registration Res/ERes*, special enum sections)
// plus one file per library package (module-filtered
// custom sections, package ECAD graphs, same specials).
// Deferred (counted, not generated): package description
// sections from Cache/<pkg>/description.ecad (stock
// GenerateFromECAD; absent from the .library zips).
func Generate(opts Options) (*Result, error) {
	// Explicit description path wins; otherwise the
	// vendored embedded stock description (assets/).
	var desc *Description
	var err error
	if opts.Description != "" {
		desc, err = parseDescriptionFile(opts.Description)
	} else {
		desc, err = embeddedDescription()
	}
	if err != nil {
		return nil, fmt.Errorf("editorgen: description: %w", err)
	}
	loc := resolveLocMaps(opts)
	nsName, nsInt := projectNamespace(opts.ProjectRoot)

	type moduleInput struct {
		name  string
		ecads []ecadFile
	}
	modules := []moduleInput{{"", enumerateECAD(opts.ProjectRoot, nsName)}}
	for _, p := range enumeratePackages(opts) {
		modules = append(modules, moduleInput{p.name, p.ecads})
	}

	merged := map[string]*SectionStats{}
	mergeStats := func(src map[string]*SectionStats) {
		for k, v := range src {
			dst := merged[k]
			if dst == nil {
				dst = &SectionStats{}
				merged[k] = dst
			}
			dst.Generated += v.Generated
			dst.Deferred += v.Deferred
		}
	}

	var rootHeader string
	var uidSeed int64
	pkgFiles := map[string]string{}
	var spaces []fileSpace
	for _, m := range modules {
		g, err := newGenerator(desc, opts, loc, m.name, nsName)
		if err != nil {
			return nil, err
		}
		out := g.generateModule(m.ecads)
		mergeStats(g.stats)
		if m.name == "" {
			rootHeader = out.header
			uidSeed = g.uidSeed()
		} else {
			pkgFiles[m.name+".fcc"] = out.header
		}
		spaces = append(spaces, out.space)
	}

	symbolJSON, err := buildSymbolDoc(nsName, nsInt, uidSeed, spaces)
	if err != nil {
		return nil, err
	}
	hits := make(map[string]SectionStats, len(merged))
	for k, v := range merged {
		hits[k] = *v
	}
	return &Result{
		HeaderFile: rootHeader,
		SymbolJSON: symbolJSON,
		Files:      pkgFiles,
		Hits:       hits,
	}, nil
}

func newGenerator(desc *Description, opts Options, loc map[string]string, module, nsName string) (*generator, error) {
	g := &generator{
		desc:           desc,
		module:         module,
		loc:            loc,
		customTypes:    map[string]*DescType{},
		fccComponents:  map[string]bool{},
		fccTuples:      map[string]bool{},
		fccCustomTypes: map[string]bool{},
		editorAliases:  map[string]aliasEntry{},
		editorTuples:   map[string]tupleEntry{},
		translateMemo:  map[string]fcTypeResult{},
		stats:          map[string]*SectionStats{},
	}
	if err := g.loadSettings(opts.ProjectRoot); err != nil {
		return nil, err
	}
	g.scanFccCustom(opts.Files)
	g.specials = loadSpecials(opts.ProjectRoot)
	g.resolveIDs(opts.ProjectRoot)
	g.registerCustomTypes()
	g.res = newResourceGen(g, opts, nsName)
	g.loadPkgDesc(opts.ProjectRoot)
	return g, nil
}

type fileSpace struct {
	path   string
	symbol *assetObj
}

type moduleOutcome struct {
	header string
	space  fileSpace
}

// generateModule mirrors one stock jG.Generate(e) pass:
// section order and side effects (usedModules/aliasMap)
// follow the stock call sequence. Root ("") additionally
// appends resource enums/graph; packages get the TODO
// enum placeholder instead.
func (g *generator) generateModule(ecads []ecadFile) moduleOutcome {
	isRoot := g.module == ""
	g.collectAliases()
	g.collectTuples()
	customAlias := g.generateCustomAlias()
	tupleContent := g.generateTuples()
	componentContent := g.generateComponents()
	enumContent := g.generateEnums()
	if isRoot {
		enumContent += g.res.libEnumCode()
	} else {
		enumContent += "\n//TODO: export resources enum in package\n"
	}
	graphContent := g.generateGraphs(ecads)
	if isRoot {
		graphContent += g.res.libGraphCode()
	}
	eventContent := g.generateEvents()
	aliasContent := g.generateAliasSection()
	moneyContent := g.moneyTypeSection()
	shopContent := g.customShopSection()
	tagContent := g.tagSection()
	phaseContent := g.phaseSection()
	acContent := g.acStateSection()
	ecadEvents, ecadComponents := g.generateFromECAD()
	eventContent += ecadEvents
	componentContent += ecadComponents
	physContent := g.physicalSection()
	visContent := g.visibilitySection()
	dataContent := g.dataTableSection()
	importContent := g.generateImports()

	header := strings.Join([]string{
		importContent, customAlias, aliasContent, tupleContent,
		componentContent, enumContent, eventContent, graphContent,
		moneyContent, shopContent, tagContent, phaseContent,
		acContent, physContent, visContent, dataContent,
	}, "\n")

	graphs := g.graphSymbols(ecads)
	enums := g.enumSymbols()
	if isRoot {
		resGraph, resEnums := g.res.symbolEntries()
		if resGraph != nil {
			graphs = append(graphs, resGraph)
		}
		enums = append(enums, resEnums...)
	}
	enums = append(enums, g.specialEnumSymbols()...)
	comps := g.componentSymbols()
	evs := g.eventSymbols()
	tups := g.tupleSymbols()
	g.appendECADSymbols(&evs, &enums, &tups, &comps)

	path := "EditorGenLib.fcc"
	if !isRoot {
		path = g.module + ".fcc"
	}
	return moduleOutcome{
		header: header,
		space: fileSpace{
			path:   path,
			symbol: symbolObject(comps, evs, graphs, enums, tups),
		},
	}
}

func projectNamespace(projectRoot string) (string, int64) {
	doc, err := loadAssetFile(filepath.Join(projectRoot, "main.gproj"))
	if err != nil {
		return "", 0
	}
	name := doc.str("nsId")
	var id int64
	if v, ok := doc.num("nsIntId"); ok {
		id = v
	}
	return name, id
}

// ---------- settings loading ----------

func (g *generator) loadSettings(projectRoot string) error {
	psDir := filepath.Join(projectRoot, "ProjectSettings")
	typeDoc, err := loadAssetFile(filepath.Join(psDir, "ECATypeSetting.asset"))
	if err != nil {
		return err
	}
	td := typeDoc.obj("TypeDefines")
	for _, e := range td.entries() {
		ent, _ := e[1].(*assetObj)
		if ent == nil {
			continue
		}
		c := compEntry{key: e[0].(string), label: ent.str("label"), moduleLib: ent.str("ModuleLib"), partial: ent.str("IsPartial") == "true" || entBool(ent, "IsPartial")}
		for _, b := range ent.arr("bases") {
			if s, ok := b.(string); ok {
				c.bases = append(c.bases, s)
			}
		}
		if n, ok := ent.num("typeID"); ok {
			c.typeID, c.hasID = n, true
		}
		for _, pv := range ent.arr("PropDefines") {
			po, ok := pv.(*assetObj)
			if !ok {
				continue
			}
			pr := propEntry{name: po.str("name"), label: po.str("label"), typ: po.str("type"), observable: entBool(po, "observable")}
			if n, ok := po.num("propID"); ok {
				pr.propID, pr.hasPropID = n, true
			}
			c.props = append(c.props, pr)
		}
		g.compEntries = append(g.compEntries, c)
	}

	enumDoc, err := loadAssetFile(filepath.Join(psDir, "ECAEnumSetting.asset"))
	if err != nil {
		return err
	}
	ed := enumDoc.obj("enumDefines")
	for _, e := range ed.entries() {
		ent, _ := e[1].(*assetObj)
		if ent == nil {
			continue
		}
		en := enumEntry{key: e[0].(string), label: ent.str("label"), typ: ent.str("type"), moduleLib: ent.str("ModuleLib")}
		if n, ok := ent.num("typeID"); ok {
			en.typeID, en.hasID = n, true
		}
		for _, iv := range ent.arr("info") {
			io, ok := iv.(*assetObj)
			if !ok {
				continue
			}
			m := enumMemberEntry{label: io.str("label"), key: io.str("key"), typ: io.str("type")}
			if v, ok := io.get("value"); ok {
				m.value = v
			}
			en.info = append(en.info, m)
		}
		g.enumEntries = append(g.enumEntries, en)
	}

	eventDoc, err := loadAssetFile(filepath.Join(psDir, "ECAEventSetting.asset"))
	if err != nil {
		return err
	}
	evd := eventDoc.obj("customEventDefines")
	for _, e := range evd.entries() {
		ent, _ := e[1].(*assetObj)
		if ent == nil {
			continue
		}
		ev := eventEntry{key: e[0].(string), name: ent.str("name"), entityType: ent.str("enitityType"), moduleLib: ent.str("ModuleLib")}
		if n, ok := ent.num("typeID"); ok {
			ev.typeID, ev.hasID = n, true
		}
		if v, ok := ent.get("apiTargetV2"); ok {
			if s, ok := v.(string); ok {
				ev.apiTarget, ev.hasTarget = s, true
			}
		}
		for _, pv := range ent.arr("props") {
			po, ok := pv.(*assetObj)
			if !ok {
				continue
			}
			pr := eventProp{name: po.str("name"), typ: po.str("value")}
			if n, ok := po.num("key"); ok {
				pr.key = n
			}
			ev.props = append(ev.props, pr)
		}
		g.eventEntries = append(g.eventEntries, ev)
	}

	tupleDoc, err := loadAssetFile(filepath.Join(psDir, "ECATupleSetting.asset"))
	if err != nil {
		return err
	}
	tupd := tupleDoc.obj("tupleDefines")
	for _, e := range tupd.entries() {
		ent, _ := e[1].(*assetObj)
		if ent == nil {
			continue
		}
		tu := tupleEntry{key: e[0].(string), label: ent.str("label"), moduleLib: ent.str("ModuleLib")}
		for _, iv := range ent.arr("info") {
			io, ok := iv.(*assetObj)
			if !ok {
				continue
			}
			tf := tupleFieldEntry{label: io.str("label"), name: io.str("name"), typ: io.str("type")}
			if n, ok := io.num("index"); ok {
				tf.index = n
			}
			tu.info = append(tu.info, tf)
		}
		g.tupleEntries = append(g.tupleEntries, tu)
	}

	aliasDoc, err := loadAssetFile(filepath.Join(psDir, "ECAAliasSetting.asset"))
	if err != nil {
		return err
	}
	ald := aliasDoc.obj("aliasDefines")
	for _, e := range ald.entries() {
		ent, _ := e[1].(*assetObj)
		if ent == nil {
			continue
		}
		g.editorAliases[e[0].(string)] = aliasEntry{
			key: e[0].(string), label: ent.str("label"),
			define: ent.str("define"), moduleLib: ent.str("ModuleLib"),
		}
		g.aliasOrder = append(g.aliasOrder, e[0].(string))
	}

	labPath := filepath.Join(psDir, "EditorGenSymbolSetting.asset")
	if _, err := os.Stat(labPath); err == nil {
		loaded, err := loadLabels(labPath)
		if err != nil {
			return err
		}
		g.labels = loaded
		g.hasLabels = true
	}
	return nil
}

func entBool(o *assetObj, key string) bool {
	v, ok := o.get(key)
	if !ok {
		return false
	}
	b, _ := v.(bool)
	return b
}

// scanFccCustom collects component/tuple names declared in
// project .fcc files (stock's FCCCustomRegistrar skip sets).
func (g *generator) scanFccCustom(files []source.File) {
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".fcc") {
			continue
		}
		bag := &contract.Bag{}
		parsed := parser.ParseFile(f, bag)
		for _, d := range parsed.HeaderDecls {
			switch n := d.(type) {
			case *ast.ComponentDecl:
				g.fccComponents[n.Name.Type.Name] = true
				g.fccCustomTypes[n.Name.Type.Name] = true
			case *ast.TupleDecl:
				g.fccTuples[n.Name.Type.Name] = true
				g.fccCustomTypes[n.Name.Type.Name] = true
			case *ast.EnumDecl:
				g.fccCustomTypes[n.Name.Type.Name] = true
			case *ast.AliasDecl:
				g.fccCustomTypes[n.Name] = true
			case *ast.DefineTypeDecl:
				g.fccCustomTypes[n.Name.Name] = true
			}
		}
	}
}

// resolveIDs replays stock's FixScriptTypeIds allocation:
// first pass marks every persisted ID (description ids,
// then settings type/props ids in components → enums →
// events order), resetting colliding/missing ones to zero;
// second pass assigns fresh ids from a monotonic cursor
// (starting at 100001, skipping used): settings entries
// still missing ids (components → enums → events), then
// tuples (no persisted ids), then the named special enums
// under their presence conditions. Verified against
// snapshot tuple/special/event ids on all 7 projects.
func (g *generator) resolveIDs(projectRoot string) {
	used := map[int64]bool{}
	// ECustomShop's named id is pre-registered at the ID
	// floor during description init, before settings
	// fixes: persisted ids equal to it reset + reassign
	// (plantsvspet prop at the floor -> 100009).
	used[int64(dialect.IDFloor)] = true
	for _, t := range g.desc.Types {
		if t.HasInt && t.IntValue > 0 {
			used[t.IntValue] = true
		}
	}
	for _, t := range g.desc.Events {
		if t.HasInt && t.IntValue > 0 {
			used[t.IntValue] = true
		}
	}
	// Stock FixScriptTypeIds only resets ids inside the
	// allocatable range (floor itself included: it
	// collides with ECustomShop's pre-registered named
	// id) that collide; builtin small ids
	// (Component=164, Player=14, ...) always keep.
	mark := func(id int64) bool {
		if !dialect.ID(id).IsFloor() && !dialect.ID(id).IsAllocated() {
			return true
		}
		if used[id] {
			return false
		}
		used[id] = true
		return true
	}
	// First pass: components (type then props per entry).
	for i := range g.compEntries {
		c := &g.compEntries[i]
		if c.hasID && !mark(c.typeID) {
			c.hasID = false
		}
		for j := range c.props {
			p := &c.props[j]
			if p.hasPropID && !mark(p.propID) {
				p.hasPropID = false
			}
		}
	}
	// Deleted props still occupy their ids (stock marks
	// them in the same first pass).
	if doc, err := loadAssetFile(filepath.Join(projectRoot, "ProjectSettings", "ECATypeSetting.asset")); err == nil {
		if del := doc.obj("DeletedPropDefines"); del != nil {
			for _, e := range del.entries() {
				if arr, ok := e[1].([]any); ok {
					for _, pv := range arr {
						if po, ok := pv.(*assetObj); ok {
							if n, ok2 := po.num("propID"); ok2 && n > 0 {
								used[n] = true
							}
						}
					}
				}
			}
		}
	}
	for i := range g.enumEntries {
		e := &g.enumEntries[i]
		if e.hasID && !mark(e.typeID) {
			e.hasID = false
		}
	}
	for i := range g.eventEntries {
		ev := &g.eventEntries[i]
		if ev.hasID && !mark(ev.typeID) {
			ev.hasID = false
		}
	}
	cursor := int64(dialect.IDFloor) + 1
	nextID := func() int64 {
		for used[cursor] {
			cursor++
		}
		id := cursor
		used[id] = true
		cursor++
		return id
	}
	for i := range g.compEntries {
		c := &g.compEntries[i]
		if !c.hasID || c.typeID == 0 {
			c.typeID, c.hasID = nextID(), true
		}
		for j := range c.props {
			p := &c.props[j]
			if !p.hasPropID || p.propID == 0 {
				p.propID, p.hasPropID = nextID(), true
			}
		}
	}
	for i := range g.enumEntries {
		e := &g.enumEntries[i]
		if !e.hasID || e.typeID == 0 {
			e.typeID, e.hasID = nextID(), true
		}
	}
	for i := range g.eventEntries {
		ev := &g.eventEntries[i]
		if !ev.hasID || ev.typeID == 0 {
			ev.typeID, ev.hasID = nextID(), true
		}
	}
	// Tuples (no persisted ids), then the named special
	// enums under their symbol-presence conditions
	// (EPhase always; ETag/EPhysicalLayer/EVisibilityLayer/
	// EDataTable only when their content is non-empty),
	// matching stock's conditional GetNamedTypeID probing
	// at symbol generation. Verified against snapshot
	// tuple/special/event ids on all 7 sampled projects.
	for i := range g.tupleEntries {
		g.tupleEntries[i].assignedID = nextID()
	}
	g.hasSpecial = map[string]bool{}
	g.specialIDs = map[string]int64{}
	probe := func(name string) {
		g.hasSpecial[name] = true
		g.specialIDs[name] = nextID()
	}
	probe("EPhase")
	if sd := g.specials; sd != nil {
		if len(sd.tags) > 0 {
			probe("ETag")
		}
		if sd.physEnable && len(sd.filteredPhys()) > 0 {
			probe("EPhysicalLayer")
		}
		if len(sd.filteredVis()) > 0 {
			probe("EVisibilityLayer")
		}
		if len(sd.sheets) > 0 {
			probe("EDataTable")
		}
	}
	g.usedIDs = used
	g.namedCursor = cursor
}

// registerCustomTypes synthesizes description entries for
// settings types (stock registers them into the description
// file at editor load).
func (g *generator) registerCustomTypes() {
	for _, c := range g.compEntries {
		items := make([]DescItem, 0, len(c.props))
		for _, p := range c.props {
			items = append(items, DescItem{Name: p.name, Type: p.typ, ScriptName: sanitize(p.label)})
		}
		g.customTypes[c.key] = &DescType{
			Name: c.key, Kind: "type", BasesRaw: strings.Join(c.bases, "&"),
			IntValue: c.typeID, HasInt: c.hasID, ModuleLib: c.moduleLib,
			ScriptName: sanitize(c.label), Items: items, Custom: true,
		}
	}
	for _, e := range g.enumEntries {
		items := make([]DescItem, 0, len(e.info))
		for _, m := range e.info {
			items = append(items, DescItem{Name: m.key, ScriptName: sanitize(m.label)})
		}
		g.customTypes[e.key] = &DescType{
			Name: e.key, Kind: "enum", BasesRaw: e.typ,
			IntValue: e.typeID, HasInt: e.hasID,
			ScriptName: sanitize(e.label), ModuleLib: e.moduleLib,
			Items: items, Custom: true,
		}
	}
	for _, t := range g.tupleEntries {
		items := make([]DescItem, 0, len(t.info))
		for _, m := range t.info {
			items = append(items, DescItem{Name: m.name, Type: m.typ, ScriptName: sanitize(m.label)})
		}
		g.customTypes[t.key] = &DescType{
			Name: t.key, Kind: "tuple", BasesRaw: "Tuple",
			IntValue: t.assignedID, HasInt: t.assignedID > 0,
			ScriptName: sanitize(t.label), Items: items, Custom: true,
		}
	}
	for _, k := range keysOf(g.editorAliases) {
		al := g.editorAliases[k]
		g.customTypes[k] = &DescType{
			Name: k, Kind: "alias", BasesRaw: al.define,
			ScriptName: sanitize(al.label), ModuleLib: al.moduleLib, Custom: true,
		}
	}
}

func keysOf(m map[string]aliasEntry) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (g *generator) collectAliases() {}

func (g *generator) collectTuples() {
	for _, t := range g.tupleEntries {
		g.editorTuples[t.key] = tupleEntry{key: t.key, label: t.label}
	}
}

// ---------- sections ----------

func fcEnumValue(member enumMemberEntry, enumType string) string {
	t := enumType
	if t == "" {
		t = member.typ
	}
	v := member.value
	unwrapped := func() any {
		if o, ok := v.(*assetObj); ok {
			if inner, ok2 := o.get("value"); ok2 {
				return inner
			}
		}
		return v
	}
	switch t {
	case "Int", "Int64", "Float", "Bool":
		if b, ok := v.(bool); ok {
			if b {
				return "true"
			}
			return "false"
		}
		return numVal(v)
	case "String":
		s, _ := v.(string)
		r := strings.NewReplacer(`"`, `\"`, `'`, `\'`, `\`, `\\`, "\n", `\n`, "\r", `\r`)
		return "\"" + r.Replace(s) + "\""
	case "Vector3":
		obj, _ := unwrapped().(*assetObj)
		x, y, z := "0", "0", "0"
		if obj != nil {
			if vv, ok := obj.get("x"); ok {
				x = numVal(vv)
			}
			if vv, ok := obj.get("y"); ok {
				y = numVal(vv)
			}
			if vv, ok := obj.get("z"); ok {
				z = numVal(vv)
			}
		}
		return "Vector3{" + x + ", " + y + ", " + z + "}"
	case "Color":
		obj, _ := unwrapped().(*assetObj)
		part := func(k string) int64 {
			if obj != nil {
				if vv, ok := obj.num(k); ok {
					return vv
				}
			}
			return 0
		}
		// Alpha is a 0..1 float in settings; stock scales
		// it to a byte (1 -> FF).
		alpha := part("a")
		if obj != nil {
			if vv, ok := obj.get("a"); ok {
				if n, ok2 := vv.(json.Number); ok2 {
					if f, err := n.Float64(); err == nil && f <= 1 {
						alpha = int64(f*255 + 0.5)
					}
				}
			}
		}
		return fmt.Sprintf("#%02X%02X%02X%02X", part("r"), part("g"), part("b"), alpha)
	}
	if o, ok := v.(*assetObj); ok {
		if tv, ok2 := o.get("type"); ok2 {
			if ts, ok3 := tv.(string); ok3 {
				return fcEnumValue(enumMemberEntry{value: o}, ts)
			}
		}
	}
	return ""
}

func (g *generator) generateEnums() string {
	var b strings.Builder
	for _, e := range g.enumEntries {
		if !g.inModule(e.moduleLib) {
			continue
		}
		reg := e.key
		if e.moduleLib != "" {
			reg = e.moduleLib + "00" + e.key
		}
		name := g.scriptName(reg, "enum", "", e.label)
		b.WriteString("// " + e.label + ", type: " + e.typ + "\n")
		b.WriteString("enum " + name + " {\n")
		for _, m := range e.info {
			mname := g.scriptName(m.key, "enumMember", reg, m.label)
			b.WriteString("    // " + m.label + "\n")
			b.WriteString("    " + mname + " = " + fcEnumValue(m, e.typ) + "\n\n")
		}
		b.WriteString("}\n\n")
		g.stat("enum", true)
	}
	return b.String()
}

func (g *generator) generateComponents() string {
	var b strings.Builder
	for _, c := range g.compEntries {
		if !g.inModule(c.moduleLib) {
			continue
		}
		// Stock writes the label comment unconditionally,
		// including for entries skipped below (partial
		// with no props, FCC-registered).
		b.WriteString("// " + c.label + "\n")
		if g.fccComponents[c.key] && !c.partial {
			continue
		}
		// Lookup in the merged model mirrors stock's
		// GetVarType gate + registrar skip on the
		// description name.
		lt := g.lookupType(c.key)
		if lt == nil {
			continue
		}
		if !c.partial && len(c.props) == 0 && g.fccComponents[lt.ScriptName] {
			continue
		}
		if c.partial && len(c.props) > 0 {
			if lt.ModuleLib != "" {
				g.useModule(lt.ModuleLib)
			}
			// Stock partial branch prints the description
			// ScriptName verbatim (no GetScriptName).
			name := lt.ScriptName
			if name == "" {
				name = g.scriptName(c.key, "component", "", c.label)
			}
			b.WriteString("partial component " + name + " {\n")
			g.writeProps(&b, c)
			b.WriteString("}\n\n")
			g.stat("component", true)
			continue
		}
		if c.partial {
			continue
		}
		name := g.scriptName(c.key, "component", "", c.label)
		var bases []string
		for _, base := range c.bases {
			bt := g.lookupType(base)
			if bt != nil {
				g.useModule(bt.ModuleLib)
			}
			if base == "Component" {
				continue
			}
			bases = append(bases, g.scriptName(base, "component", "", ""))
		}
		if len(bases) > 0 {
			b.WriteString("[combine " + strings.Join(bases, ", ") + "]\n")
		}
		b.WriteString("component " + name + " {\n")
		g.writeProps(&b, c)
		b.WriteString("}\n\n")
		g.stat("component", true)
	}
	return b.String()
}

func (g *generator) writeProps(b *strings.Builder, c compEntry) {
	// Stock lib generation renders every PropDefine; only
	// the symbol file filters on propID > 0.
	for _, p := range c.props {
		name := g.scriptName(p.name, "prop", c.key, p.label)
		if name == "" {
			name = p.name
		}
		b.WriteString("    // " + p.label + "\n")
		if p.observable {
			b.WriteString("    [observable]\n")
		}
		b.WriteString("    " + name + " " + g.translateAlias(p.typ) + "\n\n")
	}
}

func platformDecorator(target string) string {
	switch target {
	case "client":
		return "[platform_client]\n"
	case "server":
		return "[platform_server]\n"
	case "both":
		return "[platform_client]\n[platform_server]\n"
	}
	return ""
}

func (g *generator) generateEvents() string {
	var b strings.Builder
	for _, ev := range g.eventEntries {
		if !g.inModule(ev.moduleLib) {
			continue
		}
		// Params comment uses description ScriptNames.
		commentParams := make([]string, 0, len(ev.props))
		for _, p := range ev.props {
			commentParams = append(commentParams, p.name+" "+p.typ)
		}
		b.WriteString("// " + ev.name + "(" + strings.Join(commentParams, ", ") + ")\n")
		if !ev.hasTarget {
			b.WriteString("[platform_server]\n")
		}
		b.WriteString(platformDecorator(ev.apiTarget))
		reg := ev.key
		name := g.scriptName(reg, "event", "", ev.name)
		// Params: dedup names, sanitize, translate types.
		seen := map[string]bool{}
		params := make([]string, 0, len(ev.props))
		for _, p := range ev.props {
			pn := sanitize(p.name)
			if isFCKeyword(pn) {
				pn = "__" + pn + "__"
			}
			for seen[pn] {
				pn += "_"
			}
			seen[pn] = true
			params = append(params, " "+pn+" "+g.translateAlias(p.typ))
		}
		b.WriteString("event " + name + "(" + strings.Join(params, ", ") + ")\n\n")
		g.stat("event", true)
	}
	return b.String()
}

func (g *generator) generateTuples() string {
	var b strings.Builder
	for _, t := range g.tupleEntries {
		if !g.inModule(t.moduleLib) {
			continue
		}
		if g.fccTuples[t.key] {
			continue
		}
		lt := g.lookupType(t.key)
		if lt == nil {
			continue
		}
		name := g.scriptName(t.key, "tuple", "", t.label)
		b.WriteString("// " + t.label + "\n")
		b.WriteString("tuple " + name + " {\n")
		fields := append([]tupleFieldEntry(nil), t.info...)
		sort.SliceStable(fields, func(i, j int) bool { return fields[i].index < fields[j].index })
		seen := map[string]bool{}
		for _, f := range fields {
			fn := g.scriptName(f.name, "tupleMember", t.key, f.label)
			if fn == "" {
				fn = sanitize(f.label)
			}
			if isFCKeyword(fn) {
				fn = "__" + fn + "__"
			}
			for seen[fn] {
				fn += "_"
			}
			seen[fn] = true
			_ = lt
			typ := "object"
			if f.typ != "" && f.typ != "any" {
				typ = g.translateAlias(f.typ)
			}
			b.WriteString("    // " + f.label + "\n")
			b.WriteString("    " + fn + " " + typ + "\n\n")
		}
		b.WriteString("}\n\n")
		g.stat("tuple", true)
	}
	return b.String()
}

// isFCKeyword reports stock's builtin keyword set
// (module 40607 export A, verbatim): names in this set get
// underscore-wrapped in generated signatures.
// wrapNamesList is the stock keyword wrap-set (module
// 40607 export A, verbatim order): generated names in
// this set get underscore-wrapped. Single list owner —
// isFCKeyword and the grammar-facts export both read it.
var wrapNamesList = []string{
	"define", "alias", "enum", "abstract", "component", "struct", "export",
	"partial", "readonly", "accept", "bridging", "combine", "declare", "element",
	"import", "from", "static", "graph", "bind", "event", "func", "start", "wait",
	"async", "if", "else", "for", "in", "while", "break", "continue", "return",
	"switch", "case", "default", "var", "as", "thisEntity", "globalEntity", "out",
	"typeof", "try", "catch", "throw", "object", "Type", "bool", "int", "float",
	"string", "Color", "Quaternion", "List", "Map", "LocString", "entity", "true",
	"false", "nil",
}

var wrapNameSet = func() map[string]bool {
	m := make(map[string]bool, len(wrapNamesList))
	for _, s := range wrapNamesList {
		m[s] = true
	}
	return m
}()

func isFCKeyword(s string) bool { return wrapNameSet[s] }

func (g *generator) generateCustomAlias() string {
	if len(g.editorAliases) == 0 {
		return ""
	}
	// DFS post-order over registration order (stock keeps
	// an ordered map; settings files are empty in all
	// sampled projects, so this path is shape-guarded).
	// Only aliases registered for this module generate
	// (stock GetModuleAliases(e)).
	allowed := map[string]bool{}
	for k, al := range g.editorAliases {
		if g.inModule(al.moduleLib) {
			allowed[k] = true
		}
	}
	var out strings.Builder
	done := map[string]bool{}
	var visit func(key string)
	visit = func(key string) {
		if done[key] || !allowed[key] {
			return
		}
		done[key] = true
		al, ok := g.editorAliases[key]
		if !ok {
			return
		}
		for _, ref := range aliasRefs(al.define) {
			if allowed[ref] {
				visit(ref)
			}
		}
		reg := key
		if al.moduleLib != "" {
			reg = al.moduleLib + "00" + key
		}
		name := g.scriptName(reg, "alias", "", al.label)
		expr := "object"
		if !g.isAliasCyclic(key) {
			ctx := &aliasCtx{scriptName: name}
			expr = g.translateAliasExpr(al.define, ctx)
			out.WriteString(strings.Join(ctx.helpers, ""))
		}
		out.WriteString("// " + al.label + "\n")
		out.WriteString("alias " + name + " = " + expr + "\n\n")
		g.stat("alias", true)
	}
	// Insertion order = settings file order; editorAliases
	// was filled in file order, but Go maps lost it — the
	// ordered key list is rebuilt in loadSettings via
	// aliasOrder. (See aliasOrder field.)
	for _, k := range g.aliasOrder {
		visit(k)
	}
	return out.String()
}

type aliasCtx struct {
	scriptName string
	helpers    []string
}

func aliasRefs(define string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(define, func(r rune) bool {
		return r == '|' || r == '&' || r == '(' || r == ')' || r == ',' || r == '<' || r == '>' || r == ' ' || r == '\t'
	}) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (g *generator) isAliasCyclic(key string) bool {
	seen := map[string]bool{}
	stack := aliasRefs(g.editorAliases[key].define)
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r == key {
			return true
		}
		if seen[r] {
			continue
		}
		seen[r] = true
		if al, ok := g.editorAliases[r]; ok {
			stack = append(stack, aliasRefs(al.define)...)
		}
	}
	return false
}

func (g *generator) translateAliasExpr(define string, ctx *aliasCtx) string {
	define = strings.TrimSpace(define)
	if strings.HasPrefix(define, "List<") && strings.HasSuffix(define, ">") {
		inner := define[len("List<") : len(define)-1]
		return "List<" + g.translateAliasGenericArg(inner, ctx) + ">"
	}
	if strings.HasPrefix(define, "Map<") && strings.HasSuffix(define, ">") {
		inner := define[len("Map<") : len(define)-1]
		args := splitTopLevel(inner, ',')
		if len(args) == 2 {
			return "Map<" + g.translateAliasGenericArg(args[0], ctx) + ", " + g.translateAliasGenericArg(args[1], ctx) + ">"
		}
	}
	op := topLevelOp(define)
	if op == 0 {
		return g.translateAliasRef(define, ctx)
	}
	parts := splitTopLevel(define, op)
	var translated []string
	seen := map[string]bool{}
	for _, p := range parts {
		t := g.translateAliasExpr(p, ctx)
		if !seen[t] {
			seen[t] = true
			translated = append(translated, t)
		}
	}
	if len(translated) == 1 {
		return translated[0]
	}
	sep := " | "
	if op == '&' {
		sep = " & "
	}
	for i, t := range translated {
		if topLevelOp(t) != 0 {
			translated[i] = "(" + t + ")"
		}
	}
	return strings.Join(translated, sep)
}

func (g *generator) translateAliasGenericArg(arg string, ctx *aliasCtx) string {
	t := g.translateAliasExpr(strings.TrimSpace(arg), ctx)
	if topLevelOp(t) == 0 {
		return t
	}
	name := "EDITOR_GEN_" + ctx.scriptName + "_" + strconv.Itoa(len(ctx.helpers))
	ctx.helpers = append(ctx.helpers, "alias "+name+" = "+t+"\n")
	return name
}

func (g *generator) translateAliasRef(name string, ctx *aliasCtx) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "any" {
		return "object"
	}
	if g.lookupType(name) == nil {
		return "object"
	}
	return g.translateECAType(name).fcType
}

func (g *generator) generateAliasSection() string {
	if len(g.aliasMap.keys) == 0 {
		return ""
	}
	var b strings.Builder
	for _, k := range g.aliasMap.keys {
		b.WriteString("alias " + k + " = " + g.aliasMap.vals[k] + "\n")
		g.stat("alias", true)
	}
	return b.String() + "\n"
}

func (g *generator) generateImports() string {
	var lines []string
	for _, lib := range g.usedModules.list {
		if lib == "" {
			continue
		}
		lines = append(lines, "import \""+lib+".fcc\" as "+lib)
	}
	return strings.Join(lines, "\n") + "\n"
}

// ---------- symbol file ----------

type symbolEntry struct {
	ID    int64
	Name  string
	Props []propSymbol
	Items []any
	Funcs []any
	Graph string
}

type propSymbol struct {
	ID   int64
	Name string
}

func (g *generator) componentSymbols() []map[string]any {
	comps := []map[string]any{}
	for _, c := range g.compEntries {
		if !g.inModule(c.moduleLib) {
			continue
		}
		if g.fccComponents[c.key] && !c.partial {
			continue
		}
		// Stock: custom components go through
		// GetScriptName; builtin description types keep
		// their ScriptName verbatim.
		name := g.scriptName(c.key, "component", "", c.label)
		if dt, ok := g.desc.Types[c.key]; ok && dt.ScriptName != "" {
			name = dt.ScriptName
		}
		props := []map[string]any{}
		for _, p := range c.props {
			if !p.hasPropID || p.propID <= 0 {
				continue
			}
			pn := g.scriptName(p.name, "prop", c.key, p.label)
			props = append(props, map[string]any{"ID": p.propID, "Name": pn})
		}
		id := int64(0)
		if c.hasID {
			id = c.typeID
		}
		comps = append(comps, map[string]any{"Name": name, "ID": id, "Props": props})
		g.stat("symbol.component", true)
	}
	return comps
}

func (g *generator) eventSymbols() []map[string]any {
	events := []map[string]any{}
	for _, ev := range g.eventEntries {
		if !g.inModule(ev.moduleLib) {
			continue
		}
		name := g.scriptName(ev.key, "event", "", ev.name)
		id := int64(0)
		if ev.hasID {
			id = ev.typeID
		}
		events = append(events, map[string]any{"ID": id, "Name": name})
		g.stat("symbol.event", true)
	}
	return events
}

func (g *generator) enumSymbols() []map[string]any {
	enums := []map[string]any{}
	for _, e := range g.enumEntries {
		if !g.inModule(e.moduleLib) {
			continue
		}
		reg := e.key
		if e.moduleLib != "" {
			reg = e.moduleLib + "00" + e.key
		}
		name := g.scriptName(reg, "enum", "", e.label)
		id := int64(0)
		if e.hasID {
			id = e.typeID
		}
		enums = append(enums, map[string]any{"Name": name, "ID": id, "Items": []any{}})
		g.stat("symbol.enum", true)
	}
	return enums
}

func (g *generator) tupleSymbols() []map[string]any {
	tuples := []map[string]any{}
	for _, t := range g.tupleEntries {
		if !g.inModule(t.moduleLib) {
			continue
		}
		if g.fccTuples[t.key] {
			continue
		}
		name := g.scriptName(t.key, "tuple", "", t.label)
		tuples = append(tuples, map[string]any{"Name": name, "ID": t.assignedID})
		g.stat("symbol.tuple", true)
	}
	return tuples
}

func symbolObject(comps, events, graphs, enums, tuples []map[string]any) *assetObj {
	mk := func(pairs ...[2]any) *assetObj {
		o := &assetObj{vals: map[string]any{}}
		for _, p := range pairs {
			k := p[0].(string)
			o.keys = append(o.keys, k)
			o.vals[k] = p[1]
		}
		return o
	}
	return mk(
		[2]any{"Components", comps},
		[2]any{"Events", events},
		[2]any{"Graphs", graphs},
		[2]any{"Enums", enums},
		[2]any{"Tuples", tuples},
	)
}

func buildSymbolDoc(nsName string, nsInt, seed int64, spaces []fileSpace) (string, error) {
	mk := func(pairs ...[2]any) *assetObj {
		o := &assetObj{vals: map[string]any{}}
		for _, p := range pairs {
			k := p[0].(string)
			o.keys = append(o.keys, k)
			o.vals[k] = p[1]
		}
		return o
	}
	fsList := []any{}
	for _, sp := range spaces {
		fsList = append(fsList, mk([2]any{"Path", sp.path}, [2]any{"Symbol", sp.symbol}))
	}
	doc := mk(
		[2]any{"NameSpace", mk([2]any{"Name", nsName}, [2]any{"ID", nsInt}, [2]any{"UIDSeed", seed})},
		[2]any{"FileSpaces", fsList},
	)
	var buf strings.Builder
	if err := writeJSONIndent(&buf, doc); err != nil {
		return "", err
	}
	buf.WriteString("\n")
	return buf.String(), nil
}

func (g *generator) uidSeed() int64 {
	// max(used)+1 over the resolved ID space (description
	// ids + settings ids + reassigned/tuple/special ids);
	// falls back to just below dialect.IDFloor when
	// nothing resolved (seed then equals the floor).
	var maxID int64 = int64(dialect.IDFloor) - 1
	for id := range g.usedIDs {
		if id > maxID {
			maxID = id
		}
	}
	return maxID + 1
}

// writeJSONIndent serializes ordered values like JS
// JSON.stringify(v, null, 2) (no HTML escaping).
func writeJSONIndent(b *strings.Builder, v any) error {
	return writeJSONValue(b, v, 0)
}

func writeJSONValue(b *strings.Builder, v any, depth int) error {
	indent := strings.Repeat("  ", depth)
	inner := strings.Repeat("  ", depth+1)
	switch t := v.(type) {
	case *assetObj:
		if len(t.keys) == 0 {
			b.WriteString("{}")
			return nil
		}
		b.WriteString("{\n")
		for i, k := range t.keys {
			b.WriteString(inner)
			kb, _ := marshalJSONString(k)
			b.WriteString(kb)
			b.WriteString(": ")
			if err := writeJSONValue(b, t.vals[k], depth+1); err != nil {
				return err
			}
			if i < len(t.keys)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "}")
	case []any:
		if len(t) == 0 {
			b.WriteString("[]")
			return nil
		}
		b.WriteString("[\n")
		for i, el := range t {
			b.WriteString(inner)
			if err := writeJSONValue(b, el, depth+1); err != nil {
				return err
			}
			if i < len(t)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
	case []map[string]any:
		if len(t) == 0 {
			b.WriteString("[]")
			return nil
		}
		b.WriteString("[\n")
		for i, el := range t {
			b.WriteString(inner)
			// Preserve the stock key order for symbol
			// entries: constructed maps carry it via
			// orderedSymbolDoc for the doc root; leaf
			// entries use their insertion-independent
			// canonical orders handled by key order below.
			if err := writeJSONMap(b, el, depth+1); err != nil {
				return err
			}
			if i < len(t)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
	case map[string]any:
		return writeJSONMap(b, t, depth)
	case string:
		s, _ := marshalJSONString(t)
		b.WriteString(s)
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case int:
		b.WriteString(strconv.Itoa(t))
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case nil:
		b.WriteString("null")
	default:
		return fmt.Errorf("editorgen: unsupported JSON value %T", v)
	}
	return nil
}

func writeJSONMap(b *strings.Builder, m map[string]any, depth int) error {
	if len(m) == 0 {
		b.WriteString("{}")
		return nil
	}
	indent := strings.Repeat("  ", depth)
	inner := strings.Repeat("  ", depth+1)
	// Stock entry key orders: components {Name,ID,Props},
	// enums {Name,ID,Items}, events {ID,Name}, tuples
	// {Name,ID}, props {ID,Name}. Pick by shape.
	order := symbolKeyOrder(m)
	b.WriteString("{\n")
	for i, k := range order {
		b.WriteString(inner)
		kb, _ := marshalJSONString(k)
		b.WriteString(kb)
		b.WriteString(": ")
		if err := writeJSONValue(b, m[k], depth+1); err != nil {
			return err
		}
		if i < len(order)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(indent + "}")
	return nil
}

func symbolKeyOrder(m map[string]any) []string {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				return false
			}
		}
		return true
	}
	switch {
	case has("ID", "Name", "Props", "Funcs"):
		return []string{"ID", "Name", "Props", "Funcs"}
	case has("Name", "ID", "Props"):
		return []string{"Name", "ID", "Props"}
	case has("Name", "ID", "Items"):
		return []string{"Name", "ID", "Items"}
	case has("ID", "Name"):
		return []string{"ID", "Name"}
	case has("Name", "ID"):
		return []string{"Name", "ID"}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func marshalJSONString(s string) (string, error) {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf("\\u%04x", r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}
