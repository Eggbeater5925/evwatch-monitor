package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreLatestAndSamples(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "evwatch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveLatest("snapshot", 100, []byte(`{"x":1}`)); err != nil {
		t.Fatal(err)
	}
	b, ts, ok, err := st.LoadLatest("snapshot")
	if err != nil || !ok || ts != 100 || string(b) != `{"x":1}` {
		t.Fatalf("%q %d %v %v", b, ts, ok, err)
	}
	if err := st.AddBatterySample(Sample{TS: 1000, Volt: 65.8, SOC: 50, Current: 0}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddBatterySample(Sample{TS: 1100, Volt: 65.9, SOC: 51, Current: 1}); err != nil {
		t.Fatal(err)
	}
	h, err := st.BatteryHistory(0, 100)
	if err != nil || len(h) != 2 || h[1].Volt != 65.9 {
		t.Fatalf("%v %v", h, err)
	}
}

func TestImportBatteryCSV(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "battery.csv")
	os.WriteFile(p, []byte("ts,batteryNo,soc,chargeStatus,current,volt,remainCapacity,endurance,reportTime\n1000,1,50,0,0,65.70,a,b,1\n2000,1,51,1,2,65.80,c,d,2\n"), 0o644)
	st, _ := Open(filepath.Join(dir, "evwatch.db"))
	defer st.Close()
	n, err := st.ImportBatteryCSV(p)
	if err != nil || n != 2 {
		t.Fatalf("%d %v", n, err)
	}
	h, _ := st.BatteryHistory(0, 100)
	if len(h) != 2 || h[0].BatteryNo != "1" {
		t.Fatalf("%v", h)
	}
}

func TestRideRecordCRUD(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "evwatch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	r1 := RideRecord{StartTS: 1000, EndTS: 1600, Duration: 600, StartSOC: 80, EndSOC: 70, UsedAh: 2.5, UsedKWh: 0.16}
	r2 := RideRecord{StartTS: 2000, EndTS: 2900, Duration: 900, StartSOC: 70, EndSOC: 55, UsedAh: 3.8, UsedKWh: 0.24}
	if err := st.AddRideRecord(r1); err != nil {
		t.Fatal(err)
	}
	// Duplicate (start_ts, end_ts) should upsert rather than create duplicate row
	if err := st.AddRideRecord(r1); err != nil {
		t.Fatal(err)
	}
	if err := st.AddRideRecord(r2); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListRideRecords(10)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 records, got %d err=%v", len(list), err)
	}
	if list[0].StartTS != 2000 || list[1].StartTS != 1000 {
		t.Fatalf("expected DESC order, got %+v", list)
	}
	if err := st.DeleteRideRecord(list[0].ID); err != nil {
		t.Fatal(err)
	}
	list2, _ := st.ListRideRecords(10)
	if len(list2) != 1 || list2[0].StartTS != 1000 {
		t.Fatalf("delete failed: %+v", list2)
	}
	if err := st.ClearRideRecords(); err != nil {
		t.Fatal(err)
	}
	list3, _ := st.ListRideRecords(10)
	if len(list3) != 0 {
		t.Fatalf("clear failed: %+v", list3)
	}
}
