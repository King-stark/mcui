package service

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openEcosystemTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	// SQLite :memory: is private to a connection. The asynchronous token usage
	// update and the assertions must use the same database as the migrations.
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := gdb.AutoMigrate(
		&model.User{},
		&model.Node{},
		&model.NodeCore{},
		&model.Inbound{},
		&model.Client{},
		&model.ClientInbound{},
		&model.Setting{},
		&model.NodeXrayConfig{},
		&model.NodeSingboxConfig{},
		&model.ManagedCertificate{},
		&model.InboundHostRule{},
		&model.RealityWatch{},
		&model.APIToken{},
	); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}
	return gdb
}

func TestInboundSortCloneMoveAndHostRules(t *testing.T) {
	gdb := openEcosystemTestDB(t)
	n1 := model.Node{Name: "jp-1", PublicHost: "jp1.example.com", Enabled: true}
	n2 := model.Node{Name: "sg-1", PublicHost: "sg1.example.com", Enabled: true}
	if err := gdb.Create(&n1).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&n2).Error; err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.NodeCore{NodeID: n1.ID, CoreType: proto.CoreXray, Installed: true})
	gdb.Create(&model.NodeCore{NodeID: n2.ID, CoreType: proto.CoreXray, Installed: true})

	ibSvc := NewInboundService(gdb, nil)
	clSvc := NewClientService(gdb, nil)
	hrSvc := NewHostRuleService(gdb)

	ib1, err := ibSvc.CreateInbound(context.Background(), InboundInput{
		NodeID:   n1.ID,
		CoreType: proto.CoreXray,
		Remark:   "vless-reality",
		Port:     443,
		Protocol: proto.ProtocolVLESS,
		Settings: json.RawMessage(`{"decryption":"none","fallbacks":[{"dest":"127.0.0.1:8080","xver":1}]}`),
		StreamSettings: json.RawMessage(`{
			"network":"tcp","security":"reality",
			"realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"priv","publicKey":"pub","shortIds":["a1"]},
			"sockopt":{"acceptProxyProtocol":true}
		}`),
		Sniffing: json.RawMessage(`{"enabled":true,"destOverride":["http","tls"],"routeOnly":true}`),
	})
	if err != nil {
		t.Fatalf("create inbound 1: %v", err)
	}
	ib2, err := ibSvc.CreateInbound(context.Background(), InboundInput{
		NodeID:         n1.ID,
		CoreType:       proto.CoreXray,
		Remark:         "vless-httpupgrade",
		Port:           8443,
		Protocol:       proto.ProtocolVLESS,
		StreamSettings: json.RawMessage(`{"network":"httpupgrade","security":"tls","httpupgradeSettings":{"path":"/hu","host":"cdn.example.com"}}`),
	})
	if err != nil {
		t.Fatalf("create inbound 2: %v", err)
	}

	// Host rule CRUD (including per-address ports and validation)
	rule, err := hrSvc.Create(ib1.ID, HostRuleInput{
		Remark:   "CF-Edge",
		Address:  "1.2.3.4:20001, [2001:db8::1]:20002, 2001:db8::2",
		Port:     8443,
		Security: "tls",
		SNI:      "edge.example.com",
	})
	if err != nil {
		t.Fatalf("create host rule: %v", err)
	}
	if rule.InboundID != ib1.ID || rule.Port != 8443 || rule.Address != "1.2.3.4:20001\n[2001:db8::1]:20002\n2001:db8::2" {
		t.Fatalf("unexpected rule: %+v", rule)
	}
	if _, err := hrSvc.Create(ib1.ID, HostRuleInput{Address: "bad.example.com:70000"}); err == nil {
		t.Fatalf("expected error for out-of-range per-address port")
	}
	if _, err := hrSvc.Create(ib1.ID, HostRuleInput{Address: ":443"}); err == nil {
		t.Fatalf("expected error for missing host with port")
	}

	// Client with per-inbound FlowOverride (including "none")
	cl, err := clSvc.CreateClient(context.Background(), ClientInput{
		Email:      "alice@example.com",
		Flow:       "xtls-rprx-vision",
		InboundIDs: []uint{ib1.ID, ib2.ID},
		FlowOverrides: map[uint]string{
			ib2.ID: "none",
		},
	})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	if cl.FlowOverrides[ib2.ID] != "none" {
		t.Fatalf("expected flowOverride none for ib2, got %+v", cl.FlowOverrides)
	}

	// Verify ReconcileService honors "none" flowOverride
	recSvc := NewReconcileService(gdb, nil)
	spec, err := recSvc.BuildDesiredSpec(n1.ID, proto.CoreXray)
	if err != nil {
		t.Fatalf("build desired spec: %v", err)
	}
	for _, ibSpec := range spec.Inbounds {
		if ibSpec.Port == 443 && ibSpec.Users[0].Flow != "xtls-rprx-vision" {
			t.Fatalf("expected vision flow on port 443, got %q", ibSpec.Users[0].Flow)
		}
		if ibSpec.Port == 8443 && ibSpec.Users[0].Flow != "" {
			t.Fatalf("expected cleared flow on port 8443, got %q", ibSpec.Users[0].Flow)
		}
	}

	// Reorder inbounds
	if err := ibSvc.ReorderInbounds([]uint{ib2.ID, ib1.ID}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	list, err := ibSvc.ListInbounds(0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != ib2.ID || list[1].HostRuleCount != 1 {
		t.Fatalf("unexpected reordered list: %+v", list)
	}

	// Clone inbound to node 2 with clients & host rules
	cloned, err := ibSvc.CloneInbound(context.Background(), ib1.ID, CloneInboundInput{
		TargetNodeID: n2.ID,
		Port:         443,
		CopyClients:  true,
	})
	if err != nil {
		t.Fatalf("clone inbound: %v", err)
	}
	if cloned.NodeID != n2.ID || cloned.ClientCount != 1 || cloned.HostRuleCount != 1 {
		t.Fatalf("unexpected cloned inbound: %+v", cloned)
	}

	// Move inbound 2 to node 2
	moved, err := ibSvc.MoveInbound(context.Background(), ib2.ID, MoveInboundInput{
		TargetNodeID: n2.ID,
		Port:         9443,
	})
	if err != nil {
		t.Fatalf("move inbound: %v", err)
	}
	if moved.NodeID != n2.ID || moved.Port != 9443 {
		t.Fatalf("unexpected moved inbound: %+v", moved)
	}
}

func TestScopedAPITokens(t *testing.T) {
	gdb := openEcosystemTestDB(t)
	svc := NewAPITokenService(gdb)

	created, err := svc.Create(CreateAPITokenInput{Name: "prom", Scope: TokenScopeMonitor, ExpiresInDays: 30})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	if !IsAPITokenFormat(created.Plaintext) {
		t.Fatalf("expected mcui_ prefix, got %q", created.Plaintext)
	}
	verified, err := svc.Verify(created.Plaintext, "127.0.0.1")
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if !ScopeSatisfies(verified.Scope, TokenScopeMonitor) || ScopeSatisfies(verified.Scope, TokenScopeReadonly) || ScopeSatisfies(verified.Scope, TokenScopeAdmin) {
		t.Fatalf("unexpected scope matrix for monitor token")
	}
	if _, err := svc.SetEnabled(verified.ID, false); err != nil {
		t.Fatalf("disable token: %v", err)
	}
	if _, err := svc.Verify(created.Plaintext, "127.0.0.1"); err == nil {
		t.Fatalf("expected disabled token verification to fail")
	}
}

func TestDualStackIPCertificateIdentifiers(t *testing.T) {
	ids, hasIP, err := normalizeCertificateIdentifiers([]string{"203.0.113.10", "[2001:db8::10]"}, "http-01")
	if err != nil {
		t.Fatalf("dual-stack IP normalize failed: %v", err)
	}
	if !hasIP || len(ids) != 2 || ids[0] != "203.0.113.10" || ids[1] != "2001:db8::10" {
		t.Fatalf("unexpected dual-stack ids: %v (hasIP=%v)", ids, hasIP)
	}
	if _, _, err := normalizeCertificateIdentifiers([]string{"10.0.0.1"}, "http-01"); err == nil {
		t.Fatalf("expected private IP to be rejected")
	}
	if _, _, err := normalizeCertificateIdentifiers([]string{"203.0.113.10"}, "dns-01"); err == nil {
		t.Fatalf("expected IP on dns-01 to be rejected")
	}
}

func TestLDAPFilterEncodingAndMockSync(t *testing.T) {
	t.Setenv("MCUI_ALLOW_PRIVATE_INTEGRATIONS", "1")
	if _, err := encodeLDAPFilter("(&(objectClass=inetOrgPerson)(mail=*@example.com)(!(disabled=true)))"); err != nil {
		t.Fatalf("encode complex LDAP filter: %v", err)
	}

	// Spin up a tiny mock LDAPv3 server supporting SimpleBind + Search
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				for {
					tag, body, rerr := berReadTLV(c)
					if rerr != nil || tag != 0x30 {
						return
					}
					br2 := &sliceReader{b: body}
					_, idVal, _ := berReadTLV(br2)
					msgID := berDecodeInt(idVal)
					opTag, _, _ := berReadTLV(br2)
					switch opTag {
					case 0x60: // BindRequest
						resp := berEncodeSequence(
							berEncodeInt(msgID),
							berEncodeTLV(0x61, concatBytes(berEncodeEnumerated(0), berEncodeOctetString(nil), berEncodeOctetString(nil))),
						)
						_, _ = c.Write(resp)
					case 0x63: // SearchRequest
						entryAttr := berEncodeSequence(
							berEncodeOctetString([]byte("mail")),
							berEncodeTLV(0x31, berEncodeOctetString([]byte("ldapuser@example.com"))),
						)
						flagAttr := berEncodeSequence(
							berEncodeOctetString([]byte("active")),
							berEncodeTLV(0x31, berEncodeOctetString([]byte("true"))),
						)
						entryBody := concatBytes(
							berEncodeOctetString([]byte("uid=ldapuser,dc=example,dc=com")),
							berEncodeSequence(entryAttr, flagAttr),
						)
						entryMsg := berEncodeSequence(berEncodeInt(msgID), berEncodeTLV(0x64, entryBody))
						doneMsg := berEncodeSequence(
							berEncodeInt(msgID),
							berEncodeTLV(0x65, concatBytes(berEncodeEnumerated(0), berEncodeOctetString(nil), berEncodeOctetString(nil))),
						)
						_, _ = c.Write(entryMsg)
						_, _ = c.Write(doneMsg)
					case 0x42: // Unbind
						return
					}
				}
			}(conn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	gdb := openEcosystemTestDB(t)
	clSvc := NewClientService(gdb, nil)
	ldapSvc := NewLDAPService(gdb, clSvc, nil)

	_, err = ldapSvc.UpdateSettings(LDAPSettings{
		Enabled:      true,
		Host:         host,
		Port:         port,
		BindDN:       "cn=admin,dc=example,dc=com",
		BindPassword: "secret",
		BaseDN:       "dc=example,dc=com",
		UserFilter:   "(objectClass=inetOrgPerson)",
		EmailAttr:    "mail",
		FlagAttr:     "active",
		TruthyValues: "true,1",
		AutoCreate:   true,
		AutoDisable:  true,
	})
	if err != nil {
		t.Fatalf("save ldap settings: %v", err)
	}

	testRes, err := ldapSvc.TestConnection(context.Background(), nil)
	if err != nil {
		t.Fatalf("ldap test connection: %v", err)
	}
	if testRes.Matched != 1 || len(testRes.Samples) != 1 || testRes.Samples[0] != "ldapuser@example.com" {
		t.Fatalf("unexpected ldap test result: %+v", testRes)
	}

	report, err := ldapSvc.SyncNow(context.Background())
	if err != nil {
		t.Fatalf("ldap sync: %v", err)
	}
	if report.Created != 1 {
		t.Fatalf("expected 1 created client, got %+v", report)
	}
}

type sliceReader struct {
	b []byte
	i int
}

func (s *sliceReader) Read(p []byte) (int, error) {
	if s.i >= len(s.b) {
		return 0, net.ErrClosed
	}
	n := copy(p, s.b[s.i:])
	s.i += n
	return n, nil
}
