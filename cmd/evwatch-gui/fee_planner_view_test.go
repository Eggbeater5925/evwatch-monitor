package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestFeePlannerDedicatedViewAndCustomTiers(t *testing.T) {
	c := sampleSourcesConfig()
	c.FeeProfiles = []config.FeeProfile{
		{
			ID:         "fp-fast-cheap",
			Name:       "测试快充便宜桩",
			ElecPerKWh: 0.60,
			Tiers: []config.FeeTier{
				{MinW: 0, MaxW: 600, FeePerHour: 1.50},
				{MinW: 600, MaxW: 1500, FeePerHour: 1.00},
			},
		},
	}
	seedTempSourcesConfig(t, c)
	feePlanner.initialized = false

	a := newApp()
	tt := ui.NewTester(a.view, 980, 1200)
	if err := tt.Click("电流测算"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"充电电流与阶梯计费测算", "1. 站点价格表", "测试快充便宜桩", "2. 充电器与电池参数", "3. 各档电流对比", "★ 推荐"} {
		if !tt.HasText(want) {
			t.Errorf("fee planner missing %q: %q", want, tt.Texts())
		}
	}
	// 快充档更便宜时，推荐电流应落在 600W 以上（最高 16A）
	if !tt.HasText("16 A") {
		t.Errorf("expected 16 A in comparison rows: %q", tt.Texts())
	}
	// 新增第二个站点价格表
	if err := tt.Click("+ 新增站点"); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(effectiveConfigPath())
	if err != nil || len(saved.FeeProfiles) != 2 {
		t.Fatalf("expected 2 saved fee profiles, got %d err=%v", len(saved.FeeProfiles), err)
	}
}

func TestParseFeeProfilesJSON(t *testing.T) {
	single := "```json\n{\"name\":\"小区东门\",\"elec_per_kwh\":0.62,\"tiers\":[{\"min_w\":0,\"max_w\":500,\"fee_per_hour\":0.5},{\"min_w\":500,\"max_w\":1200,\"fee_per_hour\":1.0}]}\n```"
	profs, err := parseFeeProfilesJSON(single)
	if err != nil || len(profs) != 1 || profs[0].Name != "小区东门" || len(profs[0].Tiers) != 2 {
		t.Fatalf("single parse failed: profs=%+v err=%v", profs, err)
	}
	arr := `[{"name":"A站","elec_per_kwh":0.6,"tiers":[{"min_w":0,"max_w":1000,"fee_per_hour":1.2}]},{"name":"B站","elec_per_kwh":0.7,"tiers":[{"min_w":0,"max_w":800,"fee_per_hour":0.9}]}]`
	profs2, err := parseFeeProfilesJSON(arr)
	if err != nil || len(profs2) != 2 || profs2[1].Name != "B站" {
		t.Fatalf("array parse failed: profs=%+v err=%v", profs2, err)
	}
	if _, err := parseFeeProfilesJSON(`{"name":"坏档位","tiers":[{"min_w":500,"max_w":200,"fee_per_hour":1}]}`); err == nil {
		t.Fatal("expected error for invalid tier range")
	}
	if _, err := parseFeeProfilesJSON("not json"); err == nil {
		t.Fatal("expected error for non-json text")
	}
}
