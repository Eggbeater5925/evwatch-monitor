package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"evwatch/internal/store"
)

func cmdDB(args []string) int {
	if len(args) == 0 {
		fmt.Println("usage: evwatch db path|init|stats|import-csv [--battery file]")
		return 2
	}
	switch args[0] {
	case "path":
		fmt.Println(store.DefaultPath())
	case "init":
		st, err := store.Open("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		st.Close()
		fmt.Println("ok:", store.DefaultPath())
	case "stats":
		st, err := store.Open("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer st.Close()
		n, l, _ := st.Stats()
		fmt.Printf("db=%s samples=%d latest=%d\n", st.Path, n, l)
	case "import-csv":
		fs := flag.NewFlagSet("db import-csv", flag.ContinueOnError)
		battery := fs.String("battery", filepath.Join("data", "battery.csv"), "battery.csv path")
		fs.Parse(args[1:])
		st, err := store.Open("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer st.Close()
		n, err := st.ImportBatteryCSV(*battery)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("imported %d rows from %s into %s\n", n, *battery, st.Path)
		if n > 0 {
			seedGuiSnapshot(st, *battery)
		}
	default:
		fmt.Println("usage: evwatch db path|init|stats|import-csv [--battery file]")
		return 2
	}
	return 0
}

// seedGuiSnapshot writes latest.gui_snapshot from the last CSV rows so a fresh
// `db import-csv` also gives the GUI something to show (modern path, no CSV read).
func seedGuiSnapshot(st *store.Store, batteryPath string) {
	h, err := st.BatteryHistory(0, 0)
	if err != nil || len(h) == 0 {
		return
	}
	last := h[len(h)-1]
	xr := time.Unix(last.TS, 0).Format("01-02 15:04:05")
	if rt, e := strconv.ParseInt(strings.TrimSpace(last.Report), 10, 64); e == nil && rt > 0 {
		xr += "（BMS " + time.UnixMilli(rt).Format("15:04:05") + "）"
	}
	snap := map[string]any{"OK": true, "Err": "",
		"XVolt": last.Volt, "XSOC": last.SOC, "XCurrent": last.Current, "XChargeStat": last.ChargeStatus,
		"XRemain": last.Remain, "XEndurance": last.Endurance, "XBatteryNo": last.BatteryNo, "XReport": xr}
	if f, e := os.Open(filepath.Join(filepath.Dir(batteryPath), "tailg.csv")); e == nil {
		defer f.Close()
		rr, _ := csv.NewReader(f).ReadAll()
		if len(rr) > 1 {
			r := rr[len(rr)-1]
			if len(r) >= 5 {
				v, _ := strconv.ParseFloat(strings.TrimSpace(r[1]), 64)
				snap["TVolt"] = v
				snap["TTime"] = r[0]
				snap["TSpec"] = r[4]
				snap["TState"] = r[5]
			}
		}
	}
	b, _ := json.Marshal(snap)
	_ = st.SaveLatest("gui_snapshot", time.Now().Unix(), b)
	fmt.Println("seeded gui_snapshot from last CSV rows")
}
