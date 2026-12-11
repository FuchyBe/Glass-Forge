// Package app ties the readers together: it loads a BMS install and runs
// the troubleshoot checks on a key file.
package app

import (
	"path/filepath"

	"glassforge/internal/bmscfg"
	"glassforge/internal/bmsdir"
	"glassforge/internal/catalog"
	"glassforge/internal/check"
	"glassforge/internal/devsort"
	"glassforge/internal/keyassign"
	"glassforge/internal/keyfile"
)

// Result is what the page shows.
type Result struct {
	BMSDir    string        `json:"bmsDir"`
	KeyFiles  []string      `json:"keyFiles"` // base names
	Cockpits  int           `json:"cockpits"`
	Callbacks int           `json:"callbacks"`
	Report    *check.Report `json:"report,omitempty"`
	Error     string        `json:"error,omitempty"`

	// For the server: the catalog and the checked key file.
	Catalog *catalog.Catalog `json:"-"`
	Key     *keyfile.File    `json:"-"`
	KeyPath string           `json:"-"`
	BPD     int              `json:"-"`
	Shift   int              `json:"-"`
}

// Analyze loads base and checks keyName (a base name in User\Config; "" =
// the default key file).
func Analyze(base, keyName string) *Result { return AnalyzeGlass(base, keyName, nil, nil) }

// AnalyzeGlass is Analyze with the commands BMS Glass sends (F-16 list, F-15C
// list; both nil = not read): the report also tells which have no keyboard
// key in the key file and its F-15C twin.
func AnalyzeGlass(base, keyName string, glass16, glass15 []string) *Result {
	res := &Result{BMSDir: base}
	if !bmsdir.IsBMS(base) {
		res.Error = "Falcon BMS not found. Choose the BMS folder (the one that holds User\\Config)."
		return res
	}
	cfgDir := bmsdir.ConfigDir(base)
	files := bmsdir.KeyFiles(base)
	for _, f := range files {
		res.KeyFiles = append(res.KeyFiles, filepath.Base(f))
	}
	keyPath := bmsdir.DefaultKeyFile(base)
	if keyName != "" {
		keyPath = filepath.Join(cfgDir, filepath.Base(keyName))
	}
	if keyPath == "" {
		res.Error = "No .key file in User\\Config."
		return res
	}
	kf, err := keyfile.ReadFile(keyPath)
	if err != nil {
		res.Error = "Cannot read " + filepath.Base(keyPath) + ": " + err.Error()
		return res
	}

	cat := catalog.New()
	cat.AddKeyFile(kf) // families of the checked file first
	for _, f := range files {
		if f == keyPath {
			continue
		}
		if o, err := keyfile.ReadFile(f); err == nil {
			cat.AddKeyFile(o)
		}
	}
	for _, l := range bmsdir.CallbackLists(base) {
		cat.AddList(l)
	}
	ck := bmsdir.Cockpits(base)
	res.Cockpits = len(ck)
	for _, c := range ck {
		if ctrls, err := catalog.Read3DButtons(c.Buttons3D); err == nil {
			for _, ct := range ctrls {
				cat.AddCallbacks(ct.Callbacks)
			}
		}
	}
	res.Callbacks = len(cat.Known)

	devs, _ := devsort.Read(filepath.Join(cfgDir, "DeviceSorting.txt"))
	cfg := bmscfg.Load(cfgDir)
	res.Catalog, res.Key, res.KeyPath = cat, kf, keyPath
	res.BPD, res.Shift = cfg.Int("g_nButtonsPerDevice", 32), cfg.Int("g_nHotasPinkyShiftMagnitude", 256)
	var gi *check.GlassInput
	if len(glass16) > 0 || len(glass15) > 0 {
		gi = &check.GlassInput{F16: glass16, F15: glass15}
		if tp := keyassign.TwinPath(keyPath); tp != "" {
			if t, err := keyfile.ReadFile(tp); err == nil {
				gi.Twin = t
			}
		}
	}
	res.Report = check.Run(check.Input{
		Glass:          gi,
		Key:            kf,
		Devices:        devs,
		ButtonsPerDev:  cfg.Int("g_nButtonsPerDevice", 32),
		ShiftMagnitude: cfg.Int("g_nHotasPinkyShiftMagnitude", 256),
		Catalog:        cat,
	})
	return res
}
