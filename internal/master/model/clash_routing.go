package model

// ClashRouting is embedded in the profile's options JSON. URLs are public:
// the receiving Mihomo client, not the master, downloads rule sets.
type ClashRouting struct {
	Preset       string          `json:"preset"`
	Interval     int             `json:"interval"`
	RegionGroups bool            `json:"regionGroups"`
	Disabled     []string        `json:"disabled"`
	Groups       []ClashGroup    `json:"groups"`
	Providers    []ClashProvider `json:"providers"`
}

type ClashGroup struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Region string `json:"region"`
	Filter string `json:"filter"`
}

type ClashProvider struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Behavior string `json:"behavior"`
	Format   string `json:"format"`
	Target   string `json:"target"`
	Interval int    `json:"interval"`
}
