// Package update implements the self-update: a JSON manifest
// {version,url,sha256,setup_url,setup_sha256,notes,date,changelog}. The
// admin runs it in three steps (Stage: download + verify with progress,
// Install, Restart); Apply does all of them at once. The portable exe
// downloads the new exe next to itself, verifies it, swaps it in and
// restarts; an installed copy downloads the setup, verifies it and runs it
// silently (/S), the setup restarting Glass Forge when done.
//
// # Signed manifests (since 1.0.0-beta.7)
//
// The SHA-256 of the manifest only protect the download; the manifest itself
// is authenticated by a detached Ed25519 signature:
//
//   - signed bytes: the manifest file EXACTLY as written by tools/release.sh
//     and served over HTTP (e.g. beta.json, every byte, final "\n" included).
//     No canonicalisation, no field removed: re-indenting or re-encoding the
//     file invalidates the signature, so it must be published untouched
//     (no CRLF conversion);
//   - signature: <manifest URL>.sig next to it (beta.json.sig), containing
//     the base64 (standard alphabet, padded) of the 64-byte Ed25519
//     signature; surrounding white space is ignored;
//   - keys: the manifest is accepted when one of trustedKeys (public keys
//     embedded below, hex) verifies it. A second, offline backup key lets
//     a release signed by it replace a lost or compromised main key
//     (docs/signature-mises-a-jour.md).
//
// Check refuses a manifest without a valid signature (missing .sig: errUnsigned,
// wrong signature: errBadSig) before reading any field, so neither its
// version, its notes nor its manual download link reach the user; Download,
// DownloadSetup, Stage and Apply refuse a manifest that Check did not verify.
// The JSON format is unchanged: copies up to 1.0.0-beta.6 ignore the .sig.
// Keys and signatures: go run ./tools/signkey (-gen, -sign, -verify).
package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Manifest describes the latest release.
type Manifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	// SetupURL / SetupSHA256 point at the installer (Glass-Forge-Setup-x.exe),
	// used by installed copies. Optional: older manifests only have url.
	SetupURL    string `json:"setup_url,omitempty"`
	SetupSHA256 string `json:"setup_sha256,omitempty"`
	Notes       string `json:"notes"`
	Date        string `json:"date,omitempty"`
	// Changelog: previous releases, newest first (the current one included).
	Changelog []Entry `json:"changelog,omitempty"`
	// verified: set by Check once the signature is valid; required to
	// download (a Manifest built by hand cannot be installed).
	verified bool
}

// Public keys (Ed25519, hex) of the project, generated with tools/signkey.
const (
	// PublicKey: main key, generated 2026-12-02; its private key signs
	// every release (/home/claude/glass-forge-signing.key, never in a repo).
	PublicKey = "d03b911762551825892d670a1e2e9a24cde6985e15ba8d9b632bc648235f2741"
	// BackupPublicKey: backup key, generated 2026-12-02; its private key is
	// kept offline and only used to replace a lost or compromised main key.
	BackupPublicKey = "ff297d94ef78e2c1e3bf86602c8e18cdeb1072550f1a087a88f0a8ae60c619ed"
)

// trustedKeys are the keys accepted for manifest signatures (tests replace it).
var trustedKeys = []string{PublicKey, BackupPublicKey}

var (
	errUnsigned = errors.New("unsigned manifest: update refused")
	errBadSig   = errors.New("invalid manifest signature: update refused")
)

// VerifySignature checks sig (base64 of an Ed25519 signature, the content
// of a .sig file) against the exact bytes of manifest, with the public keys
// keys (hex), or the embedded trustedKeys when keys is nil.
func VerifySignature(manifest, sig []byte, keys []string) error {
	if keys == nil {
		keys = trustedKeys
	}
	raw, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return errBadSig
	}
	for _, k := range keys {
		pk, err := hex.DecodeString(k)
		if err != nil || len(pk) != ed25519.PublicKeySize {
			continue
		}
		if ed25519.Verify(ed25519.PublicKey(pk), manifest, raw) {
			return nil
		}
	}
	return errBadSig
}

// sigURL is the address of the signature of manifestURL (<path>.sig).
func sigURL(manifestURL string) (string, error) {
	p, err := url.Parse(strings.TrimSpace(manifestURL))
	if err != nil {
		return "", err
	}
	p.Path += ".sig"
	p.RawPath = ""
	return p.String(), nil
}

