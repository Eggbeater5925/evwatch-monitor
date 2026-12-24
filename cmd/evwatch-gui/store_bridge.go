package main

import (
	"encoding/json"
	"time"

	"evwatch/internal/store"
)

// GUI persistence: latest snapshot + battery history are in one SQLite file
// shared with the CLI (store.DefaultPath()). This is what makes the phone
// show the last known reading after a restart instead of re-requesting.
func saveSnapshotDB(sn snapshot) {
	st, err := store.Open("")
	if err != nil {
		return
	}
	defer st.Close()
	b, _ := json.Marshal(sn)
	_ = st.SaveLatest("gui_snapshot", time.Now().Unix(), b)
	if sn.XVolt > 0 {
		_ = st.AddBatterySample(store.Sample{TS: time.Now().Unix(), Volt: sn.XVolt, SOC: sn.XSOC, Current: sn.XCurrent,
			ChargeStatus: sn.XChargeStat, BatteryNo: sn.XBatteryNo, Report: sn.XReport, Remain: sn.XRemain, Endurance: sn.XEndurance})
	}
}

func loadSnapshotFromDB() (snapshot, bool) {
	st, err := store.Open("")
	if err != nil {
		return snapshot{}, false
	}
	defer st.Close()
	b, _, ok, err := st.LoadLatest("gui_snapshot")
	if err != nil || !ok {
		return snapshot{}, false
	}
	var sn snapshot
	if json.Unmarshal(b, &sn) != nil || !sn.OK {
		return snapshot{}, false
	}
	recalc(&sn)
	return sn, true
}

func loadHistoryDB(window time.Duration, maxPoints int) []historyPoint {
	st, err := store.Open("")
	if err != nil {
		return nil
	}
	defer st.Close()
	since := time.Now().Add(-window).Unix()
	xs, err := st.BatteryHistory(since, maxPoints)
	if err != nil {
		return nil
	}
	out := make([]historyPoint, 0, len(xs))
	for _, x := range xs {
		out = append(out, historyPoint{TS: x.TS, Volt: x.Volt})
	}
	return out
}

func saveStateDB(key string, v any) {
	st, err := store.Open("")
	if err != nil {
		return
	}
	defer st.Close()
	b, _ := json.Marshal(v)
	_ = st.SaveState(key, b, time.Now().Unix())
}
func loadStateDB(key string, v any) bool {
	st, err := store.Open("")
	if err != nil {
		return false
	}
	defer st.Close()
	b, ok, err := st.LoadState(key)
	if err != nil || !ok {
		return false
	}
	return json.Unmarshal(b, v) == nil
}
