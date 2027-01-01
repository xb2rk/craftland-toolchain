package editorgen

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Slice 3: resource registration (Res graph + ERes*/EResKey*
// enums), mirroring stock's ResourceRegisterationModule
// (common~E module 44895 configs; PP helper Generate*) and
// FCGExports exporters (common~ module F). Inputs are
// ProjectSettings/ResourceRegisteration.asset plus the
// referenced files on disk; library (lib://) resource ids
// resolve through the stock Config csv (sounds) or path
// rules (textures/effects/items). Enum symbol IDs and the
// Res graph ID are Math.random in stock (per editor
// process), so generated values are semantically
// equivalent, never byte-exact; the diff harness compares
// names/items instead. Sprite atlas ids and UI widget ids
// leans on editor-session cache state (Cache/Atlas,
// UniqueIDMapper) — see diff_test.go for the normalized
// comparisons.

type resExportKind int

const (
	expFCG resExportKind = iota
	expECA
	expPrefab
	expSprite
	expTexture
	expNs
	expIntField // numeric field read from the target file
	expHud
)

type resConfig struct {
	id         string
	scriptName string
	typeName   string
	kind       resExportKind
	intField   string // for expIntField
}

// resConfigs is stock's NORMAL_TYPES + OTHER_TYPES (module
// 44895, asset ids from the yO table), in config order.
var resConfigs = []resConfig{
	{id: "ugcscript", scriptName: "FCG", typeName: "GraphID", kind: expFCG},
	{id: "eca", scriptName: "ECA", typeName: "GraphID", kind: expECA},
	{id: "prefab", scriptName: "Prefab", typeName: "PrefabID", kind: expPrefab},
	{id: "texture", scriptName: "Sprite", typeName: "SpriteID", kind: expSprite},
	{id: "textureResource", scriptName: "Texture", typeName: "TextureID", kind: expTexture},
	{id: "effecttype", scriptName: "Effect", typeName: "EffectID", kind: expNs},
	{id: "sound", scriptName: "Sound", typeName: "AudioID", kind: expNs},
	{id: "fitem", scriptName: "Item", typeName: "ItemID", kind: expIntField, intField: "id"},
	{id: "fScenePrefab", scriptName: "LevelObject", typeName: "LevelObjectID", kind: expIntField, intField: "itemid"},
	{id: "clothskin", scriptName: "Cloth", typeName: "ClothID", kind: expIntField, intField: "ItemID"},
	{id: "weaponskin", scriptName: "WeaponSkin", typeName: "WeaponSkinID", kind: expIntField, intField: "ItemID"},
	{id: "vehicleskin", scriptName: "VehicleSkin", typeName: "VehicleSkinID", kind: expIntField, intField: "ItemID"},
	{id: "emoteskin", scriptName: "Emote", typeName: "EmoteID", kind: expIntField, intField: "ItemID"},
	{id: "csv", scriptName: "CSV", typeName: "CsvID", kind: expNs},
	{id: "json", scriptName: "JSON", typeName: "JsonAssetID", kind: expNs},
	{id: "internalhudtype", scriptName: "InternalHud", typeName: "InternalHudType", kind: expHud},
	{id: "mesh", scriptName: "Mesh", typeName: "MeshID", kind: expNs},
	{id: "material", scriptName: "Material", typeName: "MaterialID", kind: expNs},
	{id: "ac", scriptName: "AnimationController", typeName: "AnimationCtrlID", kind: expNs},
	{id: "weaponasset", scriptName: "WeaponAsset", typeName: "WeaponAssetID", kind: expNs},
	{id: "particles", scriptName: "Particles", typeName: "ParticlesID", kind: expNs},
	{id: "playerdata", scriptName: "PlayerData", typeName: "PlayerDataID", kind: expNs},
	{id: "pd", scriptName: "PlayerData", typeName: "PlayerDataID", kind: expNs},
	{id: "xbt", scriptName: "BehaviorTree", typeName: "BTreeID", kind: expNs},
	{id: "pfm", scriptName: "Performance", typeName: "TimeLineID", kind: expNs},
	{id: "skilltype", scriptName: "Skill", typeName: "PlayerSkillID", kind: expIntField, intField: "SkillId"},
}

var resConfigByID = func() map[string]*resConfig {
	m := make(map[string]*resConfig, len(resConfigs))
	for i := range resConfigs {
		m[resConfigs[i].id] = &resConfigs[i]
	}
	return m
}()

const (
	resSceneID     = "scene"
	resSceneScript = "Scene"
	resSceneType   = "String"
	resUIScript    = "UI"
	resUIType      = "CustomHudAssetID"
	// Detail (per-scene / per-ui) element types.
	resSceneDetailType = "entity"
	resUIDetailType    = "CustomHudWidgetID"
)

type resChild struct {
	scriptName string
	hasRefer   bool
	fileID     string
	filePath   string
	fileType   string
	// Nested entity/widget children (scene/ui groups):
	// entity id + script name.
	entID string
	kids  []resChild
}

type resGroup struct {
	id       string
	children []resChild
}

type resourceData struct {
	groups          []resGroup // asset order, known ids only
	byID            map[string]*resGroup
	anyRegistered   bool
	usePlayerDataV2 bool
}

func loadResourceData(projectRoot string) *resourceData {
	rd := &resourceData{byID: map[string]*resGroup{}}
	if doc, err := loadAssetFile(filepath.Join(projectRoot, "ProjectSettings", "PlayerEntity.asset")); err == nil {
		rd.usePlayerDataV2 = entBool(doc, "usePDV2")
	}
	doc, err := loadAssetFile(filepath.Join(projectRoot, "ProjectSettings", "ResourceRegisteration.asset"))
	if err != nil {
		return rd
	}
	res := doc.obj("Resource")
	if res == nil {
		return rd
	}
	for _, e := range res.entries() {
		gid, _ := e[0].(string)
		if gid != resSceneID && gid != "ui" && resConfigByID[gid] == nil {
			continue
		}
		grp := resGroup{id: gid}
		if go2, ok := e[1].(*assetObj); ok {
			for _, cv := range go2.arr("children") {
				if co, ok := cv.(*assetObj); ok {
					grp.children = append(grp.children, parseResChild(co))
				}
			}
		}
		if len(grp.children) > 0 {
			rd.anyRegistered = true
		}
		rd.groups = append(rd.groups, grp)
	}
	// Stock PostLoad materializes every known group;
	// groups absent from the asset file appear (empty) at
	// the end in config order in snapshots.
	present := map[string]bool{}
	for _, g := range rd.groups {
		present[g.id] = true
	}
	for i := range resConfigs {
		if !present[resConfigs[i].id] {
			rd.groups = append(rd.groups, resGroup{id: resConfigs[i].id})
		}
	}
	for _, id := range []string{resSceneID, "ui"} {
		if !present[id] {
			rd.groups = append(rd.groups, resGroup{id: id})
		}
	}
	for i := range rd.groups {
		rd.byID[rd.groups[i].id] = &rd.groups[i]
	}
	return rd
}

func parseResChild(o *assetObj) resChild {
	c := resChild{scriptName: o.str("scriptName"), entID: o.str("id")}
	if ref := o.obj("refer"); ref != nil {
		c.hasRefer = true
		c.fileID = ref.str("fileId")
		c.filePath = ref.str("filePath")
		c.fileType = ref.str("fileType")
	}
	for _, kv := range o.arr("children") {
		if ko, ok := kv.(*assetObj); ok {
			c.kids = append(c.kids, parseResChild(ko))
		}
	}
	return c
}

// exportedGroups is stock getExportResources(): asset-order
// groups with the PlayerData v1/v2 filter applied.
func (rd *resourceData) exportedGroups() []resGroup {
	var out []resGroup
	for _, g := range rd.groups {
		if rd.usePlayerDataV2 && g.id == "playerdata" {
			continue
		}
		if !rd.usePlayerDataV2 && g.id == "pd" {
			continue
		}
		out = append(out, g)
	}
	return out
}

func (rd *resourceData) group(id string) *resGroup {
	if rd == nil {
		return nil
	}
	if g, ok := rd.byID[id]; ok {
		return g
	}
	return nil
}

// aside describes one allocation target (config type,
// scene, or ui): script name, ECA type name, symbol map id.
type resAside struct {
	scriptName string
	typeName   string
	mapID      string
}

func asideFor(id string) (resAside, bool) {
	switch id {
	case resSceneID:
		return resAside{resSceneScript, resSceneType, "EDITOR_GEN_Resourcescene"}, true
	case "ui":
		return resAside{resUIScript, resUIType, "EDITOR_GEN_Resourceui"}, true
	}
	if c := resConfigByID[id]; c != nil {
		return resAside{c.scriptName, c.typeName, "EDITOR_GEN_Resource" + strings.ToLower(c.scriptName)}, true
	}
	return resAside{}, false
}

// ---------- per-generation resource state ----------

type idMapper struct {
	next int64
	ids  map[string]int64
}

func (m *idMapper) get(key string) int64 {
	if m.ids == nil {
		m.ids = map[string]int64{}
	}
	if id, ok := m.ids[key]; ok {
		return id
	}
	m.next++
	m.ids[key] = m.next
	return m.next
}

type atlasEntry struct {
	id       string
	autoname string
	mtime    int64
}

type resourceGen struct {
	g       *generator
	opts    Options
	nsName  string
	data    *resourceData
	gfileID idMapper
	widget  idMapper

	fileIndex  map[string]string // fileId -> abs path (lazy)
	indexBuilt bool
	jsonCache  map[string]*assetObj
	metaCache  map[string]map[string]any

	atlas      map[string]atlasEntry
	atlasBuilt bool

	soundMap    map[string]string
	soundLoaded bool

	libIndex      map[string]string
	libIndexBuilt bool
}

func newResourceGen(g *generator, opts Options, nsName string) *resourceGen {
	return &resourceGen{
		g: g, opts: opts, nsName: nsName,
		data:      loadResourceData(opts.ProjectRoot),
		jsonCache: map[string]*assetObj{},
		metaCache: map[string]map[string]any{},
	}
}

// parseScriptNameByType mirrors PP.ParseScriptNameByType:
// primitive map wins, then description ScriptName, else
// "object".
func (rg *resourceGen) parseScriptNameByType(name string) string {
	if v, ok := primitiveNames[name]; ok {
		return v
	}
	if t := rg.g.lookupType(name); t != nil && t.ScriptName != "" {
		return t.ScriptName
	}
	return "object"
}

var fileIDMetaRe = regexp.MustCompile(`"fileId"\s*:\s*"([^"]+)"`)

// buildFileIndex maps fileId -> project path by scanning
// Assets/**/*.meta (only built when a refer path misses).
func (rg *resourceGen) buildFileIndex() {
	if rg.indexBuilt {
		return
	}
	rg.indexBuilt = true
	rg.fileIndex = map[string]string{}
	assets := filepath.Join(rg.opts.ProjectRoot, "Assets")
	_ = filepath.WalkDir(assets, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".meta") {
			return err
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		if m := fileIDMetaRe.FindSubmatch(data); m != nil {
			rg.fileIndex[string(m[1])] = strings.TrimSuffix(path, ".meta")
		}
		return nil
	})
}

