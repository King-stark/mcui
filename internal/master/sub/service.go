package sub

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

type Service struct {
	db *gorm.DB
}

func NewService(gdb *gorm.DB) *Service {
	return &Service{db: gdb}
}

type ShareLinkItem struct {
	Region         string             `json:"-"`
	ClientLines    map[string]string  `json:"-"`
	CoreType       proto.CoreType     `json:"coreType"`
	NodeID         uint               `json:"nodeId"`
	NodeName       string             `json:"nodeName"`
	InboundID      uint               `json:"inboundId"`
	InboundRemark  string             `json:"inboundRemark"`
	Protocol       proto.ProtocolType `json:"protocol"`
	Port           int                `json:"port"`
	Link           string             `json:"link"`
	ClashConfig    string             `json:"clashConfig,omitempty"`
	YamabikoConfig string             `json:"yamabikoConfig,omitempty"`
}

type SubscriptionBundle struct {
	ClashRouting  *model.ClashRouting         `json:"-"`
	ClashOverride string                      `json:"-"`
	Template      *model.SubscriptionTemplate `json:"-"`
	Client        model.Client                `json:"client"`
	Links         []string                    `json:"links"`
	LinkItems     []ShareLinkItem             `json:"linkItems"`
	RawB64        string                      `json:"rawBase64"`
	SingboxItems  []map[string]any            `json:"-"`
	Preview       *SubscriptionPreview        `json:"preview,omitempty"`
}

func (s *Service) BuildBySubID(subID string, appendNode ...bool) (*SubscriptionBundle, error) {
	return s.buildBySubID(subID, len(appendNode) > 0 && appendNode[0], nil, false)
}

func (s *Service) buildBySubID(subID string, appendNode bool, preview *SubscriptionPreview, lists bool) (*SubscriptionBundle, error) {
	var bundle *SubscriptionBundle
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var cl model.Client
		if err := tx.Where("sub_id = ?", strings.TrimSpace(subID)).First(&cl).Error; err != nil {
			return err
		}
		var p model.SubscriptionProfile
		if err := tx.Where("client_id = ? AND is_default = 1", cl.ID).Limit(1).Find(&p).Error; err != nil {
			return err
		}
		reader := NewService(tx)
		var plan *profilePlan
		var err error
		if p.ID != 0 {
			// A disabled default must never fall back to the unrestricted client feed.
			plan = &profilePlan{}
			if p.Enabled {
				plan, err = reader.loadPlan(p)
				if err != nil {
					return err
				}
			}
		}
		bundle, err = reader.buildForClient(cl, appendNode, preview, lists, plan)
		return err
	})
	return bundle, err
}

