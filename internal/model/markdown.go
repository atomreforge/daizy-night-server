package model

import (
	"github.com/atomreforge/daizy-night-server/internal/consts"
	"gorm.io/gorm"
)

type Markdown struct {
	// mdid was cancelled and now type.Markdown is only a internal struct.
	//Mdid    uint `gorm:"uniqueIndex"`
	Title string `json:"md_title"`
	//Author  string `json:"md_author"`
	Content string `json:"md_content"`
	// cancelled
	//Type    consts.MarkdownItem
}

// internal use only; not exported to api;
type Notification struct {
	gorm.Model
	Md           Markdown `gorm:"embedded;embeddedPrefix:md_"`
	Nid          uint     `gorm:"uniqueIndex"`
	TitlePreview string
	PostBy       uint
	PostAt       uint
	// for marking update ops, use `gorm.UpdateAt`
	Levels consts.Levels `gorm:"serializer:json"`
}

// for api req/resp;
// Markdown is embedded so that `md_title` / `md_content` stay inline at the
// top level of the JSON object (see docs/api.v1.md).
type NotificationDTO struct {
	Markdown
	Nid          uint          `json:"nid"`
	TitlePreview string        `json:"title_preview"`
	PostBy       uint          `json:"post_by"`
	PostAt       uint          `json:"post_at"`
	Levels       consts.Levels `json:"levels"`
}

func TransNotificationDTO2Model(dto *NotificationDTO) *Notification {
	return &Notification{
		Nid:          dto.Nid,
		Md:           dto.Markdown,
		TitlePreview: dto.TitlePreview,
		PostBy:       dto.PostBy,
		PostAt:       dto.PostAt,
		Levels:       dto.Levels,
	}
}

func TransNotificationModel2DTO(n *Notification) *NotificationDTO {
	return &NotificationDTO{
		Markdown:     n.Md,
		Nid:          n.Nid,
		TitlePreview: n.TitlePreview,
		PostBy:       n.PostBy,
		PostAt:       n.PostAt,
		Levels:       n.Levels,
	}
}

func TransNotificationBatchDTO2Model(batch *[]NotificationDTO) *[]Notification {
	models := make([]Notification, len(*batch))
	for i, dto := range *batch {
		models[i] = *TransNotificationDTO2Model(&dto)
	}
	return &models
}

func TransNotificationBatchModel2DTO(batch *[]Notification) *[]NotificationDTO {
	dtos := make([]NotificationDTO, len(*batch))
	for i, n := range *batch {
		dtos[i] = *TransNotificationModel2DTO(&n)
	}
	return &dtos
}
