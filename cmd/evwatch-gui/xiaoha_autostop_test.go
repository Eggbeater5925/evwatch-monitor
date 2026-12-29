package main

import (
	"testing"

	"evwatch/internal/config"
)

func TestXiaohaAutoStopTargets(t *testing.T) {
	c := config.Default()
	accTower := c.UpsertAccount("tower", "铁塔主号", "13800000001", map[string]any{"authorization": "tok-1"}, true)
	c.UpsertAccount("pile", "麦希充", "13800000002", map[string]any{"token": "tok-2"}, true)

	// 未绑定时回退到全部已配置账号
	all := xiaohaAutoStopTargets(c)
	if len(all) != 2 {
		t.Fatalf("want 2 fallback targets, got %d", len(all))
	}

	// 小哈电池显式绑定了铁塔主号时，只返回绑定的账号
	c.Batteries = []config.Battery{
		{ID: "b-xiaoha", Name: "小哈", Source: "xiaoha", AccountIDs: []string{accTower.ID}},
	}
	bound := xiaohaAutoStopTargets(c)
	if len(bound) != 1 || bound[0].ID != accTower.ID {
		t.Fatalf("want only bound account %s, got %+v", accTower.ID, bound)
	}
}
