package sczx

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// cst is fixed UTC+8 (mainland China has no DST). uploadtime has no zone
// suffix; the capture proves it is Beijing local time (HTTP Date GMT 04:55
// corresponds to uploadtime 12:55).
var cst = time.FixedZone("CST", 8*60*60)

// Battery is a battery record from bind/list or bms/sn. Only metadata is
// exposed here; BatteryData is the live telemetry block.
type Battery struct {
	ID             int64        `json:"id"`
	SN             string       `json:"sn"`
	BMSSN          string       `json:"bmsSn"`
	HWID           string       `json:"hwid"`
	CategoryID     int          `json:"categoryId"`
	CategoryName   string       `json:"categoryName"`
	BMSType        int          `json:"bmsType"`
	BMSStatus      int          `json:"bmsStatus"`
	CellType       *int         `json:"cellType"`
	Status         int          `json:"status"` // binding status (1=bound), NOT charging
	IsBluetooth    int          `json:"isBluetooth"`
	ReplaceStatus  int          `json:"replaceStatus"`
	ShareRole      int          `json:"shareRole"`
	ShareCount     int          `json:"shareCount"`
	ProductionDate string       `json:"productionDate"`
	BatteryData    *BatteryData `json:"batteryData"`
}

// BatteryData mirrors the 36-key batteryData object in the capture.
type BatteryData struct {
	VcellMaxVolDiff float64         `json:"vcellMaxVolDiff"` // mV
	CurrentA        float64         `json:"currenta"`        // A, +charge / -discharge
	SOC             float64         `json:"soc"`             // %
	TCell           []float64       `json:"tcell"`           // °C
	QOut            float64         `json:"qout"`            // semantics unknown; not mapped
	Cycles          int             `json:"cycles"`          // reference charge count (80% chunks)
	PreFetSta       int             `json:"preFetSta"`
	SOH             float64         `json:"soh"` // %
	ForceCtlState   int             `json:"forceCtlState"`
	TEnv            float64         `json:"tenv"` // °C
	MinT            float64         `json:"mint"` // °C
	BatAlarm        []string        `json:"batAlarm"`
	ProviderID      int             `json:"providerId"`
	BalSta          int             `json:"balSta"`
	QIn             float64         `json:"qin"` // semantics unknown; not mapped
	Temperature     float64         `json:"temperature"`
	BMSID           string          `json:"bmsId"`
	UploadTime      string          `json:"uploadtime"`
	MinV            float64         `json:"minv"`
	MaxV            float64         `json:"maxv"`
	CFetState       int             `json:"cfetState"`
	RSSI            int             `json:"rssi"`
	DFetState       int             `json:"dfetState"`
	MaxT            float64         `json:"maxt"`
	BatFaultStr     string          `json:"batFaultStr"`
	BatteryMileage  float64         `json:"batteryMileage"` // estimated range km
	BatFault        []string        `json:"batFault"`
	ChargeTime      json.RawMessage `json:"chargeTime"`
	HeatFetSta      int             `json:"heatFetSta"`
	TMOS            float64         `json:"tmos"`
	SocLk           int             `json:"socLk"`
	Vcell           []float64       `json:"vcell"`
	TotalV          float64         `json:"totalv"`
	BatAlarmStr     string          `json:"batAlarmStr"`
	Status          int             `json:"status"`
	CurQ            *float64        `json:"curQ"` // remaining capacity mAh
}

// GPSPoint is the optional /bms/gps response.
type GPSPoint struct {
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	ProviderID int     `json:"providerId"`
	BMSID      string  `json:"bmsId"`
	Odo        float64 `json:"odo"`
	TS         string  `json:"ts"`
}

// Snapshot is the normalized, read-only battery state used by evwatch.
type Snapshot struct {
	SN            string
	BMSID         string
	BatteryID     int64
	BMSSN         string
	CategoryName  string
	BMSType       int
	CellType      int
	HasCellType   bool
	Status        int // 0 idle / 1 charging / 2 discharging / -1 offline
	StatusText    string
	Charging      bool
	Online        bool
	SOC           float64
	Voltage       float64
	Current       float64
	PowerW        float64
	RemainingAh   float64
	Remain        string
	RangeKm       float64
	SOH           float64
	Cycles        int
	ChargeTime    string
	UploadTimeRaw string
	UploadedAt    time.Time
	Cells         []float64
	CellMinV      float64
	CellMaxV      float64
	CellDiffV     float64
	CellTemps     []float64
	CellMinT      float64
	CellMaxT      float64
	TempC         float64
	EnvTempC      float64
	MosTempC      float64
	CFetState     int
	DFetState     int
	PreFetSta     int
	ForceCtlState int
	BalSta        int
	SocLk         int
	RSSI          int
	ProviderID    int
	HeatFetSta    int
	AlarmText     string
	FaultText     string
	Alarms        []string
	Faults        []string
}

