package layout

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Handler serves the cockpit layouts of the BMS install returned by base():
//
//	GET ?list=1             JSON list of layouts ({id, aircraft, name, w, h})
//	GET ?id=<id>&scale=1|2|4  the JPEG at 1/scale size (default 1); 404 for an unknown id
//
// Images carry Cache-Control: max-age=86400 and an ETag.
func Handler(c *Cache, base func() string) http.Handler {
	var (
		mu     sync.Mutex
		cached []Layout
		cBase  string
		cAt    time.Time
	)
	list := func(fresh bool) []Layout {
		b := base()
		mu.Lock()
		defer mu.Unlock()
		if fresh || b != cBase || time.Since(cAt) > 10*time.Second {
			cached, cBase, cAt = Find(b), b, time.Now()
		}
		return cached
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		if q.Get("list") != "" && q.Get("list") != "0" {
			ls := list(true)
			if ls == nil {
				ls = []Layout{}
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			json.NewEncoder(w).Encode(ls)
			return
		}
		id := q.Get("id")
		scale := 1
		if s := q.Get("scale"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || !validScale(n) {
				http.Error(w, "scale must be 1, 2 or 4", http.StatusBadRequest)
				return
			}
			scale = n
		}
		var found *Layout
		for _, l := range list(false) {
			if id != "" && strings.EqualFold(l.ID, id) {
				l := l
				found = &l
				break
			}
		}
		if found == nil {
			http.NotFound(w, r)
			return
		}
		p, err := c.Image(*found, scale)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f, err := os.Open(p)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		name := strings.TrimSuffix(filepath.Base(p), ".jpg")
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Header().Set("ETag", `"`+name+`"`)
		http.ServeContent(w, r, "", st.ModTime(), f)
	})
}
