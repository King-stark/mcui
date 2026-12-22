package sub

import (
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

// SubscriptionPreview is collected only for the authenticated client links view.
// A row represents one expanded address, not one helper outbound (e.g. ShadowTLS).
type SubscriptionPreview struct {
	Status string         `json:"status"`
	Rows   []PreviewEntry `json:"rows"`
}

type PreviewEntry struct {
	InboundID uint               `json:"inboundId"`
	Name      string             `json:"name"`
	NodeName  string             `json:"nodeName"`
	Protocol  proto.ProtocolType `json:"protocol"`
	Raw       string             `json:"raw"`
	Clash     string             `json:"clash"`
	Singbox   string             `json:"singbox"`
	Surge     string             `json:"surge"`
	Loon      string             `json:"loon"`
	QX        string             `json:"qx"`
}

func (s *Service) BuildPreviewBySubID(subID string, appendNode bool) (*SubscriptionBundle, error) {
	return s.buildBySubID(subID, appendNode, &SubscriptionPreview{Status: "active", Rows: []PreviewEntry{}}, true)
}

func (p *SubscriptionPreview) record(ib model.Inbound, nodeName, name, raw, clash, singbox, surge, loon, qx string) {
	if p == nil {
		return
	}
	if name == "" {
		name = ib.Remark
	}
	p.Rows = append(p.Rows, PreviewEntry{
		InboundID: ib.ID, Name: name, NodeName: nodeName, Protocol: ib.Protocol,
		Raw: raw, Clash: clash, Singbox: singbox, Surge: surge, Loon: loon, QX: qx,
	})
}

func (p *SubscriptionPreview) skip(ib model.Inbound, nodeName, name, reason string) {
	p.record(ib, nodeName, name, reason, reason, reason, reason, reason, reason)
}

func formatResult(generated, excluded bool) string {
	switch {
	case generated:
		return "included"
	case excluded:
		return "excluded"
	default:
		return "unsupported"
	}
}