func (rg *resourceGen) metaFileID(path string) string {
	return metaStr(rg.metaOf(path), "fileId")
}

// fileIDMatches reports whether a candidate file's meta
// fileId is this refer's file (or its container's: mesh
// sub-files are <containerId>-<sub>.~@FFFUB).
func fileIDMatches(metaID, referID string) bool {
	if metaID == "" || metaID == referID {
		return true
	}
	return strings.HasPrefix(referID, metaID+"-")
}

// resolvePath returns the on-disk file for a child (local
// refers only; "" for lib/virtual/missing). Stock resolves
// through the editor's fileId registry, not the refer
// path: a path occupied by a different file (meta fileId
// mismatch) does not count.
func (rg *resourceGen) resolvePath(c resChild) string {
	if !c.hasRefer || c.fileID == "" {
		return ""
	}
	fp := c.filePath
	if i := strings.Index(fp, "://"); i >= 0 {
		// lib:// is virtual; fab:// (editor model
		// imports) is a local path with a scheme prefix.
		if fp[:i] == "lib" {
			return ""
		}
		fp = fp[i+3:]
	}
	if fp != "" {
		p := filepath.Join(rg.opts.ProjectRoot, filepath.FromSlash(strings.ReplaceAll(fp, "\\", "/")))
		// Sub-files live inside container files
		// (Aligator.fbx/Aligator.mesh): an ancestor
		// prefix may itself be the file.
		for cand := p; ; cand = filepath.Dir(cand) {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				if fileIDMatches(rg.metaFileID(cand), c.fileID) {
					return cand
				}
				break
			}
			if filepath.Dir(cand) == cand {
				break
			}
		}
	}
	rg.buildFileIndex()
	// Full id, then the container id for mesh sub-files
	// (<base>-<Sub>.~@FFFUB -> <base>).
	for fid, tries := c.fileID, 0; ; tries++ {
		if p, ok := rg.fileIndex[fid]; ok {
			return p
		}
		if tries >= 2 {
			return ""
		}
		trimmed := strings.TrimSuffix(fid, ".~@FFFUB")
		i := strings.LastIndex(trimmed, "-")
		if i < 0 {
			return ""
		}
		fid = trimmed[:i]
	}
}

