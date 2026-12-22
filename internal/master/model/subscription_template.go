package model

// SubscriptionTemplate customizes a built-in renderer, never executable template text.
// ID zero on a subscription profile selects the original built-in defaults.
type SubscriptionTemplate struct {
	ID              uint   `json:"id" gorm:"primaryKey;autoIncrement"`
	Name            string `json:"name" gorm:"uniqueIndex;size:64;not null"`
	Format          string `json:"format" gorm:"size:16;not null"`
	GroupName       string `json:"groupName" gorm:"size:64;not null"`
	MixedPort       int    `json:"mixedPort" gorm:"not null"`
	TestURL         string `json:"testUrl" gorm:"size:512;not null"`
	IntervalSeconds int    `json:"intervalSeconds" gorm:"not null"`
}
