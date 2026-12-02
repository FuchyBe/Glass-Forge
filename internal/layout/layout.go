// Package layout finds the Falcon BMS cockpit layout images (the big
// "Cockpit Layouts" TIFF/PNG sheets of the Docs folder) in the user's BMS
// install and serves them to the browser as cached JPEGs. Nothing of BMS is
// redistributed: images are read from the install and the cache lives in the
// user's own application folder.
package layout

import (
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"glassforge/internal/bmsdir"
	"glassforge/internal/tiffx"
)

// Layout is one cockpit layout image of the BMS install.
type Layout struct {
	ID       string `json:"id"`       // file stem, e.g. "f16a_mlu_be"
	Aircraft string `json:"aircraft"` // "F-16" | "F-15C"
	Name     string `json:"name"`     // human name
	Path     string `json:"-"`
	W        int    `json:"w"`
	H        int    `json:"h"`
}

// names of the known F-16 files, in display order.
var f16Names = []struct{ id, name string }{
	{"f16a_mlu", "F-16A MLU"},
	{"f16a_mlu_be", "F-16A MLU (Belgium)"},
	{"f16c_b30", "F-16C Block 30"},
	{"f16c_b30_gr", "F-16C Block 30 (Greece)"},
	{"f16c_b40", "F-16C Block 40"},
	{"f16c_b40o", "F-16C Block 40 (OCU)"},
	{"f16c_b50", "F-16C Block 50"},
	{"f16c_b50o", "F-16C Block 50 (OCU)"},
}

func isImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".tif", ".tiff", ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

// Find lists the cockpit layouts of the BMS install at bmsBase: F-16 sheets
// (Docs\02 Aircraft Manuals & Checklists\01 F-16\F-16 Cockpit Layouts) first
// in a fixed order, then the F-15C sheet(s). Folder names are matched without
// regard to case. Sizes are read from the file headers only.
func Find(bmsBase string) []Layout {
	if bmsBase == "" {
		return nil
	}
	dirs := map[string]string{} // dir -> aircraft
	man := "02 Aircraft Manuals & Checklists"
	if d := bmsdir.Find(bmsBase, "Docs", man, "01 F-16", "F-16 Cockpit Layouts"); d != "" {
		dirs[d] = "F-16"
	}
	if d := bmsdir.Find(bmsBase, "Docs", man, "02 F-15C", "F-15C Cockpit Layout"); d != "" {
		dirs[d] = "F-15C"
	}
	if len(dirs) < 2 { // numbering or names differ in this install: look around
		if docs := bmsdir.Find(bmsBase, "Docs"); docs != "" {
			walkLayoutDirs(docs, dirs)
		}
	}

	var f16, f15 []Layout
	seen := map[string]bool{}
	for dir, ac := range dirs {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() || !isImage(e.Name()) {
				continue
			}
			id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			key := strings.ToLower(id)
			if seen[key] {
				continue
			}
			p := filepath.Join(dir, e.Name())
			w, h, err := Size(p)
			if err != nil {
				continue
			}
			seen[key] = true
			l := Layout{ID: id, Aircraft: ac, Path: p, W: w, H: h}
			if ac == "F-15C" {
				f15 = append(f15, l)
			} else {
				f16 = append(f16, l)
			}
		}
	}
	rank := func(id string) int {
		for i, n := range f16Names {
			if strings.EqualFold(n.id, id) {
				return i
			}
		}
		return len(f16Names)
	}
	sort.Slice(f16, func(i, j int) bool {
		ri, rj := rank(f16[i].ID), rank(f16[j].ID)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(f16[i].ID) < strings.ToLower(f16[j].ID)
	})
	sort.Slice(f15, func(i, j int) bool { return strings.ToLower(f15[i].ID) < strings.ToLower(f15[j].ID) })
	for i := range f16 {
		f16[i].Name = nameF16(f16[i].ID)
	}
	for i := range f15 {
		f15[i].Name = "F-15C"
		if len(f15) > 1 {
			f15[i].Name = "F-15C (" + f15[i].ID + ")"
		}
	}
	return append(f16, f15...)
}

func nameF16(id string) string {
	for _, n := range f16Names {
		if strings.EqualFold(n.id, id) {
			return n.name
		}
	}
	return "F-16 " + id
}

// walkLayoutDirs adds the folders of root (max 4 levels) whose name contains
// "cockpit layout"; the aircraft comes from the path.
func walkLayoutDirs(root string, dirs map[string]string) {
	rootDepth := strings.Count(filepath.Clean(root), string(filepath.Separator))
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if strings.Count(filepath.Clean(p), string(filepath.Separator))-rootDepth > 4 {
			return filepath.SkipDir
		}
		if !strings.Contains(strings.ToLower(d.Name()), "cockpit layout") {
			return nil
		}
		lp := strings.ToLower(p)
		switch {
		case strings.Contains(lp, "f-15") || strings.Contains(lp, "f15"):
			dirs[p] = "F-15C"
		case strings.Contains(lp, "f-16") || strings.Contains(lp, "f16"):
			dirs[p] = "F-16"
		}
		return filepath.SkipDir
	})
}

// Size reads the pixel size of an image file from its header only.
func Size(path string) (w, h int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tif", ".tiff":
		hd, err := tiffx.ReadHeader(f)
		if err != nil {
			return 0, 0, err
		}
		return hd.Width, hd.Height, nil
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// Load decodes the full image of a layout.
func Load(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tif", ".tiff":
		return tiffx.DecodeReaderAt(f)
	}
	img, _, err := image.Decode(f)
	return img, err
}
