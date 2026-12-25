package lfcharge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLfchargeSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(b, &payload)
		svc, _ := payload["serviceId"].(string)
		switch svc {
		case "userOrderIngCheck":
			_, _ = w.Write([]byte(`{"resultCode":1,"data":{"orderSerialNumber":"P-1","orderId":"id1","orderStatus":"1","siteName":"雷风站"}}`))
		case "queryTbOrderChargeByOrderNoStatus":
			_, _ = w.Write([]byte(`{"resultCode":1,"data":{"orderStatus":"1","plugPower":"[\"100\",\"120\"]","plugVoltage":"[\"650\"]","plugCurrent":"[\"2000\"]","kwh":"120","chargeCost":"30","serviceFee":"20","actualMoney":"50","theChargingTime":"6"}}`))
		default:
			t.Errorf("unexpected serviceId: %s", svc)
			_, _ = w.Write([]byte(`{"resultCode":1,"data":null}`))
		}
	}))
	defer srv.Close()

	c := &Client{Cred: Credentials{UserID: "u1"}, HTTP: srv.Client(), BaseURL: srv.URL}
	sn, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sn.Idle || !sn.Active || sn.OrderNo != "P-1" || sn.Power != 120 || sn.Voltage != 65 || sn.Current != 2 {
		b, _ := json.Marshal(sn)
		t.Fatalf("snapshot wrong: %s", b)
	}
	if sn.Quantity != 0.12 || sn.ChargeCost != 0.3 || sn.ServiceFee != 0.2 || sn.Actual != 0.5 || sn.Minutes != 6 {
		t.Fatalf("money/quantity wrong: %+v", sn)
	}
}

func TestLfchargeStopChargePayload(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		_, _ = w.Write([]byte(`{"resultCode":1,"data":null}`))
	}))
	defer srv.Close()
	c := &Client{Cred: Credentials{UserID: "u1"}, HTTP: srv.Client(), BaseURL: srv.URL}
	if _, err := c.StopCharge(context.Background(), "gm", "dn", "1001", "01", "1", "P-1"); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"StopReChargeService", "P-1", "gatewayMac"} {
		if !strings.Contains(got, w) {
			t.Errorf("stop payload missing %q: %s", w, got)
		}
	}
}
