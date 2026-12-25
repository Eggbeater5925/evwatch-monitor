package chargeland

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChargelandSnapshotAndStop(t *testing.T) {
	var stopBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("wxtoken") != "tok123" {
			t.Errorf("missing wxtoken header: %q", r.Header.Get("wxtoken"))
		}
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/wx/center/wxChargingOrder":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"orderNo":"CL-1","id":11,"payStatus":0,"chargeStatus":0,"chargeGum":1,"chargepileNo":"CODE1","electricName":"测试站","startTime":"2026-12-24 20:00:00"}]}`))
		case "/wx/wxchargestation/getRealData":
			if !strings.Contains(string(b), "CL-1") {
				t.Errorf("realdata body missing orderNo: %s", b)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"chargePower":120.0,"outPutVoltage":65.0,"current":2.0,"chargeQuantity":0.12,"chargeCost":0.3,"chargeTime":5,"temperature":21}}`))
		case "/wx/wxchargestation/stopcharge":
			stopBody = string(b)
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			_, _ = w.Write([]byte(`{"code":0,"data":null}`))
		}
	}))
	defer srv.Close()

	c := &Client{Cred: Credentials{Token: "tok123"}, HTTP: srv.Client(), BaseURL: srv.URL}
	sn, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sn.Idle || !sn.Active || sn.OrderNo != "CL-1" || sn.Power != 120 || sn.Voltage != 65 || sn.Current != 2 || sn.Quantity != 0.12 || sn.Cost != 0.3 {
		b, _ := json.Marshal(sn)
		t.Fatalf("snapshot wrong: %s", b)
	}
	if _, err := c.StopCharge(context.Background(), "CL-1", "CODE1", 1, 1); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stopBody, "CL-1") || !strings.Contains(stopBody, "CODE1") {
		t.Fatalf("stop body wrong: %s", stopBody)
	}
}

func TestChargelandIdleWhenNoOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wx/center/wxChargingOrder":
			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"data":{"records":[]}}}`))
		}
	}))
	defer srv.Close()
	c := &Client{Cred: Credentials{Token: "t"}, HTTP: srv.Client(), BaseURL: srv.URL}
	sn, err := c.Snapshot(context.Background())
	if err != nil || !sn.Idle {
		t.Fatalf("expected idle: %+v err=%v", sn, err)
	}
}
