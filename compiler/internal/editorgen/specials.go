package editorgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/dialect"
)

// Special enum sections (stock jG generators
// GenerateEconomyEnum / GenerateTagSettingEnum /
// GenerateRoundOrStageEnum / GenerateACStateEnum /
// GeneratePhysicalLayerEnum / GenerateVisibilityLayerEnum /
// GenerateDataTableEnum + their symbol counterparts in
// GenerateEnumsSymbol). The same sections appear in the
// root file and every per-package file; symbol entries
// carry the shared named-type IDs from resolveIDs (with
// ECustomShop at dialect.IDFloor, its pre-registered id).

type specialShop struct {
	name string
	id   int64
}

type phaseEntry struct {
	entityName string
	parent     string
	hasParent  bool
	index      int64
}

type namedLayer struct {
	index int64
	text  string // physics: layer name; visibility: loc value
}

type specialsData struct {
	hasEconomy  bool
	hasMoneyKey bool
	moneyTypes  []string
	hasShopsKey bool
	shops       []specialShop
	tags        []string
	hasWorkflow bool
	phases      []phaseEntry
	physEnable  bool
	physLayers  []namedLayer
	visLayers   []namedLayer
	sheets      []string
}

func loadSpecials(projectRoot string) *specialsData {
	sd := &specialsData{}
	ps := filepath.Join(projectRoot, "ProjectSettings")
	if doc, err := loadAssetFile(filepath.Join(ps, "EconomyMod.asset")); err == nil {
		sd.hasEconomy = true
		if _, ok := doc.get("customEconomyTypes"); ok {
			sd.hasMoneyKey = true
			for _, tv := range doc.arr("customEconomyTypes") {
				if to, ok := tv.(*assetObj); ok {
					sd.moneyTypes = append(sd.moneyTypes, to.str("name"))
				}
			}
		}
		if _, ok := doc.get("customEconomyShops"); ok {
			sd.hasShopsKey = true
			for _, sv := range doc.arr("customEconomyShops") {
				if so, ok := sv.(*assetObj); ok {
					id, _ := so.num("id")
					sd.shops = append(sd.shops, specialShop{name: so.str("name"), id: id})
				}
			}
		}
	}
	if doc, err := loadAssetFile(filepath.Join(ps, "EntityTagSetting.asset")); err == nil {
		for _, tv := range doc.arr("TagSetting") {
			if to, ok := tv.(*assetObj); ok {
				sd.tags = append(sd.tags, to.str("label"))
			}
		}
	}
	if doc, err := loadAssetFile(filepath.Join(ps, "WorkflowMod.asset")); err == nil {
		sd.hasWorkflow = true
		for _, cv := range doc.arr("children") {
			top, ok := cv.(*assetObj)
			if !ok {
				continue
			}
			idx, _ := top.num("phaseIndex")
			sd.phases = append(sd.phases, phaseEntry{entityName: top.str("_entityName"), index: idx})
			for _, kv := range top.arr("children") {
				kid, ok := kv.(*assetObj)
				if !ok {
					continue
				}
				// Stock includes only PhaseEntity1 stages.
				tag := kid.obj("_tag")
				if tag == nil || tag.str("type") != "ff.PhaseEntity1" {
					continue
				}
				kidx, _ := kid.num("phaseIndex")
				sd.phases = append(sd.phases, phaseEntry{
					entityName: kid.str("_entityName"), parent: top.str("_entityName"),
					hasParent: true, index: kidx,
				})
			}
		}
	}
	if doc, err := loadAssetFile(filepath.Join(ps, "Physics.asset")); err == nil {
		sd.physEnable = entBool(doc, "modOpen")
		layers := doc.arr("_layers")
		if _, hasLayers := doc.get("_layers"); !hasLayers {
			if alt := doc.arr("layers"); alt != nil {
				layers = alt
			} else {
				// The stock setting class seeds a
				// default layer list; assets serialized
				// before the field existed omit it.
				sd.physLayers = []namedLayer{{index: 0, text: "Default"}}
			}
		}
		for _, lv := range layers {
			if lo, ok := lv.(*assetObj); ok {
				idx, _ := lo.num("index")
				sd.physLayers = append(sd.physLayers, namedLayer{index: idx, text: lo.str("name")})
			}
		}
	}
	if doc, err := loadAssetFile(filepath.Join(ps, "EntityLayerSetting.asset")); err == nil {
		if lay := doc.obj("Layer"); lay != nil {
			for _, e := range lay.entries() {
				lo, ok := e[1].(*assetObj)
				if !ok {
					continue
				}
				id, has := lo.num("id")
				if !has {
					if n, err := strconv.ParseInt(e[0].(string), 10, 64); err == nil {
						id = n
					}
				}
				sd.visLayers = append(sd.visLayers, namedLayer{index: id, text: lo.str("value")})
			}
			sort.Slice(sd.visLayers, func(i, j int) bool { return sd.visLayers[i].index < sd.visLayers[j].index })
		}
	}
	if doc, err := loadAssetFile(filepath.Join(ps, "DataStorage.asset")); err == nil {
		seen := map[string]bool{}
		for _, key := range []string{"rankSheets", "dataSheets", "statisticalSheets", "multicolumnSheets"} {
			for _, sv := range doc.arr(key) {
				if so, ok := sv.(*assetObj); ok {
					name := strings.TrimSpace(so.str("sheetName"))
					if name != "" && !seen[name] {
						seen[name] = true
						sd.sheets = append(sd.sheets, name)
					}
				}
			}
		}
	}
	return sd
}

