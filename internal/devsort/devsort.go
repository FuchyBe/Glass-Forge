// Package devsort reads User\Config\DeviceSorting.txt: the order in which
// BMS numbers the DirectX devices (one line per device: GUID "Name").
package devsort

import (
	"bufio"
	"os"
	"strings"
)

// Device is one line of DeviceSorting.txt.
type Device struct {
	GUID string
	Name string
}

// VIDPID returns the USB vendor and product ids encoded in a product GUID
// ({PPPPVVVV-0000-0000-0000-504944564944}), "" if the GUID is not one.
func (d Device) VIDPID() (vid, pid string) {
	g := strings.Trim(strings.ToUpper(d.GUID), "{}")
	if len(g) == 36 && strings.HasSuffix(g, "504944564944") {
		return g[4:8], g[0:4]
	}
	return "", ""
}

// Read parses the file. A missing file returns (nil, nil).
func Read(path string) ([]Device, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Device
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if s == "" || !strings.HasPrefix(s, "{") {
			continue
		}
		d := Device{}
		if i := strings.Index(s, "}"); i > 0 {
			d.GUID = s[:i+1]
			d.Name = strings.Trim(strings.TrimSpace(s[i+1:]), `"`)
		}
		out = append(out, d)
	}
	return out, sc.Err()
}
