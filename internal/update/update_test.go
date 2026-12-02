package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		w    int
	}{{"0.1.0", "0.1.0", 0}, {"0.2.0", "0.1.9", 1}, {"0.1.0-beta", "0.1.0", -1}, {"v1.0", "1.0.0", 0}, {"0.1.0-beta.2", "0.1.0-beta.1", 1}, {"0.10.0", "0.9.0", 1},
		// semver §11: numeric pre-release identifiers compare as numbers
		{"1.0.0-beta.9", "1.0.0-beta.10", -1}, {"1.0.0-beta.10", "1.0.0-beta.9", 1}, {"1.0.0-beta.10", "1.0.0-beta.4", 1},
		{"1.0.0-beta.10", "1.0.0-rc.1", -1}, {"1.0.0-beta.12", "1.0.0-rc.1", -1}, {"1.0.0-rc.1", "1.0.0", -1}, {"1.0.0-rc.3", "1.0.0", -1},
		{"0.9.25", "1.0.0-beta.1", -1}, {"1.0.0-beta.1", "0.9.25", 1}, {"1.0.0-beta", "1.0.0-beta.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1}, {"1.0.0-beta.2", "1.0.0-beta.11", -1}, {"1.0.0+build.7", "1.0.0", 0},
		{"1.0.0-beta.4+abc", "1.0.0-beta.4", 0}, {"0.9.20-beta", "0.9.19-beta", 1}}
	for _, c := range cases {
		if g := Compare(c.a, c.b); g != c.w {
			t.Errorf("%s vs %s = %d", c.a, c.b, g)
		}
	}
}

// TestCompareOrder: an ordered list stays ordered pairwise (beta.9 < beta.10 < rc.1 < final).
func TestCompareOrder(t *testing.T) {
	order := []string{"0.9.25", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta", "1.0.0-beta.1", "1.0.0-beta.2", "1.0.0-beta.9",
		"1.0.0-beta.10", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0-rc.2", "1.0.0", "1.0.1-beta.1", "1.0.1", "1.10.0"}
	for i := range order {
		for j := range order {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if g := Compare(order[i], order[j]); g != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", order[i], order[j], g, want)
			}
		}
	}
}

func TestSecureURL(t *testing.T) {
	for u, want := range map[string]bool{
		"https://raw.githubusercontent.com/x/y/main/beta.json": true,
		"http://127.0.0.1:1234/m.json":                         true,
		"http://localhost:8/m.json":                            true,
		"http://[::1]:8/m.json":                                true,
		"http://localhost.evil.com/m.json":                     false,
		"http://127.0.0.1.nip.io/m.json":                       false,
		"http://example.com/m.json":                            false,
		"ftp://127.0.0.1/m.json":                               false,
		"":                                                     false,
	} {
		if g := secureURL(u); g != want {
			t.Errorf("secureURL(%q) = %v", u, g)
		}
	}
}

// testKey makes a fresh test key the only trusted one for the duration of
// t (the project's real keys are never needed by the tests).
func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := trustedKeys
	trustedKeys = []string{hex.EncodeToString(pk)}
	t.Cleanup(func() { trustedKeys = old })
	return sk
}

// sigFile is the content of a .sig file for data, as tools/signkey writes it.
func sigFile(sk ed25519.PrivateKey, data string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(sk, []byte(data))) + "\n"
}

