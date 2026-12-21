package service_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestSOCKSBindingsAndSubscriptions(t *testing.T) {
	db := openReleaseTestDB(t)
	ctx := t.Context()
	node := model.Node{Name: "node", Enabled: true, PublicIPv6: "2001:db8::1", Cores: []model.NodeCore{
		{CoreType: proto.CoreXray, Installed: true}, {CoreType: proto.CoreSingbox, Installed: true},
	}}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	ibs := service.NewInboundService(db, nil)
	clients := service.NewClientService(db, nil)
	in := service.InboundInput{NodeID: node.ID, CoreType: proto.CoreXray, Port: 1080, Protocol: "socks5", ConnectIPFamily: "ipv6"}
	for _, raw := range []string{`{"auth":"noauth"}`, `{"accounts":[]}`, `{"users":[]}`, `{"udp":"true"}`} {
		in.Settings = json.RawMessage(raw)
		if _, err := ibs.CreateInbound(ctx, in); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	in.Settings = nil
	in.StreamSettings = json.RawMessage(`{"security":"tls"}`)
	if _, err := ibs.CreateInbound(ctx, in); err == nil {
		t.Fatal("accepted TLS on a plain SOCKS inbound")
	}
	in.StreamSettings = nil
	x, err := ibs.CreateInbound(ctx, in)
	if err != nil || x.Protocol != proto.ProtocolSOCKS {
		t.Fatal("create Xray SOCKS", err)
	}
	in.CoreType, in.Port, in.Protocol = proto.CoreSingbox, 1081, proto.ProtocolSOCKS
	s, err := ibs.CreateInbound(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	input := service.ClientInput{Email: "alice@example.org", Password: "p@ss:/#%+", InboundIDs: []uint{x.ID, s.ID}}
	cl, err := clients.CreateClient(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clients.UpdateClient(ctx, cl.ID, service.ClientInput{Password: strings.Repeat("密", 86)}); err == nil {
		t.Fatal("accepted password over 255 bytes on retained binding")
	}
	bundle, err := sub.NewService(db).BuildBySubID(cl.SubID)
	if err != nil || len(bundle.Links) != 2 || len(bundle.SingboxItems) != 2 {
		t.Fatal("incomplete subscription", err)
	}
	for i, link := range bundle.Links {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "socks5" || u.Hostname() != node.PublicIPv6 || u.User.Username() != input.Email {
			t.Fatal(link, err)
		}
		if pass, ok := u.User.Password(); !ok || pass != input.Password {
			t.Fatal("bad URI password")
		}
		ob := bundle.SingboxItems[i]
		if ob["type"] != "socks" || ob["version"] != "5" || ob["username"] != input.Email || ob["password"] != input.Password || ob["server"] != node.PublicIPv6 {
			t.Fatal(ob)
		}
		yaml := bundle.LinkItems[i].ClashConfig
		if !strings.Contains(yaml, "type: socks5") || !strings.Contains(yaml, "password: '"+input.Password+"'") {
			t.Fatal(yaml)
		}
		tcpOnly := bundle.LinkItems[i].CoreType == proto.CoreXray
		if (ob["network"] == "tcp") != tcpOnly || strings.Contains(yaml, "udp: false") != tcpOnly {
			t.Fatal("UDP mismatch", ob, yaml)
		}
	}
	off := false
	if _, err := clients.UpdateClient(ctx, cl.ID, service.ClientInput{Enable: &off}); err != nil {
		t.Fatal(err)
	}
	for _, core := range []proto.CoreType{proto.CoreXray, proto.CoreSingbox} {
		spec, err := service.NewReconcileService(db, nil).BuildDesiredSpec(node.ID, core)
		if err != nil || len(spec.Inbounds) != 1 || len(spec.Inbounds[0].Users) != 0 {
			t.Fatal("disabled client still present", core, err)
		}
	}
}