// loadLocMaps merges the stock FE/FF English loc tables
// (stock $t localization, en editor language).
func loadLocMaps(cfgDir string) map[string]string {
	out := map[string]string{}
	if cfgDir == "" {
		return out
	}
	for _, rel := range []string{
		filepath.Join("loc", "FE", "fe_loc-en.json"),
		filepath.Join("loc", "FF", "en.json"),
	} {
		data, err := os.ReadFile(filepath.Join(cfgDir, rel))
		if err != nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(data, &m) == nil {
			for k, v := range m {
				out[k] = v
			}
		}
	}
	return out
}

func (g *generator) lt(s string) string {
	if g.loc != nil {
		if v, ok := g.loc[s]; ok {
			return v
		}
	}
	return s
}

// nameUniq mirrors stock getUniqueEnumName.
type nameUniq struct{ counts map[string]int64 }

func (u *nameUniq) get(name string) string {
	if u.counts == nil {
		u.counts = map[string]int64{}
	}
	if c, ok := u.counts[name]; ok {
		u.counts[name] = c + 1
		return name + "_" + strconv.FormatInt(c+1, 10)
	}
	u.counts[name] = 0
	return name
}

func (sd *specialsData) filteredPhys() []namedLayer {
	var out []namedLayer
	for _, l := range sd.physLayers {
		if l.index < 16 && strings.TrimSpace(l.text) != "" {
			out = append(out, l)
		}
	}
	return out
}

func (sd *specialsData) filteredVis() []namedLayer {
	var out []namedLayer
	for _, l := range sd.visLayers {
		if strings.TrimSpace(l.text) != "" {
			out = append(out, l)
		}
	}
	return out
}

// --- lib sections (stock order: money, shop, tag, phase,
// acState, physical, visibility, dataTable) ---

