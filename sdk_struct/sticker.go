package sdk_struct

// StickerPayload is the canonical structured Sticker message payload shared by
// AIM Android, iOS, SDK Core, Server and Web.
//
// It is carried inside ContentType=110 (Custom) as CustomElem.Data JSON,
// with CustomElem.Extension="sticker" and Content.Description="[表情]".
// The legacy minimal sticker shape ({customType:"sticker", url:"..."}) remains
// readable by clients, while new messages only rely on stable IDs (packID /
// stickerID / assetID) and never persist temporary download URLs.
type StickerPayload struct {
	CustomType string `json:"customType"`
	Schema     int    `json:"schema"`
	PackID     string `json:"packID,omitempty"`
	StickerID  string `json:"stickerID,omitempty"`
	AssetID    string `json:"assetID,omitempty"`
	Format     string `json:"format,omitempty"`
	Thumbnail  string `json:"thumbnail,omitempty"`
	AltText    string `json:"altText,omitempty"`
	Version    int    `json:"version,omitempty"`
	// URL is deprecated: only accepted for old clients/history and never set by new builders.
	URL string `json:"url,omitempty"`
}

const (
	StickerCustomType    = "sticker"
	StickerCustomExt     = "sticker"
	StickerSchemaVersion = 1
	StickerDescription   = "[表情]"
)