func (s *Service) buildForClient(cl model.Client, appendNode bool, preview *SubscriptionPreview, lists bool, plan *profilePlan) (*SubscriptionBundle, error) {
	bundle := &SubscriptionBundle{
		Client:    cl,
		Links:     []string{},
		LinkItems: []ShareLinkItem{},
		Preview:   preview,
	}
	if plan != nil {
		bundle.Template = plan.template
		bundle.ClashRouting = plan.options.ClashRouting
		bundle.ClashOverride = plan.options.ClashOverride
	}
	status := "active"
	switch {
	case !cl.Enable:
		status = "disabled"
	case cl.ExpiryTime > 0 && time.Now().UnixMilli() >= cl.ExpiryTime:
		status = "expired"
	case cl.TotalBytes > 0 && cl.Up+cl.Down >= cl.TotalBytes:
		status = "exhausted"
	}
	if status != "active" {
		if preview != nil {
			preview.Status = status
		}
		return bundle, nil
	}

	var links []model.ClientInbound
	if err := s.db.Where("client_id = ?", cl.ID).Order("inbound_id ASC").Find(&links).Error; err != nil {
		return nil, err
	}

	ibIDs := make([]uint, len(links))
	bindingByInbound := make(map[uint]model.ClientInbound, len(links))
	for i, lk := range links {
		ibIDs[i] = lk.InboundID
		bindingByInbound[lk.InboundID] = lk
	}

	var inbounds []model.Inbound
	query := s.db.Where("id IN ?", ibIDs)
	if preview == nil {
		query = query.Where("enable = ?", true)
	}
	if err := query.Order("sort_order ASC, id ASC").Find(&inbounds).Error; err != nil {
		return nil, err
	}

	var hostRules []model.InboundHostRule
	if err := s.db.Where("inbound_id IN ? AND enable = ?", ibIDs, true).Order("sort_order ASC, id ASC").Find(&hostRules).Error; err != nil {
		return nil, err
	}
	hostRulesByInbound := make(map[uint][]model.InboundHostRule)
	for _, hr := range hostRules {
		hostRulesByInbound[hr.InboundID] = append(hostRulesByInbound[hr.InboundID], hr)
	}

	var nodes []model.Node
	if err := s.db.Where("enabled = ?", true).Find(&nodes).Error; err != nil {
		return nil, err
	}
	nodeMap := make(map[uint]model.Node, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = n
	}

	var entries []selectedEntry
	var rename func(string, string) string
	var regions map[uint]string
	if plan != nil {
		if plan.followClient {
			ids := make([]uint, 0, len(inbounds))
			for _, ib := range inbounds {
				ids = append(ids, ib.ID)
			}
			plan.groups = append(plan.groups, model.SubscriptionGroup{InboundIDs: ids})
		}
		remotes, err := s.loadRemotes(plan.remoteIDs)
		if err != nil {
			return nil, err
		}
		entries = selectEntries(inbounds, plan.groups, nodeMap, remotes, plan.options)
		regions = InboundRegions(plan.groups)
		rename = NewProfileNamer(plan.options)
	} else {
		for i := range inbounds {
			entries = append(entries, selectedEntry{inbound: &inbounds[i]})
		}
	}
	if lists {
		if err := s.setShadowsocksCounts(inbounds); err != nil {
			return nil, err
		}
	}
	remarkCounts := make(map[string]int)
	for _, entry := range entries {
		ib := entry.inbound
		if ib == nil {
			continue
		}
		if _, ok := nodeMap[ib.NodeID]; ok && ib.Enable {
			remarkCounts[ib.Remark]++
		}
	}
	usedNames := map[string]bool{"proxy": true, "auto": true, "direct": true}
	if plan != nil {
		// A replacement can reduce the entire name to a built-in group or policy.
		for _, name := range []string{"Proxy", "Auto", "DIRECT", "REJECT", "REJECT-DROP", "PASS", "GLOBAL", "COMPATIBLE", "mixed-in"} {
			usedNames[name] = true
		}
	}
	appendEntry := func(node model.Node, ib model.Inbound, host, flow, displayRemark, remark string, exclude map[string]bool) {
		if rename != nil {
			remark = rename(remark, regions[ib.ID])
		}
		base := remark
		for suffix := 0; usedNames[remark] || usedNames[remark+" (ShadowTLS)"]; suffix++ {
			remark = fmt.Sprintf("%s [%d-%d]", base, ib.ID, suffix)
		}
		usedNames[remark] = true
		usedNames[remark+" (ShadowTLS)"] = true
		if plan != nil {
			// Keep the profile's HTML and info labels in sync with its exported names.
			displayRemark = remark
		}

		var uri, clashCfg, yamabikoCfg string
		var sbItems []map[string]any
		if ib.Protocol == proto.ProtocolTsubasa {
			if !exclude["raw"] {
				uri, yamabikoCfg = buildTsubasaShare(ib, cl.Password, bindingByInbound[ib.ID].TunnelIP, host, remark)
			}
		} else {
			if !exclude["raw"] {
				uri = buildShareLink(ib, cl, host, flow, remark)
			}
			if !exclude["clash"] {
				clashCfg = buildClashConfig(ib, cl, host, flow, remark)
			}
			if !exclude["singbox"] {
				sbItems = buildSingboxOutbounds(ib, cl, host, flow, remark)
			}
		}
		var lines map[string]string
		if lists {
			lines = ClientLines(ib, cl, host, remark)
			for format := range lines {
				if exclude[format] {
					delete(lines, format)
				}
			}
		}
		if preview != nil {
			preview.record(ib, node.Name, remark,
				formatResult(uri != "", exclude["raw"]),
				formatResult(clashCfg != "", exclude["clash"]),
				formatResult(len(sbItems) > 0, exclude["singbox"]),
				formatResult(lines["surge"] != "", exclude["surge"]),
				formatResult(lines["loon"] != "", exclude["loon"]),
				formatResult(lines["qx"] != "", exclude["qx"]))
		}
		if uri != "" {
			bundle.Links = append(bundle.Links, uri)
		}
		if uri != "" || clashCfg != "" || len(sbItems) > 0 || len(lines) > 0 {
			bundle.LinkItems = append(bundle.LinkItems, ShareLinkItem{
				Region:         regions[ib.ID],
				ClientLines:    lines,
				CoreType:       ib.CoreType,
				NodeID:         node.ID,
				NodeName:       node.Name,
				InboundID:      ib.ID,
				InboundRemark:  displayRemark,
				Protocol:       ib.Protocol,
				Port:           ib.Port,
				Link:           uri,
				ClashConfig:    clashCfg,
				YamabikoConfig: yamabikoCfg,
			})
		}
		if len(sbItems) > 0 {
			bundle.SingboxItems = append(bundle.SingboxItems, sbItems...)
		}
	}

	for i, entry := range entries {
		if entry.remote != nil {
			bundle.appendRemote(entry, i, rename, usedNames)
			continue
		}
		ib := *entry.inbound
		node, ok := nodeMap[ib.NodeID]
		if !ib.Enable {
			preview.skip(ib, node.Name, "", "inbound_disabled")
			continue
		}
		if !ok {
			preview.skip(ib, "", "", "node_unavailable")
			continue
		}
		flow := cl.Flow
		if ov := bindingByInbound[ib.ID].FlowOverride; ov == "none" {
			flow = ""
		} else if ov != "" {
			flow = ov
		}

		rules := hostRulesByInbound[ib.ID]
		if len(rules) > 0 {
			for _, rule := range rules {
				addrs := splitHostRuleAddresses(rule.Address)
				baseRemark := strings.TrimSpace(rule.Remark)
				if baseRemark == "" {
					baseRemark = ib.Remark
				}
				if len(addrs) == 0 {
					preview.skip(ib, node.Name, baseRemark, "invalid_host_rule")
					continue
				}
				exclude := parseExcludeSubTypes(rule.ExcludeSubTypes)
				baseEffIb := applyHostRuleToInbound(ib, rule)
				for idx, rawAddr := range addrs {
					displayRemark := baseRemark
					if len(addrs) > 1 {
						displayRemark = fmt.Sprintf("%s #%d", baseRemark, idx+1)
					}
					parsedHost, addrPort, perr := parseHostRuleAddress(rawAddr)
					effHost := formatURLHost(parsedHost)
					if perr != nil || effHost == "" {
						preview.skip(ib, node.Name, displayRemark, "invalid_host_rule")
						continue
					}
					effIb := baseEffIb
					if addrPort > 0 {
						effIb.Port = addrPort
						if effIb.CoreType == proto.CoreMita {
							effIb.Settings = clearMieruPortRange(effIb.Settings)
						}
					}
					remark := displayRemark + "-" + cl.Email
					if appendNode && remarkCounts[ib.Remark] > 1 && strings.TrimSpace(rule.Remark) == "" {
						remark += " - " + node.Name
					}
					appendEntry(node, effIb, effHost, flow, displayRemark, remark, exclude)
				}
			}
			continue
		}

		family := ib.ConnectIPFamily
		if family == "" {
			family = "ipv4"
		}
		host := resolveNodeHost(node, family)
		if host == "" {
			preview.skip(ib, node.Name, "", "missing_address")
			continue
		}
		remark := fmt.Sprintf("%s-%s", ib.Remark, cl.Email)
		if family == "ipv6" {
			remark = fmt.Sprintf("[IPv6] %s-%s-%s", node.Name, ib.Remark, cl.Email)
		}
		if appendNode && remarkCounts[ib.Remark] > 1 {
			remark += " - " + node.Name
		}
		appendEntry(node, ib, host, flow, ib.Remark, remark, nil)
	}

	joined := strings.Join(bundle.Links, "\n")
	bundle.RawB64 = base64.StdEncoding.EncodeToString([]byte(joined))
	return bundle, nil
}