func (g *generator) moneyTypeSection() string {
	sd := g.specials
	if sd == nil || !sd.hasMoneyKey {
		return ""
	}
	g.useModule("Economy")
	if len(sd.moneyTypes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("partial enum Economy.MoneyType {\n")
	for i, name := range sd.moneyTypes {
		b.WriteString("    // " + name + "\n")
		b.WriteString("    " + sanitize(name) + " = " + strconv.Itoa(i+2) + "\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

func (g *generator) customShopSection() string {
	sd := g.specials
	if sd == nil || !sd.hasShopsKey {
		return ""
	}
	g.useModule("Economy")
	if len(sd.shops) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[element entity]\nenum ECustomShop {\n")
	for _, s := range sd.shops {
		b.WriteString("    // " + s.name + "\n")
		b.WriteString("    " + sanitize(s.name) + "\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

func (g *generator) tagSection() string {
	sd := g.specials
	if sd == nil || len(sd.tags) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("enum ETag {\n")
	uniq := &nameUniq{}
	for _, label := range sd.tags {
		b.WriteString("    // " + label + "\n")
		b.WriteString("    " + uniq.get(sanitize(label)) + " = \"" + label + "\"\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

func workflowMemberName(entityName string, uniq *nameUniq) string {
	name := entityName
	switch entityName {
	case "FE_0_HW_GAME_EDITOR_FLOW_START":
		name = "Start"
	case "FE_0_HW_GAME_EDITOR_FLOW_PREPARE":
		name = "Preparation"
	case "FE_0_HW_GAME_EDITOR_FLOW_ROUND":
		name = "Rounds"
	case "FE_0_B_ROUND_START":
		name = "Stage Starts"
	case "FE_0_B_ROUND_DOING":
		name = "Stage In Progress"
	case "FE_0_B_ROUND_END":
		name = "Stage Ends"
	case "FE_0_HW_GAME_EDITOR_FLOW_PHASE":
		name = "Stages"
	case "FE_0_HW_GAME_EDITOR_FLOW_END":
		name = "End"
	}
	return uniq.get(sanitize(name))
}

func (g *generator) phaseSection() string {
	sd := g.specials
	if sd == nil || !sd.hasWorkflow {
		return ""
	}
	var b strings.Builder
	b.WriteString("enum EPhase {\n")
	uniq := &nameUniq{}
	for _, p := range sd.phases {
		comment := g.lt(p.entityName)
		if p.hasParent {
			comment = g.lt(p.parent) + " / " + g.lt(p.entityName)
		}
		b.WriteString("    // " + comment + "\n")
		b.WriteString("    " + workflowMemberName(p.entityName, uniq) + " = " + strconv.FormatInt(p.index, 10) + "\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

type acStateEntry struct {
	scriptName string
	states     []string
}

// acStates resolves animation-controller resource children
// to their state names (stock GenerateACStateEnum).
func (g *generator) acStates() []acStateEntry {
	if g.res == nil || g.res.data == nil {
		return nil
	}
	grp := g.res.data.group("ac")
	if grp == nil {
		return nil
	}
	var out []acStateEntry
	for _, c := range grp.children {
		if c.scriptName == "" {
			continue
		}
		p := g.res.resolvePath(c)
		if p == "" {
			continue
		}
		entry := acStateEntry{scriptName: c.scriptName}
		if doc := g.res.loadJSON(p); doc != nil {
			if tag := doc.obj("_tag"); tag != nil && tag.str("type") == "ACEntity" {
				for _, kv := range doc.arr("children") {
					if ko, ok := kv.(*assetObj); ok {
						if n := ko.str("_entityName"); n != "" {
							entry.states = append(entry.states, n)
						}
					}
				}
			}
		}
		out = append(out, entry)
	}
	return out
}

func (g *generator) acStateSection() string {
	states := g.acStates()
	if len(states) == 0 {
		return ""
	}
	var b strings.Builder
	for _, st := range states {
		b.WriteString("// " + st.scriptName + "\n")
		b.WriteString("enum EACState" + sanitize(st.scriptName) + " {\n")
		for _, name := range st.states {
			b.WriteString("    // " + name + "\n")
			b.WriteString("    " + sanitize(name) + " = \"" + name + "\"\n\n")
		}
		b.WriteString("}\n\n")
		g.stat("special", true)
	}
	return b.String()
}

func (g *generator) physicalSection() string {
	sd := g.specials
	if sd == nil || !sd.physEnable {
		return ""
	}
	layers := sd.filteredPhys()
	if len(layers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("enum EPhysicalLayer {\n")
	for _, l := range layers {
		name := strings.TrimSpace(l.text)
		member := sanitize(name)
		if l.index == 0 {
			member = "Default"
		}
		b.WriteString("    // " + strconv.FormatInt(l.index, 10) + ":" + name + "\n")
		b.WriteString("    " + member + " = " + strconv.FormatInt(l.index, 10) + "\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

func (g *generator) visibilitySection() string {
	sd := g.specials
	if sd == nil {
		return ""
	}
	layers := sd.filteredVis()
	if len(layers) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("enum EVisibilityLayer {\n")
	for _, l := range layers {
		text := g.lt(strings.TrimSpace(l.text))
		member := sanitize(text)
		if l.index == 0 {
			member = "Default"
		}
		b.WriteString("    // " + strconv.FormatInt(l.index, 10) + ":" + text + "\n")
		b.WriteString("    " + member + " = " + strconv.FormatInt(l.index, 10) + "\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

func (g *generator) dataTableSection() string {
	sd := g.specials
	if sd == nil || len(sd.sheets) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("enum EDataTable {\n")
	for _, name := range sd.sheets {
		b.WriteString("    // " + name + "\n")
		b.WriteString("    " + sanitize(name) + " = \"" + name + "\"\n\n")
	}
	b.WriteString("}\n\n")
	g.stat("special", true)
	return b.String()
}

// --- symbol entries ---

func (g *generator) namedID(name string) int64 {
	if id, ok := g.specialIDs[name]; ok && id != 0 {
		return id
	}
	if g.usedIDs == nil {
		g.usedIDs = map[int64]bool{}
	}
	id := g.namedCursor
	if id == 0 {
		id = int64(dialect.IDFloor) + 1
	}
	for g.usedIDs[id] {
		id++
	}
	g.usedIDs[id] = true
	g.namedCursor = id + 1
	if g.specialIDs == nil {
		g.specialIDs = map[string]int64{}
	}
	g.specialIDs[name] = id
	return id
}

func (g *generator) specialEnumSymbols() []map[string]any {
	sd := g.specials
	out := []map[string]any{}
	mk := func(name string, id int64, items []any) {
		if items == nil {
			items = []any{}
		}
		out = append(out, map[string]any{"Name": name, "ID": id, "Items": items})
		g.stat("symbol.specialEnum", true)
	}
	// EPhase is pushed unconditionally in stock.
	mk("EPhase", g.namedID("EPhase"), nil)
	if sd != nil && sd.hasShopsKey {
		items := []any{}
		for _, s := range sd.shops {
			items = append(items, map[string]any{"Name": sanitize(s.name), "Value": s.id})
		}
		// ECustomShop's named id is pre-registered at the
		// ID floor on every sampled snapshot.
		mk("ECustomShop", int64(dialect.IDFloor), items)
	}
	if sd != nil && len(sd.tags) > 0 {
		mk("ETag", g.namedID("ETag"), nil)
	}
	if sd != nil && sd.physEnable && len(sd.filteredPhys()) > 0 {
		mk("EPhysicalLayer", g.namedID("EPhysicalLayer"), nil)
	}
	if sd != nil && len(sd.filteredVis()) > 0 {
		mk("EVisibilityLayer", g.namedID("EVisibilityLayer"), nil)
	}
	if sd != nil && len(sd.sheets) > 0 {
		mk("EDataTable", g.namedID("EDataTable"), nil)
	}
	for _, st := range g.acStates() {
		name := "EACState" + sanitize(st.scriptName)
		items := []any{}
		for _, s := range st.states {
			items = append(items, map[string]any{"Name": sanitize(s), "Value": s})
		}
		mk(name, g.namedID(name), items)
	}
	return out
}
