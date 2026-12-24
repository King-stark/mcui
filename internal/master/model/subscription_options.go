package model

type RenameRule struct {
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}

// SubscriptionOptions describes filters, ordering and display-name changes for a subscription.
type SubscriptionOptions struct {
	Include           string        `json:"include"`
	Exclude           string        `json:"exclude"`
	Protocols         []string      `json:"protocols"`
	Regions           []string      `json:"regions"`
	RenamePattern     string        `json:"renamePattern"`
	RenameReplacement string        `json:"renameReplacement"`
	RenameRules       []RenameRule  `json:"renameRules"`
	ClashOverride     string        `json:"clashOverride"`
	ClashRouting      *ClashRouting `json:"clashRouting,omitempty"`
	Prefix            string        `json:"prefix"`
	Suffix            string        `json:"suffix"`
	AddFlag           bool          `json:"addFlag"`
	Sort              string        `json:"sort"`
}