// fetchSig downloads the detached signature of manifestURL; a missing file
// (any HTTP error) is errUnsigned.
func fetchSig(ctx context.Context, manifestURL string) ([]byte, error) {
	su, err := sigURL(manifestURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", su, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		log.Printf("update: signature %s : HTTP %d", su, resp.StatusCode)
		return nil, errUnsigned
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<10))
}

// Entry is one release of the changelog.
type Entry struct {
	Version string `json:"version"`
	Date    string `json:"date,omitempty"`
	Notes   string `json:"notes"`
}

// Since returns the releases newer than current, newest first. Manifests
// without a changelog give the latest release only.
func (m Manifest) Since(current string) []Entry {
	all := m.Changelog
	if len(all) == 0 || all[0].Version != m.Version {
		all = append([]Entry{{Version: m.Version, Date: m.Date, Notes: m.Notes}}, all...)
	}
	out := []Entry{}
	seen := map[string]bool{}
	for _, e := range all {
		if seen[e.Version] || (current != "dev" && Compare(e.Version, current) <= 0) {
			continue
		}
		seen[e.Version] = true
		out = append(out, e)
	}
	return out
}

// HasSetup reports whether the manifest offers a usable installer.
func (m Manifest) HasSetup() bool { return m.SetupURL != "" && len(m.SetupSHA256) == 64 }

// CheckResult is returned by /api/update/check.
type CheckResult struct {
	Enabled   bool    `json:"enabled"`
	Current   string  `json:"current"`
	Latest    string  `json:"latest,omitempty"`
	Available bool    `json:"available"`
	Notes     string  `json:"notes,omitempty"`
	Changelog []Entry `json:"changelog,omitempty"`
	// Manual: installer (or exe) to download by hand when the automatic
	// update fails.
	Manual   string    `json:"manual,omitempty"`
	Manifest *Manifest `json:"-"`
}

var client = &http.Client{Timeout: 60 * time.Second}

// dlClient downloads the update files: no global timeout (the caller's
// context limits it), a slow connection must not cut a 12 MB installer.
var dlClient = &http.Client{}

// Compare compares semver-ish versions ("1.2.3-beta.4"); returns -1, 0, 1.
// A pre-release sorts before the same version without one, and pre-release
// identifiers are compared one by one as semver §11 says: numeric ones as
// numbers (beta.9 < beta.10), others as text, numeric before text, fewer
// identifiers first when all the others are equal (beta < beta.1 < rc.1).
// Build metadata ("+...") is ignored.
func Compare(a, b string) int {
	pa, sa := split(a)
	pb, sb := split(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case sa == sb:
		return 0
	case sa == "":
		return 1
	case sb == "":
		return -1
	}
	return comparePre(sa, sb)
}

// comparePre compares two non-empty pre-release strings (semver §11.4).
func comparePre(a, b string) int {
	ia, ib := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		x, y := ia[i], ib[i]
		nx, ex := strconv.ParseUint(x, 10, 64)
		ny, ey := strconv.ParseUint(y, 10, 64)
		switch {
		case ex == nil && ey == nil:
			if nx != ny {
				if nx < ny {
					return -1
				}
				return 1
			}
		case ex == nil: // numeric < alphanumeric
			return -1
		case ey == nil:
			return 1
		case x != y:
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ia) < len(ib):
		return -1
	case len(ia) > len(ib):
		return 1
	}
	return 0
}

func split(v string) ([]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i] // build metadata
	}
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, pre = v[:i], v[i+1:]
	}
	var nums []int
	for _, p := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(p)
		nums = append(nums, n)
	}
	return nums, pre
}

