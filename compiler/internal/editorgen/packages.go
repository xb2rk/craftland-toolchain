package editorgen

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Per-package library files (stock GenerateEditorLib
// iterates projectModule.RootPackageGFile — the
// Libraries/*.library packages in load order, "ff"
// excluded — generating <pkg>.fcc + a FileSpace per
// package). Load order is official_package.csv order
// first (wehss29x, BA9iBjOL, sQGQ0ldo on current stock),
// then any remaining libraries by filename (stock uses
// directory order, which is not portable). Package ECAD
// graphs are read from the .library zip (manifest.json
// Children UUIDs + files/Assets/**.eca), the same bytes
// the editor extracts into Cache/<pkg>/files.

type pkgLibrary struct {
	name  string
	ecads []ecadFile
}

// stockConfigDir resolves the stock Config directory from
// Options (explicit, or derived beside the description).
func stockConfigDir(opts Options) string {
	if opts.StockConfig != "" {
		return opts.StockConfig
	}
	if opts.Description != "" {
		return filepath.Join(filepath.Dir(filepath.Dir(opts.Description)), "Config")
	}
	return ""
}

// stockLibCandidates are the StreamingAssets webgl roots
// tried for the library index / official package csv.
func stockLibCandidates(opts Options) []string {
	var out []string
	if opts.StockLib != "" {
		out = append(out, opts.StockLib)
	}
	if cfg := stockConfigDir(opts); cfg != "" {
		out = append(out, filepath.Join(filepath.Dir(cfg), "LocalData", "StreamingAssets", "webgl"))
	}
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		out = append(out, filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "StreamingAssets", "webgl"))
	}
	return out
}

func officialPackageOrder(opts Options) []string {
	for _, root := range stockLibCandidates(opts) {
		// <LocalData>/Package/official_package.csv (root
		// is <LocalData>/StreamingAssets/webgl).
		csvPath := filepath.Join(filepath.Dir(filepath.Dir(root)), "Package", "official_package.csv")
		f, err := os.Open(csvPath)
		if err != nil {
			continue
		}
		rows, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil || len(rows) < 3 {
			continue
		}
		var order []string
		for _, r := range rows[2:] {
			// id,type,name,path,import (row 2 is the
			// localized description row).
			if len(r) >= 4 && r[1] == "library" {
				base := strings.TrimSuffix(filepath.Base(r[3]), ".library")
				if base != "" && base != "." {
					order = append(order, base)
				}
			}
		}
		if len(order) > 0 {
			return order
		}
	}
	return []string{"wehss29x", "BA9iBjOL", "sQGQ0ldo"}
}

func enumeratePackages(opts Options) []pkgLibrary {
	libsDir := filepath.Join(opts.ProjectRoot, "Libraries")
	entries, err := os.ReadDir(libsDir)
	if err != nil {
		return nil
	}
	present := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".library") {
			continue
		}
		base := strings.TrimSuffix(name, ".library")
		if base != "ff" && base != "" {
			present[base] = true
		}
	}
	seen := map[string]bool{}
	var order []string
	for _, name := range officialPackageOrder(opts) {
		if present[name] && !seen[name] {
			order = append(order, name)
			seen[name] = true
		}
	}
	var rest []string
	for name := range present {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	order = append(order, rest...)

	var out []pkgLibrary
	for _, name := range order {
		out = append(out, pkgLibrary{
			name:  name,
			ecads: readPackageECADs(filepath.Join(libsDir, name+".library"), name),
		})
	}
	return out
}

type pkgManifestChild struct {
	Name     string             `json:"Name"`
	UUID     string             `json:"UUID"`
	Type     string             `json:"Type"`
	Children []pkgManifestChild `json:"Children"`
}

func readPackageECADs(zipPath, pkg string) []ecadFile {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil
	}
	defer r.Close()

	byRel := map[string]string{}  // manifest Name -> UUID
	byBase := map[string]string{} // basename -> UUID
	var collect func(children []pkgManifestChild)
	collect = func(children []pkgManifestChild) {
		for _, c := range children {
			if c.Type == "eca" && c.UUID != "" {
				byRel[c.Name] = c.UUID
				base := c.Name
				if i := strings.LastIndex(base, "/"); i >= 0 {
					base = base[i+1:]
				}
				if _, dup := byBase[base]; !dup {
					byBase[base] = c.UUID
				}
			}
			collect(c.Children)
		}
	}
	for _, f := range r.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, oerr := f.Open()
		if oerr != nil {
			continue
		}
		data, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil {
			continue
		}
		var man struct {
			Children []pkgManifestChild `json:"Children"`
		}
		if json.Unmarshal(data, &man) == nil {
			collect(man.Children)
		}
	}

	var out []ecadFile
	for _, f := range r.File {
		// Library zips written on Windows may use
		// backslash entry names.
		entryName := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().IsDir() || !strings.HasPrefix(entryName, "files/Assets/") || !strings.HasSuffix(entryName, ".eca") {
			continue
		}
		rel := strings.TrimPrefix(entryName, "files/Assets/")
		uuid, ok := byRel[rel]
		if !ok {
			base := rel
			if i := strings.LastIndex(base, "/"); i >= 0 {
				base = base[i+1:]
			}
			uuid, ok = byBase[base]
		}
		if !ok {
			continue
		}
		rc, oerr := f.Open()
		if oerr != nil {
			continue
		}
		data, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil {
			continue
		}
		doc, derr := loadAssetBytes(data)
		if derr != nil {
			continue
		}
		parsed, pok := parseECAAsset(doc)
		if !pok {
			continue
		}
		parsed.DisplayPath = pkg + "://" + rel
		parsed.FileID = uuid
		parsed.GraphID = pkg + "." + uuid
		out = append(out, *parsed)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayPath < out[j].DisplayPath })
	return out
}