func resolveNodeHost(n model.Node, family string) string {
	if host := strings.TrimSpace(n.PublicHost); host != "" {
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if ip == nil {
			return host
		}
		if family == "ipv4" && ip.To4() != nil {
			return ip.String()
		}
		if family == "ipv6" && ip.To4() == nil {
			return "[" + ip.String() + "]"
		}
	}
	if family == "ipv6" {
		if ip := net.ParseIP(strings.Trim(strings.TrimSpace(n.PublicIPv6), "[]")); ip != nil && ip.To4() == nil {
			return "[" + ip.String() + "]"
		}
		return ""
	}
	if ip := net.ParseIP(strings.TrimSpace(n.PublicIPv4)); ip != nil && ip.To4() != nil {
		return ip.String()
	}
	return ""
}

func buildShareLink(ib model.Inbound, cl model.Client, host, flow, remark string) string {
	var stream map[string]any
	_ = json.Unmarshal([]byte(ib.StreamSettings), &stream)
	var settings map[string]any
	_ = json.Unmarshal([]byte(ib.Settings), &settings)

	network := strField(stream, "network", "tcp")
	security := strField(stream, "security", "none")

	switch ib.Protocol {
	case proto.ProtocolMieru:
		q := url.Values{}
		port := strField(settings, "portRange", fmt.Sprint(ib.Port))
		q.Set("port", port)
		q.Set("protocol", strings.ToUpper(network))
		q.Set("profile", remark)
		if mtu, ok := settings["mtu"].(float64); ok && mtu > 0 {
			q.Set("mtu", fmt.Sprint(int(mtu)))
		}
		if v := strField(settings, "multiplexing", ""); v != "" {
			q.Set("multiplexing", v)
		}
		if v := strField(settings, "handshakeMode", ""); v != "" {
			q.Set("handshake-mode", v)
		}
		if v := strField(settings, "clientTrafficPattern", ""); v != "" {
			q.Set("traffic-pattern", v)
		}
		u := url.URL{Scheme: "mierus", User: url.UserPassword(cl.Email, cl.Password), Host: host, RawQuery: q.Encode(), Fragment: remark}
		return u.String()
	case proto.ProtocolVLESS:
		q := url.Values{}
		q.Set("type", network)
		q.Set("encryption", strField(settings, "encryption", "none"))
		q.Set("security", security)
		if flow != "" {
			q.Set("flow", flow)
		}
		applyStreamQuery(q, network, security, stream)
		return fmt.Sprintf("vless://%s@%s:%d?%s#%s",
			url.PathEscape(cl.UUID), host, ib.Port, q.Encode(), url.PathEscape(remark))

	case proto.ProtocolTrojan:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		q := url.Values{}
		q.Set("type", network)
		q.Set("security", security)
		applyStreamQuery(q, network, security, stream)
		return fmt.Sprintf("trojan://%s@%s:%d?%s#%s",
			url.PathEscape(pwd), host, ib.Port, q.Encode(), url.PathEscape(remark))

	case proto.ProtocolVMess:
		vmessObj := map[string]any{
			"v":    "2",
			"ps":   remark,
			"add":  strings.Trim(host, "[]"),
			"port": fmt.Sprintf("%d", ib.Port),
			"id":   cl.UUID,
			"aid":  "0",
			"scy":  "auto",
			"net":  network,
			"type": "none",
			"tls":  "",
		}
		if security == "tls" {
			vmessObj["tls"] = "tls"
			if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
				if sni := strField(tlsMap, "serverName", ""); sni != "" {
					vmessObj["sni"] = sni
				}
			}
		}
		if network == "ws" {
			if wsMap, ok := stream["wsSettings"].(map[string]any); ok {
				vmessObj["path"] = strField(wsMap, "path", "/")
				if headers, ok := wsMap["headers"].(map[string]any); ok {
					vmessObj["host"] = strField(headers, "Host", "")
				}
			}
		}
		raw, _ := json.Marshal(vmessObj)
		return "vmess://" + base64.StdEncoding.EncodeToString(raw)

	case proto.ProtocolHysteria2:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		q := url.Values{}
		if sni := tlsSNI(stream); sni != "" {
			q.Set("sni", sni)
		}
		if tlsInsecure(stream) {
			q.Set("insecure", "1")
		}
		obfsType := strField(settings, "obfsType", "")
		obfsPwd := strField(settings, "obfsPassword", "")
		if obfsMap, ok := settings["obfs"].(map[string]any); ok {
			if obfsType == "" {
				obfsType = strField(obfsMap, "type", "")
			}
			if obfsPwd == "" {
				obfsPwd = strField(obfsMap, "password", "")
			}
		}
		if obfsType != "" {
			q.Set("obfs", obfsType)
			if obfsPwd != "" {
				q.Set("obfs-password", obfsPwd)
			}
		}
		if mport := strField(settings, "hopPorts", ""); mport != "" {
			q.Set("mport", mport)
		}
		u := url.URL{
			Scheme:   "hysteria2",
			User:     url.User(pwd),
			Host:     fmt.Sprintf("%s:%d", host, ib.Port),
			Path:     "/",
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case proto.ProtocolTUIC:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		q := url.Values{}
		q.Set("congestion_control", strField(settings, "congestionControl", strField(settings, "congestion_control", "bbr")))
		q.Set("udp_relay_mode", strField(settings, "udpRelayMode", strField(settings, "udp_relay_mode", "native")))
		alpn := tlsFirstALPN(stream)
		if alpn == "" {
			alpn = "h3"
		}
		q.Set("alpn", alpn)
		if sni := tlsSNI(stream); sni != "" {
			q.Set("sni", sni)
		}
		if tlsInsecure(stream) {
			q.Set("allow_insecure", "1")
		}
		u := url.URL{
			Scheme:   "tuic",
			User:     url.UserPassword(cl.UUID, pwd),
			Host:     fmt.Sprintf("%s:%d", host, ib.Port),
			Path:     "/",
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case proto.ProtocolAnyTLS:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		q := url.Values{}
		if sni := tlsSNI(stream); sni != "" {
			q.Set("sni", sni)
		}
		if tlsInsecure(stream) {
			q.Set("insecure", "1")
		}
		u := url.URL{
			Scheme:   "anytls",
			User:     url.User(pwd),
			Host:     fmt.Sprintf("%s:%d", host, ib.Port),
			Path:     "/",
			RawQuery: q.Encode(),
			Fragment: remark,
		}
		return u.String()

	case proto.ProtocolSOCKS:
		u := url.URL{
			Scheme:   "socks5",
			User:     url.UserPassword(cl.Email, cl.Password),
			Host:     fmt.Sprintf("%s:%d", host, ib.Port),
			Fragment: remark,
		}
		return u.String()

	case proto.ProtocolNaive:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		u := url.URL{
			Scheme:   "naive+https",
			User:     url.UserPassword(cl.Email, pwd),
			Host:     fmt.Sprintf("%s:%d", host, ib.Port),
			Fragment: remark,
		}
		return u.String()

	case proto.ProtocolShadowsocks:
		method := strField(settings, "method", "chacha20-ietf-poly1305")
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		pluginQuery := ""
		if strings.EqualFold(security, "shadowtls") {
			stMap := shadowtlsMap(settings, stream)
			stHost := strField(stMap, "handshakeServer", strField(stMap, "server", "gateway.icloud.com"))
			pluginVal := fmt.Sprintf("shadow-tls;host=%s;password=%s;version=3", stHost, pwd)
			q := url.Values{}
			q.Set("plugin", pluginVal)
			pluginQuery = "?" + q.Encode()
		}
		if strings.HasPrefix(method, "2022-blake3-") {
			serverKey := strField(settings, "password", "")
			if serverKey == "" {
				return ""
			}
			if method == "2022-blake3-chacha20-poly1305" {
				pwd = serverKey
			} else {
				pwd = serverKey + ":" + crypto.Shadowsocks2022UserKey(method, pwd)
			}
			return fmt.Sprintf("ss://%s:%s@%s:%d%s#%s", url.QueryEscape(method), url.QueryEscape(pwd), host, ib.Port, pluginQuery, url.PathEscape(remark))
		}
		if serverPwd := strField(settings, "password", ""); serverPwd != "" && ib.CoreType == proto.CoreSingbox {
			pwd = serverPwd
		}
		cred := base64.RawURLEncoding.EncodeToString([]byte(method + ":" + pwd))
		return fmt.Sprintf("ss://%s@%s:%d%s#%s", cred, host, ib.Port, pluginQuery, url.PathEscape(remark))
	}
	return ""
}

func applyStreamQuery(q url.Values, network, security string, stream map[string]any) {
	switch network {
	case "ws":
		if wsMap, ok := stream["wsSettings"].(map[string]any); ok {
			if p := strField(wsMap, "path", ""); p != "" {
				q.Set("path", p)
			}
			if h := strField(wsMap, "host", ""); h != "" {
				q.Set("host", h)
			} else if hdrs, ok := wsMap["headers"].(map[string]any); ok {
				if hh := strField(hdrs, "Host", ""); hh != "" {
					q.Set("host", hh)
				}
			}
		}
	case "grpc":
		if gMap, ok := stream["grpcSettings"].(map[string]any); ok {
			if sn := strField(gMap, "serviceName", ""); sn != "" {
				q.Set("serviceName", sn)
			}
		}
	case "xhttp":
		if xMap, ok := stream["xhttpSettings"].(map[string]any); ok {
			if p := strField(xMap, "path", ""); p != "" {
				q.Set("path", p)
			}
			if h := strField(xMap, "host", ""); h != "" {
				q.Set("host", h)
			}
			if m := strField(xMap, "mode", ""); m != "" {
				q.Set("mode", m)
			}
		}
	case "httpupgrade":
		if huMap, ok := stream["httpupgradeSettings"].(map[string]any); ok {
			if p := strField(huMap, "path", ""); p != "" {
				q.Set("path", p)
			}
			if h := strField(huMap, "host", ""); h != "" {
				q.Set("host", h)
			}
		}
	}

	switch security {
	case "tls":
		if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
			if sni := strField(tlsMap, "serverName", ""); sni != "" {
				q.Set("sni", sni)
			}
			if fp := strField(tlsMap, "fingerprint", ""); fp != "" {
				q.Set("fp", fp)
			}
			if list, ok := tlsMap["alpn"].([]any); ok && len(list) > 0 {
				var alpnVals []string
				for _, item := range list {
					if sv, ok := item.(string); ok && strings.TrimSpace(sv) != "" {
						alpnVals = append(alpnVals, strings.TrimSpace(sv))
					}
				}
				if len(alpnVals) > 0 {
					q.Set("alpn", strings.Join(alpnVals, ","))
				}
			}
			if tlsInsecure(stream) {
				q.Set("allowInsecure", "1")
			}
		}
	case "reality":
		if rMap, ok := stream["realitySettings"].(map[string]any); ok {
			if pbk := strField(rMap, "publicKey", ""); pbk != "" {
				q.Set("pbk", pbk)
			}
			if sni := strField(rMap, "serverName", ""); sni != "" {
				q.Set("sni", sni)
			} else if names, ok := rMap["serverNames"].([]any); ok && len(names) > 0 {
				if first, ok := names[0].(string); ok && first != "" {
					q.Set("sni", first)
				}
			}
			if sid := strField(rMap, "shortId", ""); sid != "" {
				q.Set("sid", sid)
			} else if sids, ok := rMap["shortIds"].([]any); ok && len(sids) > 0 {
				if first, ok := sids[0].(string); ok {
					q.Set("sid", first)
				}
			}
			fp := strField(rMap, "fingerprint", "chrome")
			q.Set("fp", fp)
			if spx := strField(rMap, "spiderX", ""); spx != "" {
				q.Set("spx", spx)
			}
		}
	}
}