func (rg *resourceGen) loadJSON(path string) *assetObj {
	if path == "" {
		return nil
	}
	if doc, ok := rg.jsonCache[path]; ok {
		return doc
	}
	doc, err := loadAssetFile(path)
	if err != nil || doc == nil {
		rg.jsonCache[path] = nil
		return nil
	}
	rg.jsonCache[path] = doc
	return doc
}

func (rg *resourceGen) metaOf(path string) map[string]any {
	if path == "" {
		return nil
	}
	if m, ok := rg.metaCache[path]; ok {
		return m
	}
	var out map[string]any
	if data, err := os.ReadFile(path + ".meta"); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	rg.metaCache[path] = out
	return out
}

func metaStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func (rg *resourceGen) isDeprecated(c resChild) bool {
	p := rg.resolvePath(c)
	if p == "" {
		return false
	}
	return metaStr(rg.metaOf(p), "warning") == "T_42_XXJ_WS_OBSOLETE"
}

// ---------- library (lib://) ids ----------

func libStem(filePath string) string {
	p := strings.ReplaceAll(filePath, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if i := strings.LastIndex(p, "."); i > 0 {
		p = p[:i]
	}
	return p
}

func (rg *resourceGen) soundMapLoad() map[string]string {
	if rg.soundLoaded {
		return rg.soundMap
	}
	rg.soundLoaded = true
	cfgDir := rg.opts.StockConfig
	if cfgDir == "" && rg.opts.Description != "" {
		cfgDir = filepath.Join(filepath.Dir(filepath.Dir(rg.opts.Description)), "Config")
	}
	if cfgDir == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(cfgDir, "csv", "sound", "WorkshopAudio.csv"))
	if err != nil {
		return nil
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) == 0 {
		return nil
	}
	ki, ri := -1, -1
	for i, h := range rows[0] {
		if h == "SoundKey" {
			ki = i
		}
		if h == "ResourceId" {
			ri = i
		}
	}
	if ki < 0 || ri < 0 {
		return nil
	}
	rg.soundMap = map[string]string{}
	for _, r := range rows[1:] {
		if ki < len(r) && ri < len(r) && r[ki] != "" {
			rg.soundMap[r[ki]] = r[ri]
		}
	}
	return rg.soundMap
}

