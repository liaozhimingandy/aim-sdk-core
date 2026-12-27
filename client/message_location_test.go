package client

import (
	"encoding/json"
	"testing"

	"aim/aim-sdk-core/sdk_struct"
)

// The location draft keeps the legacy three fields untouched while carrying the
// optional structured metadata that Android/iOS now attach.
func TestOutgoingLocationDraftJSON(t *testing.T) {
	raw := `{"type":"location","description":"科技园","latitude":22.5431,"longitude":114.0579,
		"locationName":"科技园","locationAddress":"深圳市南山区科技南路",
		"coordinateSystem":"wgs84","horizontalAccuracy":15,"locationType":"static"}`
	var draft OutgoingMessageDraft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		t.Fatalf("decode draft: %v", err)
	}
	if draft.Type != OutgoingLocation {
		t.Fatalf("type = %q", draft.Type)
	}
	if draft.Latitude != 22.5431 || draft.Longitude != 114.0579 {
		t.Fatalf("coords = %v,%v", draft.Latitude, draft.Longitude)
	}
	if draft.LocationName != "科技园" || draft.HorizontalAccuracy != 15 || draft.LocationType != "static" {
		t.Fatalf("metadata lost: %+v", draft)
	}
}

func TestNormalizeCoordinateSystem(t *testing.T) {
	cases := map[string]string{
		"":        "WGS84",
		"wgs84":   "WGS84",
		"WGS-84":  "WGS84",
		"gcj02":   "GCJ02",
		"GCJ-02":  "GCJ02",
		"bd09ll":  "BD09",
		"bd-09":   "BD09",
		"mars":    "",
		"unknown": "",
	}
	for in, want := range cases {
		if got := normalizeCoordinateSystem(in); got != want {
			t.Fatalf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// Legacy payloads (only description/longitude/latitude) must still decode and keep
// the new optional fields empty so old messages round-trip unchanged.
func TestLegacyLocationElemStillDecodes(t *testing.T) {
	var elem sdk_struct.LocationElem
	if err := json.Unmarshal([]byte(`{"description":"深圳","longitude":114.0579,"latitude":22.5431}`), &elem); err != nil {
		t.Fatalf("decode legacy location: %v", err)
	}
	if elem.Name != "" || elem.CoordinateSystem != "" || elem.HorizontalAccuracy != 0 {
		t.Fatalf("legacy element polluted: %+v", elem)
	}
	out, err := json.Marshal(elem)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(out) != `{"description":"深圳","longitude":114.0579,"latitude":22.5431}` {
		t.Fatalf("legacy json changed: %s", out)
	}
}

// New metadata must serialize with omitempty so untouched fields never appear.
func TestLocationElemMetadataOmitEmpty(t *testing.T) {
	elem := sdk_struct.LocationElem{
		Description: "当前位置", Longitude: 114.0579, Latitude: 22.5431,
		CoordinateSystem: "WGS84", HorizontalAccuracy: 12.5, LocationType: "static",
	}
	out, err := json.Marshal(elem)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("re-decode: %v", err)
	}
	if got["coordinateSystem"] != "WGS84" || got["horizontalAccuracy"] != 12.5 || got["locationType"] != "static" {
		t.Fatalf("metadata missing: %s", out)
	}
	if _, ok := got["name"]; ok {
		t.Fatalf("empty name should be omitted: %s", out)
	}
	if _, ok := got["address"]; ok {
		t.Fatalf("empty address should be omitted: %s", out)
	}
}