// StatusText maps the BMS status enum used by the mini program.
func StatusText(status int) string {
	switch status {
	case 0:
		return "空闲中"
	case 1:
		return "充电中"
	case 2:
		return "放电中"
	case -1:
		return "离线中"
	default:
		return "未知"
	}
}

// FormatRemainAh formats curQ mAh as Ah with decimal HALF_UP rounding to two
// places, matching the mini program's Decimal.ROUND_HALF_UP. Example:
// 35055 -> 35.06Ah. A nil input (missing/null) yields "".
func FormatRemainAh(curQ *float64) string {
	if curQ == nil {
		return ""
	}
	v := *curQ
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if v < 0 {
		v = 0
	}
	// Ah*100 = mAh/10; use integer half-up to avoid binary float rounding.
	cents := int64(math.Floor(v/10 + 0.5))
	return fmt.Sprintf("%d.%02dAh", cents/100, cents%100)
}

func rawText(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		var v string
		if json.Unmarshal(raw, &v) == nil {
			return v
		}
	}
	// Nested JSON (unlikely) falls back to raw; numbers keep their literal.
	return s
}

// ParseUploadTime parses the zone-less uploadtime as UTC+8.
func ParseUploadTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, cst)
	if err != nil {
		return time.Time{}
	}
	return t
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ToSnapshot normalizes a Battery record. A nil batteryData yields a zero-ish
// snapshot; Client.Snapshot rejects that case with ErrNoBatteryData instead.
func (b Battery) ToSnapshot() Snapshot {
	d := b.BatteryData
	if d == nil {
		d = &BatteryData{}
	}
	s := Snapshot{
		SN:            b.SN,
		BMSID:         d.BMSID,
		BatteryID:     b.ID,
		BMSSN:         b.BMSSN,
		CategoryName:  b.CategoryName,
		BMSType:       b.BMSType,
		Status:        d.Status,
		StatusText:    StatusText(d.Status),
		Charging:      d.Status == 1,
		Online:        d.Status != -1,
		SOC:           clamp(d.SOC, 0, 100),
		Voltage:       d.TotalV,
		Current:       d.CurrentA,
		PowerW:        d.TotalV * d.CurrentA,
		RangeKm:       d.BatteryMileage,
		SOH:           d.SOH,
		Cycles:        d.Cycles,
		ChargeTime:    rawText(d.ChargeTime),
		UploadTimeRaw: d.UploadTime,
		UploadedAt:    ParseUploadTime(d.UploadTime),
		Cells:         append([]float64(nil), d.Vcell...),
		CellMinV:      d.MinV,
		CellMaxV:      d.MaxV,
		CellDiffV:     d.VcellMaxVolDiff / 1000.0,
		CellTemps:     append([]float64(nil), d.TCell...),
		CellMinT:      d.MinT,
		CellMaxT:      d.MaxT,
		TempC:         d.Temperature,
		EnvTempC:      d.TEnv,
		MosTempC:      d.TMOS,
		CFetState:     d.CFetState,
		DFetState:     d.DFetState,
		PreFetSta:     d.PreFetSta,
		ForceCtlState: d.ForceCtlState,
		BalSta:        d.BalSta,
		SocLk:         d.SocLk,
		RSSI:          d.RSSI,
		ProviderID:    d.ProviderID,
		HeatFetSta:    d.HeatFetSta,
		AlarmText:     d.BatAlarmStr,
		FaultText:     d.BatFaultStr,
		Alarms:        append([]string(nil), d.BatAlarm...),
		Faults:        append([]string(nil), d.BatFault...),
	}
	if b.CellType != nil {
		s.CellType = *b.CellType
		s.HasCellType = true
	}
	if s.BMSID == "" {
		s.BMSID = s.SN
	}
	if d.CurQ != nil {
		s.RemainingAh = *d.CurQ / 1000.0
		s.Remain = FormatRemainAh(d.CurQ)
	}
	return s
}