func (rg *resourceGen) configDir() string {
	if rg.opts.StockConfig != "" {
		return rg.opts.StockConfig
	}
	if rg.opts.Description != "" {
		return filepath.Join(filepath.Dir(filepath.Dir(rg.opts.Description)), "Config")
	}
	return ""
}

// stockLibDir locates the stock StreamingAssets webgl
// root holding the library textures (fileId -> name
// registry the editor loads lib GFiles from).
func (rg *resourceGen) stockLibDir() string {
	if rg.opts.StockLib != "" {
		return rg.opts.StockLib
	}
	var candidates []string
	if cfg := rg.configDir(); cfg != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(cfg), "LocalData", "StreamingAssets", "webgl"))
	}
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		candidates = append(candidates, filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "StreamingAssets", "webgl"))
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "textures")); err == nil && st.IsDir() {
			return c
		}
	}
	return ""
}

// libTextureIndex maps library texture fileId -> resource
// name from the stock library metas (refer filePaths for
// lib textures can be stale; the editor keys by fileId).
func (rg *resourceGen) libTextureIndex() map[string]string {
	if rg.libIndexBuilt {
		return rg.libIndex
	}
	rg.libIndexBuilt = true
	rg.libIndex = map[string]string{}
	root := rg.stockLibDir()
	if root == "" {
		return nil
	}
	texDir := filepath.Join(root, "textures")
	_ = filepath.WalkDir(texDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".meta") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var meta struct {
			FileID string `json:"fileId"`
			Name   string `json:"name"`
		}
		if json.Unmarshal(data, &meta) != nil || meta.FileID == "" {
			return nil
		}
		name := meta.Name
		if name == "" {
			base := strings.TrimSuffix(filepath.Base(path), ".meta")
			name = strings.TrimSuffix(base, filepath.Ext(base))
		}
		rg.libIndex[meta.FileID] = name
		return nil
	})
	if len(rg.libIndex) == 0 {
		return nil
	}
	return rg.libIndex
}

// libResourceID resolves a lib:// child's library resource
// id by category (stock nsResourceId for library GFiles).
func (rg *resourceGen) libResourceID(groupID string, c resChild) (string, bool) {
	switch groupID {
	case "texture", "textureResource":
		if id, ok := rg.libTextureIndex()[c.fileID]; ok {
			return id, true
		}
		return libStem(c.filePath), true
	case "effecttype":
		if strings.HasPrefix(c.fileID, "EffectType_") {
			return strings.TrimPrefix(c.fileID, "EffectType_"), true
		}
		return libStem(c.filePath), true
	case "sound":
		if id, ok := rg.soundMapLoad()[libStem(c.filePath)]; ok {
			return id, true
		}
		rg.g.stat("resource.libSound", false)
		return "", false
	default:
		if strings.Contains(c.fileID, "://") {
			return strings.Replace(c.fileID, "://", ".", 1), true
		}
		return libStem(c.filePath), true
	}
}

// nsResourceID mirrors GFile.nsResourceId for a child:
// scheme file ids normalize, lib ids resolve per category,
// local files are namespace-qualified. ok=false means the
// file could not be found (stock pushes an empty value).
func (rg *resourceGen) nsResourceID(groupID string, c resChild) (string, bool) {
	if !c.hasRefer || c.fileID == "" {
		return "", false
	}
	if strings.Contains(c.fileID, "://") {
		return strings.Replace(c.fileID, "://", ".", 1), true
	}
	if strings.HasPrefix(c.filePath, "lib://") {
		return rg.libResourceID(groupID, c)
	}
	if rg.resolvePath(c) == "" {
		return "", false
	}
	return rg.nsName + "." + c.fileID, true
}

