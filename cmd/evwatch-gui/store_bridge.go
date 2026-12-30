package main

import (
	"encoding/json"
	"time"

	"evwatch/internal/core"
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
		ts := time.Now().Unix()
		if sn.XUploadUnix > 0 {
			ts = sn.XUploadUnix // cloud snapshot time; same uploadtime upserts one history point
		}
		_ = st.AddBatterySample(store.Sample{TS: ts, Volt: sn.XVolt, SOC: sn.XSOC, Current: sn.XCurrent,
			ChargeStatus: sn.XChargeStat, BatteryNo: sn.XBatteryNo, Report: sn.XReport, Remain: sn.XRemain, Endurance: sn.XEndurance})
	}
}

// saveSourceSnapshot stores the latest snapshot under gui_snapshot_<source>
// even when that battery is not the currently viewed one, so the tray's
// "我的电池" list can show SOC/voltage for every configured battery.
func saveSourceSnapshot(sn snapshot) {
	if sn.XSource != "xiaoha" && sn.XSource != "sczx" {
		return
	}
	st, err := store.Open("")
	if err != nil {
		return
	}
	defer st.Close()
	b, err := json.Marshal(sn)
	if err != nil {
		return
	}
	_ = st.SaveLatest("gui_snapshot_"+sn.XSource, time.Now().Unix(), b)
}

func loadSnapshotFromDB() (snapshot, bool) { return loadSnapshotFromKey("gui_snapshot") }

// loadSnapshotFromKey reads a source-specific snapshot written by the daemon
// (gui_snapshot_xiaoha / gui_snapshot_sczx), so switching the selected BMS
// battery never shows the other source's snapshot.
func loadSnapshotFromKey(key string) (snapshot, bool) {
	st, err := store.Open("")
	if err != nil {
		return snapshot{}, false
	}
	defer st.Close()
	b, _, ok, err := st.LoadLatest(key)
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

func toStoreRideRecord(r core.RideRecord) store.RideRecord {
	return store.RideRecord{
		ID: r.ID, StartTS: r.StartTS, EndTS: r.EndTS, Duration: r.Duration,
		StartSOC: r.StartSOC, EndSOC: r.EndSOC,
		StartCap: r.StartCap, EndCap: r.EndCap,
		StartVolt: r.StartVolt, EndVolt: r.EndVolt,
		UsedAh: r.UsedAh, UsedKWh: r.UsedKWh,
		BatteryNo: r.BatteryNo,
	}
}

func fromStoreRideRecord(r store.RideRecord) core.RideRecord {
	return core.RideRecord{
		ID: r.ID, StartTS: r.StartTS, EndTS: r.EndTS, Duration: r.Duration,
		StartSOC: r.StartSOC, EndSOC: r.EndSOC,
		StartCap: r.StartCap, EndCap: r.EndCap,
		StartVolt: r.StartVolt, EndVolt: r.EndVolt,
		UsedAh: r.UsedAh, UsedKWh: r.UsedKWh,
		BatteryNo: r.BatteryNo,
	}
}

func saveRideRecordDB(r core.RideRecord) {
	st, err := store.Open("")
	if err != nil {
		return
	}
	defer st.Close()
	_ = st.AddRideRecord(toStoreRideRecord(r))
}

func loadRideRecordsDB(limit int) []core.RideRecord {
	st, err := store.Open("")
	if err != nil {
		return nil
	}
	defer st.Close()
	xs, err := st.ListRideRecords(limit)
	if err != nil {
		return nil
	}
	out := make([]core.RideRecord, 0, len(xs))
	for _, x := range xs {
		out = append(out, fromStoreRideRecord(x))
	}
	return out
}

func deleteRideRecordDB(id int64) error {
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	return st.DeleteRideRecord(id)
}

func clearRideRecordsDB() error {
	st, err := store.Open("")
	if err != nil {
		return err
	}
	defer st.Close()
	return st.ClearRideRecords()
}

func extractRidesFromHistoryDB(cfg core.RideConfig) (int, error) {
	st, err := store.Open("")
	if err != nil {
		return 0, err
	}
	defer st.Close()
	samples, err := st.BatteryHistory(0, 0)
	if err != nil {
		return 0, err
	}
	hs := make([]core.RideHistorySample, 0, len(samples))
	for _, x := range samples {
		hs = append(hs, core.RideHistorySample{
			Sample: core.RideSample{
				TS:      x.TS,
				Current: x.Current,
				SOC:     x.SOC,
				Cap:     core.ParseAh(x.Remain),
				Volt:    x.Volt,
			},
			Charging:  x.ChargeStatus == 1,
			BatteryNo: x.BatteryNo,
		})
	}
	recs := core.ExtractRidesFromSamples(hs, cfg)
	for _, r := range recs {
		if err := st.AddRideRecord(toStoreRideRecord(r)); err != nil {
			return 0, err
		}
	}
	return len(recs), nil
}