// Check downloads the manifest and compares it with current.
func Check(ctx context.Context, manifestURL, current string) (CheckResult, error) {
	res := CheckResult{Enabled: true, Current: current}
	if manifestURL == "" {
		return res, errors.New("manifest URL not set")
	}
	if !secureURL(manifestURL) {
		return CheckResult{}, fmt.Errorf("manifest URL is not https")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", manifestURL, nil)
	if err != nil {
		return res, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return res, fmt.Errorf("manifest: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return res, err
	}
	// The signature is checked before anything of the manifest is used.
	sig, err := fetchSig(ctx, manifestURL)
	if err != nil {
		log.Printf("update: %s : %v", manifestURL, err)
		return res, err
	}
	if err := VerifySignature(body, sig, nil); err != nil {
		log.Printf("update: %s : %v", manifestURL, err)
		return res, err
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return res, fmt.Errorf("invalid manifest: %w", err)
	}
	m.verified = true
	res.Latest, res.Notes, res.Manifest = m.Version, m.Notes, &m
	res.Manual = m.SetupURL
	if res.Manual == "" {
		res.Manual = m.URL
	}
	res.Changelog = m.Since(current)
	res.Available = current == "dev" || Compare(m.Version, current) > 0
	if current == "dev" {
		res.Available = false // never auto-update dev builds
	}
	return res, nil
}

// Progress receives the bytes downloaded so far and the total (-1 if unknown).
type Progress func(done, total int64)

// Download fetches m.URL to dst and verifies its SHA-256.
func Download(ctx context.Context, m Manifest, dst string) error {
	if !m.verified {
		return errUnsigned
	}
	return fetchVerified(ctx, m.URL, m.SHA256, dst, nil)
}

// DownloadSetup fetches m.SetupURL to dst and verifies its SHA-256.
func DownloadSetup(ctx context.Context, m Manifest, dst string) error {
	if !m.verified {
		return errUnsigned
	}
	if !m.HasSetup() {
		return errors.New("manifest without installer (setup_url/setup_sha256)")
	}
	return fetchVerified(ctx, m.SetupURL, m.SetupSHA256, dst, nil)
}

type progressWriter struct {
	done, total int64
	fn          Progress
	last        time.Time
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if now := time.Now(); now.Sub(p.last) > 100*time.Millisecond {
		p.last = now
		p.fn(p.done, p.total)
	}
	return len(b), nil
}

func fetchVerified(ctx context.Context, url, sum, dst string, progress Progress) error {
	if url == "" || len(sum) != 64 {
		return errors.New("incomplete manifest (url/sha256)")
	}
	if !secureURL(url) {
		return errors.New("download URL is not https")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	resp, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	h := sha256.New()
	var w io.Writer = io.MultiWriter(f, h)
	var pw *progressWriter
	if progress != nil {
		pw = &progressWriter{total: resp.ContentLength, fn: progress}
		w = io.MultiWriter(f, h, pw)
		progress(0, resp.ContentLength)
	}
	_, err = io.Copy(w, io.LimitReader(resp.Body, 512<<20))
	if pw != nil && err == nil {
		progress(pw.done, pw.done)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		os.Remove(dst)
		return fmt.Errorf("sha256 incorrect (%s)", got)
	}
	return nil
}

// Swap replaces exe by newPath, keeping the running binary as exe.old
// (Windows allows renaming a running exe, not overwriting it).
func Swap(exe, newPath string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(newPath, exe); err != nil {
		os.Rename(old, exe) // roll back
		return err
	}
	return nil
}

// SetupArgs are the installer arguments for an unattended update: silent,
// then restart Glass Forge.
var SetupArgs = []string{"/S", "/LAUNCH"}

// Apply downloads, verifies and installs the update. Installed copies
// (installed=true) run the setup silently when the manifest has one; the
// portable exe is swapped in place and restarted with the same arguments.
// exit is called to stop the current process.
func Apply(ctx context.Context, m Manifest, installed bool, exit func()) error {
	if installed && m.HasSetup() {
		return applySetup(ctx, m, exit)
	}
	return applySwap(ctx, m, exit)
}

func applySetup(ctx context.Context, m Manifest, exit func()) error {
	dir := filepath.Join(os.TempDir(), "Glass-Forge-update")
	tempInUse.Store(true)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, "Glass-Forge-Setup-"+safeName(m.Version)+".exe")
	if err := DownloadSetup(ctx, m, dst); err != nil {
		return err
	}
	if err := LaunchSetup(dst, SetupArgs); err != nil {
		return fmt.Errorf("starting the installer : %w", err)
	}
	go func() {
		// The setup closes Glass Forge itself if it is still running.
		time.Sleep(500 * time.Millisecond)
		exit()
	}()
	return nil
}

// safeName keeps a version string usable in a file name.
func safeName(v string) string {
	b := []byte(v)
	for i, c := range b {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '.' || c == '-') {
			b[i] = '_'
		}
	}
	if len(b) == 0 {
		return "new"
	}
	return string(b)
}

func applySwap(ctx context.Context, m Manifest, exit func()) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	tmp := exe + ".new"
	if err := Download(ctx, m, tmp); err != nil {
		return err
	}
	if err := Swap(exe, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	cmd := exec.Command(exe, append(os.Args[1:], "--no-browser")...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		exit()
	}()
	return nil
}

// ---- staged update (admin: download, install, restart) ----

// Mode is how an update is installed: "setup" (installed copy: the
// installer runs silently and restarts Glass Forge itself) or "swap" (portable
// exe replaced in place, then restarted).
func Mode(m Manifest, installed bool) string {
	if installed && m.HasSetup() {
		return "setup"
	}
	return "swap"
}

// Stage downloads and verifies the update for mode, reporting progress, and
// returns the path of the verified file.
func Stage(ctx context.Context, m Manifest, mode string, progress Progress) (string, error) {
	if !m.verified {
		return "", errUnsigned
	}
	if mode == "setup" {
		dir := filepath.Join(os.TempDir(), "Glass-Forge-update")
		tempInUse.Store(true)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		dst := filepath.Join(dir, "Glass-Forge-Setup-"+safeName(m.Version)+".exe")
		return dst, fetchVerified(ctx, m.SetupURL, m.SetupSHA256, dst, progress)
	}
	exe, err := exePath()
	if err != nil {
		return "", err
	}
	dst := exe + ".new"
	if err := fetchVerified(ctx, m.URL, m.SHA256, dst, progress); err != nil {
		return dst, err
	}
	return dst, os.Chmod(dst, 0o755) // runnable after the swap (non-Windows)
}

// Install installs a staged file. "setup": runs the installer silently (it
// closes and restarts Glass Forge), then calls exit. "swap": replaces the exe;
// the new version runs after Restart.
func Install(mode, path string, exit func()) error {
	if mode == "setup" {
		log.Printf("update: starting the installer %s %v", path, SetupArgs)
		if err := LaunchSetup(path, SetupArgs); err != nil {
			log.Printf("update: installer not started : %v", err)
			return fmt.Errorf("starting the installer : %w", err)
		}
		log.Printf("update: installer started, Glass Forge stops")
		go func() {
			time.Sleep(500 * time.Millisecond)
			exit()
			// the installer replaces the exe only once this process is gone:
			// never stay alive if the normal shutdown hangs
			time.Sleep(6 * time.Second)
			log.Printf("update: forced exit")
			os.Exit(0)
		}()
		return nil
	}
	exe, err := exePath()
	if err != nil {
		return err
	}
	if err := Swap(exe, path); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// Restart starts the (new) exe with the same arguments and calls exit.
func Restart(exit func()) error {
	exe, err := exePath()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, append(withoutArg(os.Args[1:], "--no-browser"), "--no-browser")...)
	cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		exit()
	}()
	return nil
}

