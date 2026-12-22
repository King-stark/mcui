package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

// First two inbounds are authorized, the third is intentionally not bound.
func seedProfileClient(t *testing.T, db *gorm.DB) model.Client {
	t.Helper()
	create := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	client := model.Client{Email: "demo", SubID: "original-private-feed", Password: "sample-only", Enable: true}
	create(&client)
	for i, name := range []string{"Alpha", "Tokyo", "Unbound"} {
		node := model.Node{Name: name, PublicHost: strings.ToLower(name) + ".example.org", Enabled: true}
		create(&node)
		ib := model.Inbound{NodeID: node.ID, Tag: name, Remark: name, Protocol: proto.ProtocolTrojan, Port: 443, Enable: true,
			Settings: `{}`, StreamSettings: `{"network":"tcp","security":"tls"}`}
		create(&ib)
		if i != 2 {
			create(&model.ClientInbound{ClientID: client.ID, InboundID: ib.ID})
		}
	}
	return client
}

func TestSubscriptionCenterEmptyLists(t *testing.T) {
	_, _, handler, admin, _ := setupPhase3TestServer(t)
	for _, resource := range []string{"clients", "inbounds", "subscriptions/groups", "subscriptions/profiles", "subscriptions/templates", "subscriptions/remotes"} {
		req := httptest.NewRequest(http.MethodGet, "/api/"+resource, nil)
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var env proto.APIEnvelope[json.RawMessage]
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || rec.Code != 200 || !env.Success || string(env.Obj) != "[]" {
			t.Errorf("%s must return an empty array, got %d %s", resource, rec.Code, rec.Body.String())
		}
	}
}

