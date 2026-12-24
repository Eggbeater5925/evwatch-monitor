package main

import (
	"encoding/json"

	"evwatch/internal/source/tower"
)

type towerSnapshot = tower.Snapshot

func towerSnapshotFrom(d json.RawMessage) *tower.Snapshot { return tower.SnapshotFromData(d) }
func towerSnapText(d json.RawMessage) string {
	s := tower.SnapshotFromData(d)
	if s == nil {
		return "当前没有进行中的充电"
	}
	return s.Text()
}