// ---------- atlas cache (packed sprites) ----------

func (rg *resourceGen) atlasLookup(fileID string) (atlasEntry, bool) {
	if !rg.atlasBuilt {
		rg.atlasBuilt = true
		rg.atlas = map[string]atlasEntry{}
		root := filepath.Join(rg.opts.ProjectRoot, "Cache", "Atlas")
		entries, err := os.ReadDir(root)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				aj := filepath.Join(root, e.Name(), "atlas.json")
				data, rerr := os.ReadFile(aj)
				if rerr != nil {
					continue
				}
				var doc struct {
					SpriteInfos []struct {
						Autoname string `json:"autoname"`
						FileID   string `json:"fileId"`
					} `json:"spriteInfos"`
				}
				if json.Unmarshal(data, &doc) != nil {
					continue
				}
				mt := int64(0)
				if st, serr := os.Stat(aj); serr == nil {
					mt = st.ModTime().UnixNano()
				}
				for _, si := range doc.SpriteInfos {
					if si.FileID == "" {
						continue
					}
					cur, ok := rg.atlas[si.FileID]
					if !ok || mt > cur.mtime {
						rg.atlas[si.FileID] = atlasEntry{id: e.Name(), autoname: si.Autoname, mtime: mt}
					}
				}
			}
		}
	}
	en, ok := rg.atlas[fileID]
	return en, ok
}

// ---------- lib sections (EditorGenLib.fcc) ----------

func (rg *resourceGen) libEnumCode() string {
	if rg.data == nil || !rg.data.anyRegistered {
		return ""
	}
	var statics, keys []string
	for _, grp := range rg.data.exportedGroups() {
		aside, ok := asideFor(grp.id)
		if !ok || len(grp.children) == 0 {
			continue
		}
		var sb strings.Builder
		sb.WriteString("[element " + rg.parseScriptNameByType(aside.typeName) + "]\n")
		sb.WriteString("enum ERes" + aside.scriptName + " {\n")
		for _, c := range grp.children {
			if c.scriptName == "" {
				continue
			}
			if rg.isDeprecated(c) {
				sb.WriteString("    [deprecated]\n")
			}
			sb.WriteString("    " + c.scriptName + "\n")
		}
		sb.WriteString("}")
		statics = append(statics, sb.String())
		rg.g.stat("resource.enum", true)
		keys = append(keys, rg.keyEnumCode("EResKey"+aside.scriptName, grp.children, grp.id))
	}
	// Scene/ui detail enums.
	for _, det := range []struct {
		groupID string
		prefix  string
		typ     string
	}{
		{resSceneID, "EResScene", resSceneDetailType},
		{"ui", "EResUI", resUIDetailType},
	} {
		grp := rg.data.group(det.groupID)
		if grp == nil {
			continue
		}
		for _, c := range grp.children {
			if len(c.kids) == 0 || c.scriptName == "" {
				continue
			}
			var sb strings.Builder
			sb.WriteString("[element " + rg.parseScriptNameByType(det.typ) + "]\n")
			sb.WriteString("enum " + det.prefix + c.scriptName + " {\n")
			for _, k := range c.kids {
				if k.scriptName != "" {
					sb.WriteString("    " + k.scriptName + "\n")
				}
			}
			sb.WriteString("}")
			statics = append(statics, sb.String())
			rg.g.stat("resource.enum", true)
			keys = append(keys, rg.keyEnumCode("EResKey"+c.scriptName, c.kids, ""))
		}
	}
	if len(statics) == 0 {
		return ""
	}
	return strings.Join(statics, "\n") + "\n" + strings.Join(keys, "\n")
}

func (rg *resourceGen) keyEnumCode(name string, children []resChild, groupID string) string {
	var sb strings.Builder
	sb.WriteString("enum " + name + " {\n")
	for _, c := range children {
		if c.scriptName == "" {
			continue
		}
		if groupID != "" && rg.isDeprecated(c) {
			sb.WriteString("    [deprecated]\n")
		}
		sb.WriteString("    " + c.scriptName + " = \"" + c.scriptName + "\"\n")
	}
	sb.WriteString("}")
	rg.g.stat("resource.enum", true)
	return sb.String()
}

func (rg *resourceGen) libGraphCode() string {
	if !rg.data.anyRegistered {
		return ""
	}
	lines := []string{"[platform_server]", "[platform_client]", "declare static graph Res {"}
	for _, grp := range rg.data.exportedGroups() {
		if len(grp.children) == 0 {
			continue
		}
		aside, ok := asideFor(grp.id)
		if !ok {
			continue
		}
		lines = append(lines, "    "+aside.scriptName+" Map<EResKey"+aside.scriptName+", "+rg.parseScriptNameByType(aside.typeName)+">")
	}
	for _, det := range []struct{ groupID, typ string }{
		{resSceneID, resSceneDetailType},
		{"ui", resUIDetailType},
	} {
		grp := rg.data.group(det.groupID)
		if grp == nil {
			continue
		}
		for _, c := range grp.children {
			if len(c.kids) == 0 || c.scriptName == "" {
				continue
			}
			lines = append(lines, "    "+c.scriptName+" Map<EResKey"+c.scriptName+", "+rg.parseScriptNameByType(det.typ)+">")
		}
	}
	lines = append(lines, "}")
	rg.g.stat("resource.graph", true)
	return strings.Join(lines, "\n")
}