func TestCheckDownloadSwap(t *testing.T) {
	sk := testKey(t)
	payload := []byte("new exe")
	sum := sha256.Sum256(payload)
	var srv *httptest.Server
	manifest := func() string {
		return fmt.Sprintf(`{"version":"0.2.0","url":"%s/bin","sha256":"%s","notes":"n"}`, srv.URL, hex.EncodeToString(sum[:]))
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m.json":
			fmt.Fprint(w, manifest())
		case "/m.json.sig":
			fmt.Fprint(w, sigFile(sk, manifest()))
		default:
			w.Write(payload)
		}
	}))
	defer srv.Close()
	res, err := Check(context.Background(), srv.URL+"/m.json", "0.1.0-beta")
	if err != nil || !res.Available || res.Latest != "0.2.0" {
		t.Fatalf("%+v %v", res, err)
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := Download(context.Background(), *res.Manifest, exe+".new"); err != nil {
		t.Fatal(err)
	}
	if err := Swap(exe, exe+".new"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	o, _ := os.ReadFile(exe + ".old")
	if string(b) != "new exe" || string(o) != "old" {
		t.Fatal("swap failed")
	}
	bad := *res.Manifest
	bad.SHA256 = hex.EncodeToString(make([]byte, 32))
	if Download(context.Background(), bad, filepath.Join(dir, "x")) == nil {
		t.Fatal("bad sha accepted")
	}
}

func TestManifestSetupFields(t *testing.T) {
	sk := testKey(t)
	setup := []byte("setup bytes")
	sum := sha256.Sum256(setup)
	var srv *httptest.Server
	manifests := func() map[string]string {
		return map[string]string{
			"/old.json": fmt.Sprintf(`{"version":"0.4.0","url":"%s/exe","sha256":"%s","notes":""}`, srv.URL, hex.EncodeToString(sum[:])),
			"/new.json": fmt.Sprintf(`{"version":"0.4.0","url":"%s/exe","sha256":"%s","setup_url":"%s/setup","setup_sha256":"%s","notes":""}`,
				srv.URL, hex.EncodeToString(sum[:]), srv.URL, hex.EncodeToString(sum[:])),
		}
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ms := manifests()
		if m, ok := ms[r.URL.Path]; ok {
			fmt.Fprint(w, m)
		} else if m, ok := ms[strings.TrimSuffix(r.URL.Path, ".sig")]; ok {
			fmt.Fprint(w, sigFile(sk, m))
		} else {
			w.Write(setup)
		}
	}))
	defer srv.Close()
	old, err := Check(context.Background(), srv.URL+"/old.json", "0.3.0-beta")
	if err != nil || old.Manifest.HasSetup() {
		t.Fatalf("old manifest: %+v %v", old.Manifest, err)
	}
	if DownloadSetup(context.Background(), *old.Manifest, filepath.Join(t.TempDir(), "s.exe")) == nil {
		t.Fatal("setup download without setup_url accepted")
	}
	res, err := Check(context.Background(), srv.URL+"/new.json", "0.3.0-beta")
	if err != nil || !res.Manifest.HasSetup() || res.Manifest.SetupURL != srv.URL+"/setup" {
		t.Fatalf("new manifest: %+v %v", res.Manifest, err)
	}
	dst := filepath.Join(t.TempDir(), "s.exe")
	if err := DownloadSetup(context.Background(), *res.Manifest, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != string(setup) {
		t.Fatal("content")
	}
	bad := *res.Manifest
	bad.SetupSHA256 = hex.EncodeToString(make([]byte, 32))
	if DownloadSetup(context.Background(), bad, dst) == nil {
		t.Fatal("bad setup sha accepted")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("unverified setup left on disk")
	}
	if safeName("0.4.0-beta") != "0.4.0-beta" || safeName(`..\x`) != ".._x" {
		t.Fatal("safeName")
	}
}

func TestSinceChangelog(t *testing.T) {
	m := Manifest{Version: "1.0.0-beta.5", Date: "2026-11-22", Notes: "five", Changelog: []Entry{
		{Version: "1.0.0-beta.5", Date: "2026-11-22", Notes: "five"},
		{Version: "1.0.0-beta.4", Notes: "four"},
		{Version: "1.0.0-beta.3", Notes: "three"},
		{Version: "1.0.0-beta.2", Notes: "two"},
	}}
	vers := func(es []Entry) string {
		s := ""
		for _, e := range es {
			s += e.Version[len("1.0.0-beta."):] + " "
		}
		return s
	}
	// installed beta.4: only the new one (the installed one is not repeated)
	if got := vers(m.Since("1.0.0-beta.4")); got != "5 " {
		t.Errorf("from beta.4: %q", got)
	}
	// installed beta.2: every release between, newest first as the manifest lists them
	if got := vers(m.Since("1.0.0-beta.2")); got != "5 4 3 " {
		t.Errorf("from beta.2: %q", got)
	}
	// already at the latest: nothing
	if got := m.Since("1.0.0-beta.5"); len(got) != 0 {
		t.Errorf("from beta.5: %v", got)
	}
	// duplicates of a version are listed once
	m.Changelog = append(m.Changelog, Entry{Version: "1.0.0-beta.4", Notes: "again"})
	if got := vers(m.Since("1.0.0-beta.3")); got != "5 4 " {
		t.Errorf("duplicates: %q", got)
	}
	// old server: no changelog, the latest notes alone
	old := Manifest{Version: "1.0.0-beta.5", Notes: "five"}
	if got := old.Since("1.0.0-beta.4"); len(got) != 1 || got[0].Notes != "five" {
		t.Errorf("no changelog: %v", got)
	}
	if got := old.Since("1.0.0-beta.5"); len(got) != 0 {
		t.Errorf("no changelog, up to date: %v", got)
	}
}

