package model

// SubscriptionGroup orders candidate inbounds; it does not grant access to them.
type SubscriptionGroup struct {
	ID         uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Name       string `json:"name" gorm:"uniqueIndex;size:64;not null"`
	InboundIDs []uint `json:"inboundIds" gorm:"serializer:json;type:text;not null"`
	Region     string `json:"region" gorm:"size:2"`
}

type SubscriptionProfile struct {
	ID           uint                `json:"id" gorm:"primaryKey;autoIncrement"`
	Name         string              `json:"name" gorm:"uniqueIndex:idx_subscription_client_name,priority:2;size:64;not null"`
	ClientID     uint                `json:"clientId" gorm:"uniqueIndex:idx_subscription_client_name,priority:1;not null;uniqueIndex:idx_subscription_default,where:is_default = 1"`
	GroupIDs     []uint              `json:"groupIds" gorm:"serializer:json;type:text;not null"`
	InboundIDs   []uint              `json:"inboundIds" gorm:"serializer:json;type:text"`
	RemoteIDs    []uint              `json:"remoteIds" gorm:"serializer:json;type:text"`
	FollowClient bool                `json:"followClient" gorm:"not null;default:false"`
	IsDefault    bool                `json:"isDefault" gorm:"not null;default:false"`
	Enabled      bool                `json:"enabled" gorm:"not null"`
	Options      SubscriptionOptions `json:"options" gorm:"serializer:json;type:text;not null"`
	TemplateID   uint                `json:"templateId" gorm:"index;not null"`
	Secret       string              `json:"-" gorm:"size:48;not null"`
	ShareID      string              `json:"shareId" gorm:"-"`
}
