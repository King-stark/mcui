package model

// SubscriptionRemote exposes only metadata. Both the source and the snapshot contain credentials.
type SubscriptionRemote struct {
	ID        uint          `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string        `json:"name" gorm:"uniqueIndex;size:64;not null"`
	URL       string        `json:"-" gorm:"not null"`
	Entries   []RemoteEntry `json:"-" gorm:"serializer:json;type:text;not null"`
	Count     int           `json:"count" gorm:"not null"`
	UpdatedAt int64         `json:"updatedAt" gorm:"autoUpdateTime:false;not null"`
}

type RemoteEntry struct {
	Name     string         `json:"name"`
	Protocol string         `json:"protocol"`
	Link     string         `json:"link,omitempty"`
	Clash    map[string]any `json:"clash,omitempty"`
}