// ---------- symbol entries ----------

type resItem struct {
	name  string
	value any
}

func emptyItem(name string) resItem { return resItem{name, int64(0)} }

// exportItems runs the stock exporter for one config group
// (symbol Items construction).
func (rg *resourceGen) exportItems(cfg *resConfig, grp *resGroup) []resItem {
	var out []resItem
	add := func(it resItem, keep bool) {
		if keep {
			out = append(out, it)
		}
	}
	for _, c := range grp.children {
		if c.scriptName == "" {
			continue
		}
		switch cfg.kind {
		case expNs, expTexture:
			id, ok := rg.nsResourceID(cfg.id, c)
			if ok {
				add(resItem{c.scriptName, id}, true)
			} else {
				add(emptyItem(c.scriptName), true)
			}
		case expSprite:
			it, keep := rg.exportSprite(cfg.id, c)
			add(it, keep)
		case expPrefab:
			it, keep := rg.exportPrefab(c)
			add(it, keep)
		case expIntField:
			it, keep := rg.exportIntField(cfg, c)
			add(it, keep)
		case expHud:
			it, keep := rg.exportHud(c)
			add(it, keep)
		case expFCG:
			add(resItem{c.scriptName, rg.exportGraphID(c, true)}, true)
		case expECA:
			add(resItem{c.scriptName, rg.exportGraphID(c, false)}, true)
		}
	}
	return out
}

func (rg *resourceGen) exportSprite(groupID string, c resChild) (resItem, bool) {
	if strings.HasPrefix(c.filePath, "lib://") {
		id, ok := rg.libResourceID(groupID, c)
		if !ok {
			return emptyItem(c.scriptName), true
		}
		return resItem{c.scriptName, id}, true
	}
	p := rg.resolvePath(c)
	if p == "" {
		return emptyItem(c.scriptName), true
	}
	if c.fileType != "" && c.fileType != "texture" && c.fileType != "gif" {
		return resItem{}, false
	}
	meta := rg.metaOf(p)
	switch sub := metaStr(meta, "subType"); {
	case sub == "Sprite":
		return resItem{c.scriptName, rg.nsName + "." + c.fileID}, true
	case sub != "":
		return resItem{}, false
	}
	if au, present := meta["AtlasUUID"]; present {
		if s, _ := au.(string); s == "" {
			return resItem{c.scriptName, rg.nsName + "." + c.fileID}, true
		}
		rg.g.stat("resource.spriteAtlas", false)
		return resItem{}, false
	}
	if en, ok := rg.atlasLookup(c.fileID); ok {
		return resItem{c.scriptName, rg.nsName + "." + en.id + "/" + en.autoname}, true
	}
	// Never-packed texture: stock would pack it into an
	// atlas; headless falls back to the plain resource id.
	rg.g.stat("resource.spriteAtlas", false)
	return resItem{c.scriptName, rg.nsName + "." + c.fileID}, true
}

func (rg *resourceGen) exportPrefab(c resChild) (resItem, bool) {
	if !c.hasRefer || c.fileID == "" {
		return emptyItem(c.scriptName), true
	}
	p := rg.resolvePath(c)
	if p == "" {
		return emptyItem(c.scriptName), true
	}
	if meta := rg.metaOf(p); meta != nil {
		if ib, ok := meta["itemByteInfo"].(map[string]any); ok {
			if s, ok2 := ib["BytesID"].(string); ok2 && s != "" {
				return resItem{c.scriptName, s}, true
			}
		}
	}
	doc := rg.loadJSON(p)
	if doc == nil {
		return emptyItem(c.scriptName), true
	}
	if tag := doc.obj("_tag"); tag == nil || tag.str("type") != "Prefab" {
		return resItem{}, false
	}
	kids := doc.arr("children")
	if len(kids) == 0 {
		return resItem{}, false
	}
	first, _ := kids[0].(*assetObj)
	if first == nil || first.str("_entityId") == "" {
		return resItem{}, false
	}
	idx := rg.gfileID.get(c.fileID)
	return resItem{c.scriptName, "/" + strconv.FormatInt(idx, 10) + "/" + first.str("_entityId")}, true
}

var trailingIntRe = regexp.MustCompile(`(\d+)$`)