func strField(m map[string]any, key, fallback string) string {
	if m == nil {
		return fallback
	}
	if v, ok := m[key].(string); ok && v != "" {
		return v
	}
	return fallback
}

func tlsSNI(stream map[string]any) string {
	if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
		return strField(tlsMap, "serverName", strField(tlsMap, "server_name", ""))
	}
	return ""
}

func tlsInsecure(stream map[string]any) bool {
	if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
		if v, ok := tlsMap["insecure"].(bool); ok && v {
			return true
		}
		if v, ok := tlsMap["selfSigned"].(bool); ok && v {
			return true
		}
		if v, ok := tlsMap["self_signed"].(bool); ok && v {
			return true
		}
	}
	return false
}

func tlsFirstALPN(stream map[string]any) string {
	if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
		if list, ok := tlsMap["alpn"].([]any); ok && len(list) > 0 {
			if s, ok := list[0].(string); ok {
				return s
			}
		}
	}
	return ""
}

func shadowtlsMap(settings, stream map[string]any) map[string]any {
	if stMap, ok := stream["shadowtlsSettings"].(map[string]any); ok && stMap != nil {
		return stMap
	}
	if stMap, ok := settings["shadowtls"].(map[string]any); ok && stMap != nil {
		return stMap
	}
	return nil
}