func TestSubscriptionListExclusions(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	cl := seedProfileClient(t, db)
	if err := db.Create(&model.InboundHostRule{InboundID: 1, Enable: true, Address: "edge.example.org", ExcludeSubTypes: "surge,qx"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Inbound{}).Where("id = ?", 2).Updates(map[string]any{
		"protocol": proto.ProtocolShadowsocks, "settings": `{"method":"aes-128-gcm"}`, "stream_settings": `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc := sub.NewService(db)
	bundle, err := svc.BuildPreviewBySubID(cl.SubID, false)
	if err != nil || len(bundle.Preview.Rows) != 2 {
		t.Fatalf("expected two rows: %v", err)
	}
	rows := bundle.Preview.Rows
	if rows[0].Surge != "excluded" || rows[0].QX != "excluded" || rows[0].Loon != "included" || rows[1].Surge != "included" {
		t.Fatalf("unexpected format exclusions: %+v", rows)
	}
	other := model.Client{Email: "other", SubID: "other-feed"}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ClientInbound{ClientID: other.ID, InboundID: 2}).Error; err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"surge", "loon", "qx"} {
		bundle, err := svc.BuildDelivery(cl.SubID, format, false)
		if err != nil {
			t.Fatal(err)
		}
		output := sub.BuildClientList(bundle, format, nil)
		if (format != "loon" && output != "") || (format == "loon" && !strings.Contains(output, "edge.example.org")) || strings.Contains(output, "tokyo.example.org") {
			t.Errorf("%s must respect Host exclusions and omit multi-client Shadowsocks", format)
		}
	}
}

func TestSubscriptionCenterCleanup(t *testing.T) {
	_, db, _, _, _ := setupPhase3TestServer(t)
	cl := seedProfileClient(t, db)
	svc := sub.NewService(db)
	ctx := t.Context()
	group := model.SubscriptionGroup{Name: "Selected", InboundIDs: []uint{3, 2}}
	if err := svc.SaveGroup(ctx, &group); err != nil {
		t.Fatal(err)
	}
	p := model.SubscriptionProfile{Name: "Phone", ClientID: cl.ID, Enabled: true, GroupIDs: []uint{group.ID},
		Options: model.SubscriptionOptions{RenamePattern: "^.*$", RenameReplacement: "Proxy"}}
	if err := svc.SaveProfile(ctx, &p); err != nil {
		t.Fatal(err)
	}
	if _, err := service.NewInboundService(db, nil).DeleteInbound(ctx, 3); err != nil {
		t.Fatal(err)
	}
	groups, err := svc.ListGroups(ctx)
	if err != nil || len(groups) != 1 || len(groups[0].InboundIDs) != 1 || groups[0].InboundIDs[0] != 2 {
		t.Fatalf("unexpected membership after inbound deletion: %+v %v", groups, err)
	}
	draft, err := svc.BuildDraft(p)
	if err != nil || len(draft.Preview.Rows) != 1 || !strings.HasPrefix(draft.Preview.Rows[0].Name, "Proxy [") {
		t.Fatalf("renamed node must not shadow the built-in selector: %v", err)
	}
	if err := service.NewNodeService(db, nil, nil).DeleteNode(2); err != nil {
		t.Fatal(err)
	}
	groups, err = svc.ListGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].InboundIDs == nil || len(groups[0].InboundIDs) != 0 {
		t.Fatalf("expected an empty but reusable group, got %+v %v", groups, err)
	}
	key := "p/" + p.ShareID
	bundle, err := svc.BuildDelivery(key, "raw", false)
	if err != nil || len(bundle.Links) != 0 {
		t.Fatalf("empty group must not expose other bindings: %v", err)
	}
	if _, err := service.NewClientService(db, nil).DeleteClient(ctx, cl.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.SubscriptionProfile{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("profiles remaining after client deletion: %d %v", count, err)
	}
	if _, err := svc.BuildDelivery(key, "raw", false); err == nil {
		t.Fatal("profile URL still resolves after client deletion")
	}
}

func TestSubscriptionCenterEndToEnd(t *testing.T) {
	srv, db, handler, admin, _ := setupPhase3TestServer(t)
	cl := seedProfileClient(t, db)
	const base = "/api/subscriptions/"
	call := func(h http.Handler, method, path, token string, data any, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	post := func(path string, data, dst any, status int) {
		t.Helper()
		rec := call(handler, "POST", base+path, admin, data, status)
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("catalog responses must not be cached")
		}
		if dst != nil {
			env := proto.APIEnvelope[any]{Obj: dst}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || !env.Success {
				t.Fatalf("catalog response: %v", err)
			}
		}
	}
	ro, err := service.NewAPITokenService(db).Create(service.CreateAPITokenInput{Name: "ro", Scope: "readonly"})
	if err != nil {
		t.Fatal(err)
	}
	for _, resource := range []string{"profiles", "groups", "templates", "remotes"} {
		call(handler, "GET", base+resource, "", nil, 401)
		call(handler, "GET", base+resource, ro.Plaintext, nil, 403)
	}
	call(handler, "POST", base+"preview", ro.Plaintext, nil, 403)
	var group model.SubscriptionGroup
	post("groups", model.SubscriptionGroup{Name: "East", Region: "JP", InboundIDs: []uint{3, 2}}, &group, 201)
	tpl := sub.DefaultSubscriptionTemplate("clash")
	tpl.Name, tpl.MixedPort = "Home", 7443
	post("templates", tpl, &tpl, 201)
	p := model.SubscriptionProfile{Name: "Phone", ClientID: cl.ID, GroupIDs: []uint{group.ID}, TemplateID: tpl.ID, Enabled: true,
		Options: model.SubscriptionOptions{AddFlag: true, Prefix: "East-", RenamePattern: "^Tokyo", RenameReplacement: "JP"}}
	var saved model.SubscriptionProfile
	post("profiles", p, &saved, 201)
	if saved.ShareID == "" || strings.Contains(saved.ShareID, cl.SubID) {
		t.Fatal("expected a distinct profile URL")
	}
	path := "/sub/p/" + saved.ShareID
	profilePath := fmt.Sprintf("%sprofiles/%d", base, saved.ID)
	groupPath := fmt.Sprintf("%sgroups/%d", base, group.ID)
	call(handler, "DELETE", groupPath, admin, nil, 409)
	call(handler, "DELETE", fmt.Sprintf("%stemplates/%d", base, tpl.ID), admin, nil, 409)
	for _, format := range []string{"raw", "clash", "singbox", "surge", "loon", "qx"} {
		var draft struct {
			Output  string                  `json:"output"`
			Preview sub.SubscriptionPreview `json:"preview"`
		}
		post("preview?format="+format, p, &draft, 200)
		if len(draft.Preview.Rows) != 1 || draft.Preview.Rows[0].Name != "🇯🇵 East-JP-demo" {
			t.Fatalf("unexpected %s preview: %+v", format, draft.Preview)
		}
		public := call(srv.SubscriptionHandler(), "GET", path+"?format="+format, "", nil, 200)
		output := public.Body.String()
		if output != draft.Output || !strings.Contains(output, "tokyo.example.org") || strings.Contains(output, "alpha.example.org") || strings.Contains(output, "unbound.example.org") {
			t.Fatalf("%s output differs from draft or includes wrong hosts: %s", format, output)
		}
		if format == "clash" && !strings.Contains(output, "mixed-port: 7443") {
			t.Fatal("assigned template ignored")
		}
		if header := public.Header().Get("Profile-Web-Page-Url"); !strings.HasSuffix(header, path) {
			t.Fatalf("wrong profile landing page: %s", header)
		}
	}
	for _, format := range []string{"info", "html"} {
		body := call(handler, "GET", path+"?format="+format, "", nil, 200).Body.String()
		if strings.Contains(body, cl.SubID) || !strings.Contains(body, path) || strings.Contains(body, "alpha.example.org") || !strings.Contains(body, "🇯🇵 East-JP-demo") {
			t.Fatalf("%s must expose only the profile URL and profile entries", format)
		}
	}
	if rec := call(handler, "HEAD", path+"?format=surge", "", nil, 200); rec.Body.Len() != 0 {
		t.Fatal("HEAD must not write a body")
	}
	if rec := call(handler, "GET", path+"?format=qx&skip=trojan", "", nil, 200); rec.Body.Len() != 0 {
		t.Fatal("protocol exclusion ignored")
	}
	call(handler, "GET", path+"0", "", nil, 404)
	original := call(handler, "GET", "/sub/"+cl.SubID+"?format=raw", "", nil, 200).Body.String()
	if !strings.Contains(original, "alpha.example.org") || !strings.Contains(original, "tokyo.example.org") || strings.Contains(original, "East-") {
		t.Fatal("profile changed the original subscription")
	}
	p.Enabled = false
	call(handler, "PUT", profilePath, admin, p, 200)
	call(handler, "GET", path, "", nil, 404)
	p.Enabled = true
	call(handler, "PUT", profilePath, admin, p, 200)
	group.InboundIDs = []uint{3}
	call(handler, "PUT", groupPath, admin, group, 200)
	if got := call(handler, "GET", path+"?format=raw", "", nil, 200).Body.Len(); got != 0 {
		t.Fatal("empty intersection must never fall back to all bindings")
	}
	call(handler, "POST", fmt.Sprintf("/api/clients/%d/reset-sub-id", cl.ID), admin, nil, 200)
	call(handler, "GET", path, "", nil, 404)
	call(handler, "DELETE", profilePath, admin, nil, 200)
	call(handler, "DELETE", groupPath, admin, nil, 200)
}