func (rg *resourceGen) exportIntField(cfg *resConfig, c resChild) (resItem, bool) {
	if !c.hasRefer || c.fileID == "" {
		return emptyItem(c.scriptName), true
	}
	if strings.HasPrefix(c.filePath, "lib://") {
		// Item ids live in the last path segment
		// (item_27, ffWeapon/907104413, se_223).
		last := c.filePath[strings.LastIndex(c.filePath, "/")+1:]
		if m := trailingIntRe.FindStringSubmatch(last); m != nil {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				return resItem{c.scriptName, n}, true
			}
		}
		rg.g.stat("resource.libInt", false)
		return resItem{}, false
	}
	p := rg.resolvePath(c)
	if p == "" {
		return emptyItem(c.scriptName), true
	}
	doc := rg.loadJSON(p)
	if doc == nil {
		return resItem{}, false
	}
	if n, ok := doc.num(cfg.intField); ok {
		return resItem{c.scriptName, n}, true
	}
	return resItem{}, false
}

func (rg *resourceGen) exportHud(c resChild) (resItem, bool) {
	if !c.hasRefer || c.fileID == "" {
		return emptyItem(c.scriptName), true
	}
	p := rg.resolvePath(c)
	if p == "" {
		return emptyItem(c.scriptName), true
	}
	doc := rg.loadJSON(p)
	if doc == nil {
		return resItem{}, false
	}
	rid := doc.str("ResourceId")
	if rid == "" {
		return resItem{}, false
	}
	t := rg.g.lookupType(rid)
	if t == nil || !t.HasInt {
		return resItem{}, false
	}
	return resItem{c.scriptName, t.IntValue}, true
}

func (rg *resourceGen) exportGraphID(c resChild, isFCG bool) string {
	if !c.hasRefer || c.fileID == "" {
		return ""
	}
	p := rg.resolvePath(c)
	if p == "" {
		return ""
	}
	if !isFCG {
		return rg.nsName + "." + c.fileID
	}
	rel, err := filepath.Rel(rg.opts.ProjectRoot, p)
	if err != nil {
		return ""
	}
	// ScriptIDAdapter form: nsId + base64("./" + path).
	slash := "./" + filepath.ToSlash(rel)
	return rg.nsName + base64.StdEncoding.EncodeToString([]byte(slash))
}

func (rg *resourceGen) exportSceneItems(grp *resGroup) []resItem {
	var out []resItem
	for _, c := range grp.children {
		if c.scriptName == "" {
			continue
		}
		if id, ok := rg.nsResourceID(resSceneID, c); ok {
			out = append(out, resItem{c.scriptName, id})
		} else {
			out = append(out, emptyItem(c.scriptName))
		}
	}
	return out
}

func (rg *resourceGen) exportUIItems(grp *resGroup) []resItem {
	var out []resItem
	for _, c := range grp.children {
		if c.scriptName == "" {
			continue
		}
		p := rg.resolvePath(c)
		if p == "" {
			out = append(out, emptyItem(c.scriptName))
			continue
		}
		doc := rg.loadJSON(p)
		if doc == nil {
			out = append(out, emptyItem(c.scriptName))
			continue
		}
		if tag := doc.obj("_tag"); tag == nil || tag.str("type") != "UIRootEntity" {
			out = append(out, resItem{c.scriptName, ""})
			continue
		}
		idx := rg.gfileID.get(c.fileID)
		out = append(out, resItem{c.scriptName, "/" + strconv.FormatInt(idx, 10) + "/" + doc.str("_entityId")})
	}
	return out
}

func (rg *resourceGen) exportSceneEntityItems(scene resChild) []resItem {
	var out []resItem
	for _, k := range scene.kids {
		if k.scriptName == "" {
			continue
		}
		idx := rg.gfileID.get(scene.fileID)
		out = append(out, resItem{k.scriptName, "/" + strconv.FormatInt(idx, 10) + "/" + k.entID})
	}
	return out
}

func (rg *resourceGen) exportUIWidgetItems(ui resChild) []resItem {
	var out []resItem
	for _, k := range ui.kids {
		if k.scriptName == "" {
			continue
		}
		id := rg.widget.get(ui.fileID + k.entID)
		out = append(out, resItem{k.scriptName, id})
	}
	return out
}

func itemsToJSON(items []resItem) []any {
	out := []any{}
	for _, it := range items {
		out = append(out, map[string]any{"Name": it.name, "Value": it.value})
	}
	return out
}

func randomEnumID(negative bool) int64 {
	// Stock: Math.floor(1e6 * Math.random()).
	v := int64(rand.Intn(1000 * 1000))
	if negative {
		return -v
	}
	return v
}

func randomResGraphID() string {
	const chars = "0123456789abcdefghijklmnopqrstuvwxyz"
	var sb strings.Builder
	sb.WriteString("EDITOR_GEN_RESOURCE_REGISTERATION_ID")
	for i := 0; i < 9; i++ {
		sb.WriteByte(chars[rand.Intn(len(chars))])
	}
	return sb.String()
}

