package sub

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

// Delivery reads only the last successful snapshots, never the source URLs.
func (s *Service) loadRemotes(ids []uint) ([]model.SubscriptionRemote, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.SubscriptionRemote
	if err := s.db.Select("id", "name", "entries").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	ordered := make([]model.SubscriptionRemote, 0, len(ids))
	for _, id := range ids {
		index := slices.IndexFunc(rows, func(row model.SubscriptionRemote) bool { return row.ID == id })
		if index < 0 {
			return nil, gorm.ErrRecordNotFound
		}
		ordered = append(ordered, rows[index])
	}
	return ordered, nil
}

func remoteLink(e *model.RemoteEntry, name string) string {
	if e.Link == "" || name == e.Name {
		return e.Link
	}
	link, _, _ := strings.Cut(e.Link, "#")
	if body, ok := strings.CutPrefix(link, "vmess://"); ok {
		raw, err := remoteBase64(body)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || fields == nil {
			return ""
		}
		for k := range fields {
			if strings.EqualFold(k, "ps") {
				delete(fields, k)
			}
		}
		fields["ps"], _ = json.Marshal(name)
		data, _ := json.Marshal(fields)
		return "vmess://" + base64.StdEncoding.EncodeToString(data)
	}
	return link + "#" + url.PathEscape(name)
}

// Keep the first line in the same form as buildClashConfig. The remaining
// values are JSON (valid YAML flow values), never untrusted YAML fragments.
func remoteClashConfig(fields map[string]any, name string) string {
	if len(fields) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("- name: " + yamlString(name))
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if key == "name" || !slices.Contains(remoteClashKeys["proxy"], key) {
			continue
		}
		value, err := json.Marshal(fields[key])
		if err != nil {
			return ""
		}
		fmt.Fprintf(&b, "\n  %s: %s", key, value)
	}
	return b.String()
}

func (b *SubscriptionBundle) appendRemote(entry selectedEntry, index int, rename func(string, string) string, used map[string]bool) {
	e := entry.remote
	base := rename(e.Name, "")
	name := base
	for n := index + 1; used[name] || used[name+" (ShadowTLS)"]; n++ {
		name = fmt.Sprintf("%s [remote-%d]", base, n)
	}
	used[name] = true
	item := ShareLinkItem{NodeName: entry.source, InboundRemark: name, Protocol: proto.ProtocolType(e.Protocol), Link: remoteLink(e, name), ClashConfig: remoteClashConfig(e.Clash, name)}
	b.Preview.record(model.Inbound{Protocol: item.Protocol}, entry.source, name, formatResult(item.Link != "", false), formatResult(item.ClashConfig != "", false), "unsupported", "unsupported", "unsupported", "unsupported")
	if item.Link != "" {
		b.Links = append(b.Links, item.Link)
	}
	if item.Link != "" || item.ClashConfig != "" {
		b.LinkItems = append(b.LinkItems, item)
	}
}
