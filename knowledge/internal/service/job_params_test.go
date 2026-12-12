package service

import (
	"encoding/json"
	"math"
	"testing"
)

func TestKnowledgeJobIDsRoundTrip(t *testing.T) {
	for _, id := range []uint64{1, 1<<53 + 1, math.MaxUint64} {
		raw, err := json.Marshal(documentJobParams(id))
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		if got, err := jobParamUint64(payload, "document_id"); err != nil || got != id {
			t.Fatalf("round trip %d produced %d: %v", id, got, err)
		}
	}
	for _, v := range []any{1, int64(1), uint64(1), 1.0, " 1 ", json.Number("1")} {
		if got, err := jobParamUint64(map[string]any{"id": v}, "id"); err != nil || got != 1 {
			t.Errorf("legacy ID %v: %d %v", v, got, err)
		}
	}
	for _, v := range []any{nil, 0, -1, 1.5, math.Inf(1), math.NaN(), float64(1 << 53), float32(1 << 24), "18446744073709551616", "-2", true} {
		if _, err := jobParamUint64(map[string]any{"id": v}, "id"); err == nil {
			t.Errorf("accepted invalid ID %v", v)
		}
	}
}