func splitHostRuleAddresses(raw string) []string {
	raw = strings.ReplaceAll(raw, ",", "\n")
	raw = strings.ReplaceAll(raw, ";", "\n")
	parts := strings.Split(raw, "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseHostRuleAddress(raw string) (string, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, fmt.Errorf("empty address")
	}
	if h, pStr, err := net.SplitHostPort(trimmed); err == nil {
		h = strings.TrimSpace(h)
		if h == "" {
			return "", 0, fmt.Errorf("missing host in %q", raw)
		}
		p, perr := strconv.Atoi(strings.TrimSpace(pStr))
		if perr != nil || p < 1 || p > 65535 {
			return "", 0, fmt.Errorf("invalid port in %q", raw)
		}
		return h, p, nil
	}
	bare := strings.TrimSpace(strings.Trim(trimmed, "[]"))
	if ip := net.ParseIP(bare); ip != nil && ip.To4() == nil {
		return ip.String(), 0, nil
	}
	if strings.ContainsAny(trimmed, ":[]") {
		return "", 0, fmt.Errorf("invalid address %q", raw)
	}
	return trimmed, 0, nil
}

func formatURLHost(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return ""
	}
	bare := strings.Trim(trimmed, "[]")
	if ip := net.ParseIP(bare); ip != nil && ip.To4() == nil {
		return "[" + ip.String() + "]"
	}
	return bare
}

