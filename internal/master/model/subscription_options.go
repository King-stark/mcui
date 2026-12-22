package model

// SubscriptionOptions describes filters, ordering and display-name changes for a subscription.
type SubscriptionOptions struct {
	Include           string   `json:"include"`
	Exclude           string   `json:"exclude"`
	Protocols         []string `json:"protocols"`
	Regions           []string `json:"regions"`
	RenamePattern     string   `json:"renamePattern"`
	RenameReplacement string   `json:"renameReplacement"`
	Prefix            string   `json:"prefix"`
	Suffix            string   `json:"suffix"`
	AddFlag           bool     `json:"addFlag"`
	Sort              string   `json:"sort"`
}
