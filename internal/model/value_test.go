package model

import (
	"encoding/json"
	"testing"
)

func TestValueRoundTripNormalizesBlank(t *testing.T) {
	var value Value
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"kind":"blank"}` {
		t.Fatalf("blank encoding=%s", raw)
	}
	var decoded Value
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if !decoded.IsBlank() {
		t.Fatalf("decoded=%+v", decoded)
	}
}

func TestSnapshotHashRoundTrip(t *testing.T) {
	ref, _ := ParseRef("Sheet!A1", "")
	data := NewData()
	data.Cells[ref.String()] = Cell{Ref: ref.String()}
	before := SnapshotHash(data, nil)
	raw, err := json.Marshal(struct {
		Data Data `json:"data"`
	}{Data: data})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Data Data `json:"data"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	after := SnapshotHash(decoded.Data, nil)
	if before != after {
		t.Fatalf("hash changed across round trip: %s != %s", before, after)
	}
}
