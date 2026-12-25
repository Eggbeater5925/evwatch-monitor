package main

import (
	"os"
	"path/filepath"
	"testing"

	"evwatch/internal/store"
)

func TestExportAndImportBackupZip(t *testing.T) {
	srcDir := t.TempDir()
	cfgSrc := filepath.Join(srcDir, "config.json")
	dbSrc := filepath.Join(srcDir, "evwatch.db")
	ptsSrc := filepath.Join(srcDir, "tailg_strategy_points.json")

	if err := os.WriteFile(cfgSrc, []byte(`{"watch":{"interval_sec":90}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ptsSrc, []byte(`[{"ts":1,"v":54.2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dbSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddBatterySample(store.Sample{TS: 1000, Volt: 65.1, SOC: 80}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	n, err := exportBackupZip(cfgSrc, dbSrc, zipPath)
	if err != nil {
		t.Fatalf("exportBackupZip: %v", err)
	}
	if n != 3 {
		t.Fatalf("expected 3 files exported, got %d", n)
	}

	dstDir := t.TempDir()
	cfgDst := filepath.Join(dstDir, "config.json")
	dbDst := filepath.Join(dstDir, "evwatch.db")
	n2, err := importBackupZip(zipPath, cfgDst, dbDst)
	if err != nil {
		t.Fatalf("importBackupZip: %v", err)
	}
	if n2 != 3 {
		t.Fatalf("expected 3 files imported, got %d", n2)
	}

	gotCfg, _ := os.ReadFile(cfgDst)
	if string(gotCfg) != `{"watch":{"interval_sec":90}}` {
		t.Fatalf("unexpected restored config: %s", gotCfg)
	}
	st2, err := store.Open(dbDst)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	hist, err := st2.BatteryHistory(0, 10)
	if err != nil || len(hist) != 1 || hist[0].Volt != 65.1 {
		t.Fatalf("unexpected restored db history: %v %+v", err, hist)
	}
}
