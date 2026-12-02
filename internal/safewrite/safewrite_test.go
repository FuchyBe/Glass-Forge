package safewrite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteRestoreUndo(t *testing.T) {
	d := t.TempDir()
	bms := filepath.Join(d, "bms")
	os.MkdirAll(bms, 0o755)
	ini := filepath.Join(bms, "RTTClient.ini")
	cfg := filepath.Join(bms, "Falcon BMS User.cfg")
	newf := filepath.Join(bms, "Glass Forge.key")
	os.WriteFile(ini, []byte("helios"), 0o644)
	os.WriteFile(cfg, []byte("user"), 0o644)

	j, err := Open(filepath.Join(d, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	e1, _ := j.Write(ini, []byte("forge 1"), "RTT")
	j.Write(ini, []byte("forge 2"), "RTT")
	j.Write(cfg, []byte("user+rtt"), "cfg")
	j.Write(newf, []byte("key"), "key")

	// reopen: the journal is on disk
	j, _ = Open(filepath.Join(d, "backups"))
	if len(j.Entries()) != 4 {
		t.Fatalf("entries %d", len(j.Entries()))
	}
	if err := j.Restore(e1.ID); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ini); string(b) != "helios" {
		t.Errorf("restore: %q", b)
	}
	done, err := j.UndoAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 2 {
		t.Errorf("undo %v", done)
	}
	if b, _ := os.ReadFile(cfg); string(b) != "user" {
		t.Errorf("cfg %q", b)
	}
	if _, err := os.Stat(newf); err == nil {
		t.Error("file created by Glass Forge still there")
	}
	if b, _ := os.ReadFile(ini); string(b) != "helios" {
		t.Errorf("ini %q", b)
	}
}