// TestSignedManifest: only a manifest signed by a trusted key is accepted;
// a modified manifest, a missing or foreign signature are refused before
// any field is used, and an unverified Manifest cannot be downloaded.
func TestSignedManifest(t *testing.T) {
	sk := testKey(t)
	_, foreign, _ := ed25519.GenerateKey(rand.Reader)
	payload := []byte("new exe")
	sum := sha256.Sum256(payload)
	var srv *httptest.Server
	body := func() string {
		return fmt.Sprintf("{\n  \"version\": \"9.0.0\",\n  \"url\": \"%s/bin\",\n  \"sha256\": \"%s\",\n  \"setup_url\": \"%s/evil\",\n  \"notes\": \"é n\"\n}\n",
			srv.URL, hex.EncodeToString(sum[:]), srv.URL)
	}
	var serve func(path string) (string, int)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bin" {
			w.Write(payload)
			return
		}
		s, code := serve(r.URL.Path)
		w.WriteHeader(code)
		fmt.Fprint(w, s)
	}))
	defer srv.Close()
	check := func() (CheckResult, error) { return Check(context.Background(), srv.URL+"/beta.json", "1.0.0-beta.7") }

	// valid signature: accepted, downloadable
	serve = func(p string) (string, int) {
		if p == "/beta.json.sig" {
			return sigFile(sk, body()), 200
		}
		return body(), 200
	}
	res, err := check()
	if err != nil || !res.Available || res.Latest != "9.0.0" {
		t.Fatalf("signed manifest refused: %+v %v", res, err)
	}
	if err := Download(context.Background(), *res.Manifest, filepath.Join(t.TempDir(), "x")); err != nil {
		t.Fatalf("download of a verified manifest: %v", err)
	}

	// altered manifest (one byte, or re-indented), old signature: refused
	for _, alt := range []func(string) string{
		func(s string) string { return strings.Replace(s, "9.0.0", "9.0.1", 1) },
		func(s string) string { return strings.ReplaceAll(s, "\n  ", "\n ") },
		func(s string) string { return strings.TrimSuffix(s, "\n") },
	} {
		serve = func(p string) (string, int) {
			if p == "/beta.json.sig" {
				return sigFile(sk, body()), 200
			}
			return alt(body()), 200
		}
		if res, err := check(); !errors.Is(err, errBadSig) || res.Manifest != nil || res.Latest != "" || res.Manual != "" {
			t.Errorf("altered manifest: %+v %v", res, err)
		}
	}

	// missing signature (404), empty, garbage, foreign key: refused
	for name, sig := range map[string]func() (string, int){
		"missing": func() (string, int) { return "not found", 404 },
		"empty":   func() (string, int) { return "", 200 },
		"garbage": func() (string, int) { return "not base64 !", 200 },
		"short":   func() (string, int) { return base64.StdEncoding.EncodeToString([]byte("short")), 200 },
		"foreign": func() (string, int) { return sigFile(foreign, body()), 200 },
	} {
		serve = func(p string) (string, int) {
			if p == "/beta.json.sig" {
				return sig()
			}
			return body(), 200
		}
		res, err := check()
		want := errBadSig
		if name == "missing" {
			want = errUnsigned
		}
		if !errors.Is(err, want) || res.Manifest != nil || res.Available {
			t.Errorf("%s signature: %+v %v", name, res, err)
		}
	}

	// a Manifest not verified by Check cannot be downloaded or staged
	hand := Manifest{Version: "9.0.0", URL: srv.URL + "/bin", SHA256: hex.EncodeToString(sum[:]),
		SetupURL: srv.URL + "/bin", SetupSHA256: hex.EncodeToString(sum[:])}
	dst := filepath.Join(t.TempDir(), "y")
	if Download(context.Background(), hand, dst) == nil || DownloadSetup(context.Background(), hand, dst) == nil {
		t.Error("unverified manifest downloaded")
	}
	if _, err := Stage(context.Background(), hand, "setup", nil); err == nil {
		t.Error("unverified manifest staged")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("file written for an unverified manifest")
	}
}

// TestEmbeddedKeys: the project keys are valid, distinct, and do not
// accept a signature made by another key.
func TestEmbeddedKeys(t *testing.T) {
	for _, k := range []string{PublicKey, BackupPublicKey} {
		if b, err := hex.DecodeString(k); err != nil || len(b) != ed25519.PublicKeySize {
			t.Errorf("bad embedded key %q", k)
		}
	}
	if PublicKey == BackupPublicKey {
		t.Error("main and backup keys are the same")
	}
	_, sk, _ := ed25519.GenerateKey(rand.Reader)
	if VerifySignature([]byte("{}"), []byte(sigFile(sk, "{}")), nil) == nil {
		t.Error("embedded keys accept a foreign signature")
	}
	if u, _ := sigURL("https://raw.githubusercontent.com/o/r/main/beta.json"); u != "https://raw.githubusercontent.com/o/r/main/beta.json.sig" {
		t.Errorf("sigURL: %s", u)
	}
	if u, _ := sigURL("http://127.0.0.1:8/m.json?x=1"); u != "http://127.0.0.1:8/m.json.sig?x=1" {
		t.Errorf("sigURL with query: %s", u)
	}
}
