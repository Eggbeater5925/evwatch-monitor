package core

import (
	"testing"

	"evwatch/internal/config"
	"evwatch/internal/source/tower"
)

func TestAccountConfigDoesNotMutateOriginal(t *testing.T) {
	c := config.Default()
	c.Src("tower")["authorization"] = "tok-main"
	c.Src("tower")["device_id"] = "dev1"
	c.Accounts = []config.Account{
		{ID: "a1", Platform: "tower", Name: "主号", Mobile: "13800000001", Primary: true, Data: map[string]any{"authorization": "tok-main", "device_id": "dev1"}},
		{ID: "a2", Platform: "tower", Name: "小号", Mobile: "13900000002", Data: map[string]any{"authorization": "tok-sub", "device_id": "dev2"}},
	}
	acc := c.FindAccount("a2")
	cc := AccountConfig(c, acc)
	if tower.New(cc).Cred.Authorization != "tok-sub" {
		t.Fatal("derived client did not get sub account token")
	}
	if tower.New(c).Cred.Authorization != "tok-main" || c.Src("tower")["device_id"] != "dev1" {
		t.Fatal("original config was mutated")
	}
	got, err := WithAccount(c, "tower", "小号")
	if err != nil || got.Str("tower", "authorization") != "tok-sub" || got.Str("tower", "device_id") != "dev2" {
		t.Fatalf("WithAccount by name failed: %v %+v", err, got.Src("tower"))
	}
	got, err = WithAccount(c, "tower", "13900000002")
	if err != nil || got.Str("tower", "authorization") != "tok-sub" {
		t.Fatalf("WithAccount by mobile failed: %v", err)
	}
	if _, err := WithAccount(c, "tower", "nope"); err == nil {
		t.Fatal("expected error for unknown account")
	}
}
