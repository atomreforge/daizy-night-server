package model

import (
	"encoding/json"
	"testing"

	"github.com/atomreforge/daizy-night-server/internal/consts"
)

// The DTO is the only notification shape exposed to API clients: markdown
// fields stay inline at the top level (md_title / md_content), keys are
// snake_case, and no gorm bookkeeping columns leak.
func TestNotificationDTOJSONShape(t *testing.T) {
	dto := NotificationDTO{
		Markdown:     Markdown{Title: "title", Content: "content"},
		Nid:          7,
		TitlePreview: "preview",
		PostBy:       42,
		PostAt:       1700000000,
		Levels:       consts.Levels{Emergence: consts.B, Importance: 5},
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{
		"md_title", "md_content", "nid", "title_preview", "post_by", "post_at", "levels",
	} {
		if _, ok := m[key]; !ok {
			t.Fatalf("missing key %q in %s", key, raw)
		}
	}
	for _, key := range []string{
		"ID", "CreatedAt", "UpdatedAt", "DeletedAt", "Md", "Nid", "md",
	} {
		if _, ok := m[key]; ok {
			t.Fatalf("unexpected key %q in %s", key, raw)
		}
	}
}

// DTO <-> model conversions (single and batch) are lossless for every
// business field.
func TestNotificationTransRoundTrip(t *testing.T) {
	dto := NotificationDTO{
		Markdown:     Markdown{Title: "title", Content: "content"},
		Nid:          3,
		TitlePreview: "preview",
		PostBy:       42,
		PostAt:       1700000000,
		Levels:       consts.Levels{Emergence: consts.B, Importance: 5},
	}

	back := TransNotificationModel2DTO(TransNotificationDTO2Model(&dto))
	if *back != dto {
		t.Fatalf("round trip mismatch: got %+v, want %+v", *back, dto)
	}

	batch := []NotificationDTO{dto}
	backBatch := TransNotificationBatchModel2DTO(TransNotificationBatchDTO2Model(&batch))
	if len(*backBatch) != 1 || (*backBatch)[0] != dto {
		t.Fatalf("batch round trip mismatch: got %+v, want %+v", *backBatch, batch)
	}
}
