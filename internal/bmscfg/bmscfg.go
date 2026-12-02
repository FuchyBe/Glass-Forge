// Package bmscfg reads "set <name> <value>" settings from Falcon BMS.cfg and
// Falcon BMS User.cfg (User.cfg wins, later lines win, as in BMS).
package bmscfg

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds the merged settings.
type Config struct {
	vals map[string]string
}

// Load reads both files from dir (User\Config). Missing files are ignored.
func Load(dir string) *Config {
	c := &Config{vals: map[string]string{}}
	c.read(filepath.Join(dir, "Falcon BMS.cfg"))
	c.read(filepath.Join(dir, "Falcon BMS User.cfg"))
	return c
}

func (c *Config) read(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if i := strings.Index(s, "//"); i >= 0 {
			s = strings.TrimSpace(s[:i])
		}
		f := strings.Fields(s)
		if len(f) < 3 || !strings.EqualFold(f[0], "set") {
			continue
		}
		c.vals[strings.ToLower(f[1])] = strings.Trim(strings.Join(f[2:], " "), `"`)
	}
}

// Value returns the raw value of a setting.
func (c *Config) Value(name string) (string, bool) {
	v, ok := c.vals[strings.ToLower(name)]
	return v, ok
}

// Int returns a setting as an int, def if absent or not a number.
func (c *Config) Int(name string, def int) int {
	if v, ok := c.Value(name); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}