// symbolEntries builds the resource enum symbol entries
// (static entries in config order, then scene/ui, then
// details; then key entries in asset order) plus the Res
// graph symbol. Returns nil graph when nothing registered.
func (rg *resourceGen) symbolEntries() (graph map[string]any, enums []map[string]any) {
	if !rg.data.anyRegistered {
		return nil, nil
	}
	enums = []map[string]any{}
	// Static entries: configured types (config order).
	for i := range resConfigs {
		cfg := &resConfigs[i]
		grp := rg.data.group(cfg.id)
		if grp == nil {
			continue
		}
		if rg.data.usePlayerDataV2 && cfg.id == "playerdata" {
			continue
		}
		if !rg.data.usePlayerDataV2 && cfg.id == "pd" {
			continue
		}
		aside, _ := asideFor(cfg.id)
		items := rg.exportItems(cfg, grp)
		enums = append(enums, map[string]any{
			"Name": "ERes" + aside.scriptName, "ID": randomEnumID(true), "Items": itemsToJSON(items),
		})
		rg.g.stat("symbol.resourceEnum", true)
	}
	sceneGrp := rg.data.group(resSceneID)
	uiGrp := rg.data.group("ui")
	if sceneGrp != nil {
		enums = append(enums, map[string]any{
			"Name": "EResScene", "ID": randomEnumID(true), "Items": itemsToJSON(rg.exportSceneItems(sceneGrp)),
		})
		rg.g.stat("symbol.resourceEnum", true)
	}
	// Pre-consume scene file ids before UI exports so the
	// global numbering is prefabs, scenes, then UIs (the
	// order stock snapshots exhibit).
	if sceneGrp != nil {
		for _, c := range sceneGrp.children {
			if len(c.kids) > 0 && c.hasRefer {
				rg.gfileID.get(c.fileID)
			}
		}
	}
	if uiGrp != nil {
		enums = append(enums, map[string]any{
			"Name": "EResUI", "ID": randomEnumID(true), "Items": itemsToJSON(rg.exportUIItems(uiGrp)),
		})
		rg.g.stat("symbol.resourceEnum", true)
	}
	// Detail static entries.
	if sceneGrp != nil {
		for _, c := range sceneGrp.children {
			if c.scriptName == "" {
				continue
			}
			enums = append(enums, map[string]any{
				"Name": "EResScene" + c.scriptName, "ID": randomEnumID(true),
				"Items": itemsToJSON(rg.exportSceneEntityItems(c)),
			})
			rg.g.stat("symbol.resourceEnum", true)
		}
	}
	if uiGrp != nil {
		for _, c := range uiGrp.children {
			if c.scriptName == "" {
				continue
			}
			enums = append(enums, map[string]any{
				"Name": "EResUI" + c.scriptName, "ID": randomEnumID(true),
				"Items": itemsToJSON(rg.exportUIWidgetItems(c)),
			})
			rg.g.stat("symbol.resourceEnum", true)
		}
	}
	// Key entries (asset order).
	for _, grp := range rg.data.exportedGroups() {
		aside, ok := asideFor(grp.id)
		if !ok {
			continue
		}
		enums = append(enums, map[string]any{
			"Name": "EResKey" + aside.scriptName, "ID": randomEnumID(false), "Items": []any{},
		})
		rg.g.stat("symbol.resourceEnum", true)
	}
	for _, det := range []struct {
		grp *resGroup
	}{{sceneGrp}, {uiGrp}} {
		if det.grp == nil || len(det.grp.children) == 0 {
			continue
		}
		for _, c := range det.grp.children {
			if c.scriptName == "" {
				continue
			}
			enums = append(enums, map[string]any{
				"Name": "EResKey" + c.scriptName, "ID": randomEnumID(false), "Items": []any{},
			})
			rg.g.stat("symbol.resourceEnum", true)
		}
	}
	// Res graph symbol.
	props := []map[string]any{}
	for _, grp := range rg.data.exportedGroups() {
		aside, ok := asideFor(grp.id)
		if !ok {
			continue
		}
		props = append(props, map[string]any{"ID": aside.mapID, "Name": aside.scriptName})
	}
	if sceneGrp != nil {
		for _, c := range sceneGrp.children {
			props = append(props, map[string]any{"ID": "Editor_Gen_Resource_Scene_" + c.scriptName, "Name": c.scriptName})
		}
	}
	if uiGrp != nil {
		for _, c := range uiGrp.children {
			props = append(props, map[string]any{"ID": "Editor_Gen_Resource_UI_" + c.scriptName, "Name": c.scriptName})
		}
	}
	graph = map[string]any{
		"ID": randomResGraphID(), "Name": "Res", "Props": props, "Funcs": []map[string]any{},
	}
	rg.g.stat("symbol.resourceGraph", true)
	return graph, enums
}
