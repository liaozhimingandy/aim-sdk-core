package client

import (
	"encoding/json"
	"testing"

	"aim/aim-sdk-core/sdk_struct"
)

func TestOutgoingStickerDraftJSON(t *testing.T) {
	raw := `{"type":"sticker","sticker":{"customType":"sticker","schema":1,"packID":"aim_daily_01","stickerID":"aim_daily_01_s01","assetID":"aim_daily_01_s01","format":"png","thumbnail":"aim_daily_01/aim_daily_01_s01.png","altText":"打招呼","version":1}}`
	var draft OutgoingMessageDraft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Type != OutgoingSticker || draft.Sticker == nil {
		t.Fatalf("unexpected draft: %#v", draft)
	}
	if draft.Sticker.AssetID != "aim_daily_01_s01" || draft.Sticker.PackID != "aim_daily_01" || draft.Sticker.Version != 1 {
		t.Fatalf("unexpected sticker: %#v", draft.Sticker)
	}
}

func TestStickerPayloadCanonicalJSON(t *testing.T) {
	p := sdk_struct.StickerPayload{CustomType: sdk_struct.StickerCustomType, Schema: 1, PackID: "p", StickerID: "s", AssetID: "a", Format: "gif", Thumbnail: "p/t.png", AltText: "hi", Version: 2}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"customType", "schema", "packID", "stickerID", "assetID", "format", "thumbnail", "altText", "version"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing %s in %s", key, string(b))
		}
	}
	if _, ok := got["url"]; ok {
		t.Fatalf("new sticker payload must not carry temporary url: %s", string(b))
	}
}

func TestOutgoingLegacyCustomDraftDecodes(t *testing.T) {
	var draft OutgoingMessageDraft
	if err := json.Unmarshal([]byte(`{"type":"custom","customData":"{\"x\":1}","customExtension":"biz"}`), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Type != OutgoingCustom || draft.CustomExtension != "biz" || draft.CustomData == "" {
		t.Fatalf("unexpected custom draft: %#v", draft)
	}
}
