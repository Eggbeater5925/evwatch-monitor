package pile

import "testing"

func TestPickOrder(t *testing.T) {
	rows := []map[string]any{{"orderId": "a", "endType": "00"}, {"orderId": "b", "endType": "40"}}
	if pickOrder(rows)["orderId"] != "a" {
		t.Fatal("should pick active")
	}
	if isActive(map[string]any{"endType": "40"}) {
		t.Fatal("40 is not active")
	}
}