func withoutArg(args []string, a string) []string {
	out := []string{}
	for _, x := range args {
		if x != a {
			out = append(out, x)
		}
	}
	return out
}

// startExe is the exe path seen at start-up: after the swap renames the
// running exe to .old, os.Executable may follow it (Linux /proc/self/exe),
// and Restart must start the new file at the original path.
var startExe, startExeErr = resolveExe()

func exePath() (string, error) { return startExe, startExeErr }

func resolveExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe, nil
}

// tempInUse: an update was downloaded into the temporary folder by this run (CleanupOld must not empty it).
var tempInUse atomic.Bool

// CleanupOld removes <exe>.old left by a previous update (retries briefly,
// the old process may still be exiting) and downloaded installers.
func CleanupOld() {
	go func() {
		// The setup that just restarted us may still be running: wait.
		time.Sleep(30 * time.Second)
		// An update downloaded since the start lives in that folder: leave it. Without this, an update asked
		// for in the first 30 s lost its installer between "téléchargé et vérifié" and its launch ("The
		// directory name is invalid", seen on 21/11 and 30/11/2026); the second try worked.
		if tempInUse.Load() {
			return
		}
		os.RemoveAll(filepath.Join(os.TempDir(), "Glass-Forge-update"))
	}()
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := exe + ".old"
	if _, err := os.Stat(old); err != nil {
		return
	}
	go func() {
		for i := 0; i < 20; i++ {
			if os.Remove(old) == nil {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	}()
}

// secureURL accepts https URLs, and plain http only for a loopback host
// (tests). The host is parsed: "http://localhost.evil.com" is refused.
func secureURL(u string) bool {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Host == "" {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "https":
		return true
	case "http":
		h := p.Hostname()
		if strings.EqualFold(h, "localhost") {
			return true
		}
		ip := net.ParseIP(h)
		return ip != nil && ip.IsLoopback()
	}
	return false
}