func parseExcludeSubTypes(raw string) map[string]bool {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make(map[string]bool)
	for _, p := range strings.Split(raw, ",") {
		if k := strings.ToLower(strings.TrimSpace(p)); k != "" {
			out[k] = true
		}
	}
	return out
}

func ensureSubMap(parent map[string]any, key string) map[string]any {
	if m, ok := parent[key].(map[string]any); ok && m != nil {
		return m
	}
	m := make(map[string]any)
	parent[key] = m
	return m
}

func clearMieruPortRange(rawSettings string) string {
	var settings map[string]any
	if err := json.Unmarshal([]byte(rawSettings), &settings); err != nil || settings == nil {
		return rawSettings
	}
	delete(settings, "portRange")
	if raw, err := json.Marshal(settings); err == nil {
		return string(raw)
	}
	return rawSettings
}

func applyHostRuleToInbound(ib model.Inbound, rule model.InboundHostRule) model.Inbound {
	eff := ib
	if rule.Port > 0 {
		eff.Port = rule.Port
		if eff.CoreType == proto.CoreMita {
			eff.Settings = clearMieruPortRange(eff.Settings)
		}
	}
	var stream map[string]any
	if err := json.Unmarshal([]byte(ib.StreamSettings), &stream); err != nil || stream == nil {
		stream = make(map[string]any)
	}
	sec := strings.ToLower(strings.TrimSpace(rule.Security))
	if sec != "" && sec != "same" {
		stream["security"] = sec
	}
	effSec := strings.ToLower(strField(stream, "security", "none"))
	effNet := strings.ToLower(strField(stream, "network", "tcp"))

	if sni := strings.TrimSpace(rule.SNI); sni != "" {
		if effSec == "reality" {
			rMap := ensureSubMap(stream, "realitySettings")
			rMap["serverName"] = sni
			rMap["serverNames"] = []any{sni}
		} else {
			tlsMap := ensureSubMap(stream, "tlsSettings")
			tlsMap["serverName"] = sni
		}
	}
	if fp := strings.TrimSpace(rule.Fingerprint); fp != "" {
		if effSec == "reality" {
			rMap := ensureSubMap(stream, "realitySettings")
			rMap["fingerprint"] = fp
		} else {
			tlsMap := ensureSubMap(stream, "tlsSettings")
			tlsMap["fingerprint"] = fp
		}
	}
	if alpnRaw := strings.TrimSpace(rule.ALPN); alpnRaw != "" {
		var alpnList []any
		for _, item := range strings.Split(alpnRaw, ",") {
			if s := strings.TrimSpace(item); s != "" {
				alpnList = append(alpnList, s)
			}
		}
		if len(alpnList) > 0 {
			tlsMap := ensureSubMap(stream, "tlsSettings")
			tlsMap["alpn"] = alpnList
		}
	}
	if ai := strings.ToLower(strings.TrimSpace(rule.AllowInsecure)); ai == "true" || ai == "false" {
		tlsMap := ensureSubMap(stream, "tlsSettings")
		tlsMap["insecure"] = ai == "true"
		if ai == "false" {
			delete(tlsMap, "selfSigned")
			delete(tlsMap, "self_signed")
		}
	}
	if hh := strings.TrimSpace(rule.HostHeader); hh != "" {
		switch effNet {
		case "ws":
			wsMap := ensureSubMap(stream, "wsSettings")
			wsMap["host"] = hh
			hdrs := ensureSubMap(wsMap, "headers")
			hdrs["Host"] = hh
		case "httpupgrade":
			huMap := ensureSubMap(stream, "httpupgradeSettings")
			huMap["host"] = hh
		case "xhttp":
			xMap := ensureSubMap(stream, "xhttpSettings")
			xMap["host"] = hh
		}
	}
	if p := strings.TrimSpace(rule.Path); p != "" {
		switch effNet {
		case "ws":
			wsMap := ensureSubMap(stream, "wsSettings")
			wsMap["path"] = p
		case "httpupgrade":
			huMap := ensureSubMap(stream, "httpupgradeSettings")
			huMap["path"] = p
		case "xhttp":
			xMap := ensureSubMap(stream, "xhttpSettings")
			xMap["path"] = p
		case "grpc":
			gMap := ensureSubMap(stream, "grpcSettings")
			gMap["serviceName"] = p
		}
	}
	if raw, err := json.Marshal(stream); err == nil {
		eff.StreamSettings = string(raw)
	}
	return eff
}
