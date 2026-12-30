// Package store is the cross-platform persistent store for evwatch: one
// SQLite database under os.UserConfigDir()/evwatch/evwatch.db used by both
// the CLI and GUI on macOS / Windows / Linux / Android.
package store

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db   *sql.DB
	Path string
}

func DefaultPath() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "evwatch", "evwatch.db")
}

type Sample struct {
	TS           int64
	Volt         float64
	SOC          float64
	Current      float64
	ChargeStatus int
	BatteryNo    string
	Report       string
	Remain       string
	Endurance    string
}

func Open(path string) (*Store, error) {
	if path == "" {
		path = DefaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, Path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *Store) migrate() error {
	const q = `
CREATE TABLE IF NOT EXISTS latest (
  key TEXT PRIMARY KEY,
  ts  INTEGER NOT NULL,
  payload BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS battery_sample (
  ts INTEGER PRIMARY KEY,
  volt REAL NOT NULL, soc REAL NOT NULL, current REAL NOT NULL,
  charge_status INTEGER NOT NULL, battery_no TEXT NOT NULL DEFAULT '',
  report TEXT NOT NULL DEFAULT '', remain TEXT NOT NULL DEFAULT '', endurance TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_battery_sample_ts ON battery_sample(ts);
CREATE TABLE IF NOT EXISTS ride_record (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  start_ts INTEGER NOT NULL,
  end_ts INTEGER NOT NULL,
  duration_sec INTEGER NOT NULL,
  start_soc REAL NOT NULL,
  end_soc REAL NOT NULL,
  start_cap REAL NOT NULL DEFAULT 0,
  end_cap REAL NOT NULL DEFAULT 0,
  start_volt REAL NOT NULL DEFAULT 0,
  end_volt REAL NOT NULL DEFAULT 0,
  used_ah REAL NOT NULL DEFAULT 0,
  used_kwh REAL NOT NULL DEFAULT 0,
  battery_no TEXT NOT NULL DEFAULT '',
  UNIQUE(start_ts, end_ts)
);
CREATE INDEX IF NOT EXISTS idx_ride_record_start_ts ON ride_record(start_ts DESC);
`
	if _, err := s.db.Exec(q); err != nil {
		return err
	}
	// Existing DBs created before battery_no was added need the column migrated in place.
	if _, err := s.db.Exec(`ALTER TABLE ride_record ADD COLUMN battery_no TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
		return err
	}
	// Best-effort backfill of legacy ride records using nearest sample matching both time and voltage.
	_, _ = s.db.Exec(`UPDATE ride_record SET battery_no = COALESCE((
  SELECT s.battery_no FROM battery_sample s
  WHERE s.battery_no != ''
    AND s.ts BETWEEN ride_record.start_ts - 1800 AND ride_record.end_ts + 1800
    AND (ride_record.start_volt <= 0 OR ABS(s.volt - ride_record.start_volt) < 5)
  ORDER BY ABS(s.ts - ride_record.start_ts) ASC
  LIMIT 1
), '') WHERE battery_no = ''`)
	return nil
}

func (s *Store) SaveLatest(key string, ts int64, payload []byte) error {
	_, err := s.db.Exec(`INSERT INTO latest(key,ts,payload) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET ts=excluded.ts,payload=excluded.payload`, key, ts, payload)
	return err
}
func (s *Store) LoadLatest(key string) (payload []byte, ts int64, ok bool, err error) {
	row := s.db.QueryRow(`SELECT payload,ts FROM latest WHERE key=?`, key)
	if err = row.Scan(&payload, &ts); err == sql.ErrNoRows {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return payload, ts, true, nil
}

func (s *Store) AddBatterySample(x Sample) error {
	_, err := s.db.Exec(`INSERT INTO battery_sample(ts,volt,soc,current,charge_status,battery_no,report,remain,endurance) VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(ts) DO UPDATE SET volt=excluded.volt,soc=excluded.soc,current=excluded.current,charge_status=excluded.charge_status,battery_no=excluded.battery_no,report=excluded.report,remain=excluded.remain,endurance=excluded.endurance`,
		x.TS, x.Volt, x.SOC, x.Current, x.ChargeStatus, x.BatteryNo, x.Report, x.Remain, x.Endurance)
	return err
}

func (s *Store) BatteryHistory(since int64, maxPoints int) ([]Sample, error) {
	rows, err := s.db.Query(`SELECT ts,volt,soc,current,charge_status,battery_no,report,remain,endurance FROM battery_sample WHERE ts>=? ORDER BY ts`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		var x Sample
		if err := rows.Scan(&x.TS, &x.Volt, &x.SOC, &x.Current, &x.ChargeStatus, &x.BatteryNo, &x.Report, &x.Remain, &x.Endurance); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if maxPoints > 2 && len(out) > maxPoints {
		step := (len(out) + maxPoints - 1) / maxPoints
		thin := make([]Sample, 0, maxPoints+1)
		for i := 0; i < len(out); i += step {
			thin = append(thin, out[i])
		}
		if thin[len(thin)-1].TS != out[len(out)-1].TS {
			thin = append(thin, out[len(out)-1])
		}
		out = thin
	}
	return out, nil
}

// BatteryHistoryFor is BatteryHistory filtered to one battery SN (e.g. sczx vs xiaoha).
func (s *Store) BatteryHistoryFor(since int64, maxPoints int, batteryNo string) ([]Sample, error) {
	rows, err := s.db.Query(`SELECT ts,volt,soc,current,charge_status,battery_no,report,remain,endurance FROM battery_sample WHERE ts>=? AND battery_no=? ORDER BY ts`, since, batteryNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		var x Sample
		if err := rows.Scan(&x.TS, &x.Volt, &x.SOC, &x.Current, &x.ChargeStatus, &x.BatteryNo, &x.Report, &x.Remain, &x.Endurance); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if maxPoints > 2 && len(out) > maxPoints {
		step := (len(out) + maxPoints - 1) / maxPoints
		thin := make([]Sample, 0, maxPoints+1)
		for i := 0; i < len(out); i += step {
			thin = append(thin, out[i])
		}
		if thin[len(thin)-1].TS != out[len(out)-1].TS {
			thin = append(thin, out[len(out)-1])
		}
		out = thin
	}
	return out, nil
}

func atof(s string) float64 { v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return v }

// ImportBatteryCSV imports an evwatch data/battery.csv into battery_sample.
func (s *Store) ImportBatteryCSV(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return 0, err
	}
	if len(rows) < 2 {
		return 0, nil
	}
	head := rows[0]
	idx := map[string]int{}
	for i, h := range head {
		idx[strings.TrimSpace(h)] = i
	}
	get := func(row []string, k string) string {
		i := idx[k]
		if i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO battery_sample(ts,volt,soc,current,charge_status,battery_no,report,remain,endurance) VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	n := 0
	for _, row := range rows[1:] {
		ts, e := strconv.ParseInt(get(row, "ts"), 10, 64)
		if e != nil {
			continue
		}
		cs, _ := strconv.Atoi(get(row, "chargeStatus"))
		if _, e := stmt.Exec(ts, atof(get(row, "volt")), atof(get(row, "soc")), atof(get(row, "current")), cs, get(row, "batteryNo"), get(row, "reportTime"), get(row, "remainCapacity"), get(row, "endurance")); e == nil {
			n++
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// Wait: timestamp formatting helper is intentionally tiny.
func TSFromUnix(t int64) string { return time.Unix(t, 0).Format("01-02 15:04:05") }
func timeNow() int64            { return time.Now().Unix() }

var _ = fmt.Sprintf

func (s *Store) Stats() (samples int64, latest int64, err error) {
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM battery_sample`).Scan(&samples); err != nil {
		return
	}
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM latest`).Scan(&latest)
	return
}

// SaveState / LoadState store small JSON state blobs (e.g. alert state) with the
// same cross-platform database. Key is prefixed with "state:" internally.
func (s *Store) SaveState(key string, payload []byte, ts int64) error {
	return s.SaveLatest("state:"+key, ts, payload)
}
func (s *Store) LoadState(key string) ([]byte, bool, error) {
	b, _, ok, err := s.LoadLatest("state:" + key)
	return b, ok, err
}

// RideRecord 持久化在 SQLite 中的单次骑行记录。
type RideRecord struct {
	ID        int64
	StartTS   int64
	EndTS     int64
	Duration  int64
	StartSOC  float64
	EndSOC    float64
	StartCap  float64
	EndCap    float64
	StartVolt float64
	EndVolt   float64
	UsedAh    float64
	UsedKWh   float64
	BatteryNo string
}

func (s *Store) AddRideRecord(r RideRecord) error {
	_, err := s.db.Exec(`INSERT INTO ride_record(start_ts,end_ts,duration_sec,start_soc,end_soc,start_cap,end_cap,start_volt,end_volt,used_ah,used_kwh,battery_no)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(start_ts,end_ts) DO UPDATE SET
  duration_sec=excluded.duration_sec,start_soc=excluded.start_soc,end_soc=excluded.end_soc,
  start_cap=excluded.start_cap,end_cap=excluded.end_cap,start_volt=excluded.start_volt,end_volt=excluded.end_volt,
  used_ah=excluded.used_ah,used_kwh=excluded.used_kwh,
  battery_no=CASE WHEN excluded.battery_no != '' THEN excluded.battery_no ELSE ride_record.battery_no END`,
		r.StartTS, r.EndTS, r.Duration, r.StartSOC, r.EndSOC, r.StartCap, r.EndCap, r.StartVolt, r.EndVolt, r.UsedAh, r.UsedKWh, r.BatteryNo)
	return err
}

func (s *Store) ListRideRecords(limit int) ([]RideRecord, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id,start_ts,end_ts,duration_sec,start_soc,end_soc,start_cap,end_cap,start_volt,end_volt,used_ah,used_kwh,battery_no
FROM ride_record ORDER BY start_ts DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RideRecord
	for rows.Next() {
		var r RideRecord
		if err := rows.Scan(&r.ID, &r.StartTS, &r.EndTS, &r.Duration, &r.StartSOC, &r.EndSOC, &r.StartCap, &r.EndCap, &r.StartVolt, &r.EndVolt, &r.UsedAh, &r.UsedKWh, &r.BatteryNo); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteRideRecord(id int64) error {
	_, err := s.db.Exec(`DELETE FROM ride_record WHERE id=?`, id)
	return err
}

func (s *Store) ClearRideRecords() error {
	_, err := s.db.Exec(`DELETE FROM ride_record`)
	return err
}
