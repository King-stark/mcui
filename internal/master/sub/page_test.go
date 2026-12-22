package sub_test

import (
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestBuildSubscriptionInfoAndRenderHTML(t *testing.T) {
	future := time.Now().Add(72 * time.Hour).UnixMilli()
	bundle := &sub.SubscriptionBundle{
		Client: model.Client{
			Email:           `alice+<script>@example.com`,
			SubID:           "alice-01",
			Enable:          true,
			Up:              1024 * 1024 * 512,
			Down:            1024 * 1024 * 1024,
			TotalBytes:      10 * 1024 * 1024 * 1024,
			ExpiryTime:      future,
			TrafficReset:    "monthly",
			TrafficResetDay: 15,
		},
		Links: []string{"vless://uuid@example.com:443#node-1"},
		LinkItems: []sub.ShareLinkItem{
			{
				CoreType:      proto.CoreXray,
				NodeName:      "uk-01",
				InboundRemark: "Reality-443",
				Protocol:      proto.ProtocolVLESS,
				Port:          443,
				Link:          "vless://uuid@example.com:443#node-1",
			},
		},
	}

	info := sub.BuildSubscriptionInfo(bundle, "https://sub.example.com:2096", "/s/custom", "node_suffix=1")
	if info.Status != "active" || info.UsagePercent != 15 {
		t.Fatalf("unexpected info status/usage: %+v", info)
	}
	if info.RemainingBytes != 10*1024*1024*1024-(1024*1024*512+1024*1024*1024) {
		t.Fatalf("unexpected remaining bytes: %d", info.RemainingBytes)
	}
	if info.SubURL != "https://sub.example.com:2096/s/custom/alice-01?node_suffix=1" {
		t.Fatalf("unexpected SubURL: %q", info.SubURL)
	}
	if !strings.Contains(info.ClashURL, "format=clash") || !strings.Contains(info.SingboxURL, "format=singbox") {
		t.Fatalf("missing format URLs: clash=%q singbox=%q", info.ClashURL, info.SingboxURL)
	}
	if info.DaysRemaining == nil || *info.DaysRemaining < 3 {
		t.Fatalf("unexpected DaysRemaining: %v", info.DaysRemaining)
	}

	htmlBytes, err := sub.RenderSubscriptionHTML(info)
	if err != nil {
		t.Fatalf("RenderSubscriptionHTML: %v", err)
	}
	html := string(htmlBytes)
	if strings.Contains(html, "<script>@example.com") {
		t.Fatal("raw script tag was not escaped in HTML output")
	}
	for _, want := range []string{"alice&#43;&lt;script&gt;@example.com", "data:image/svg+xml,", "正常可用", "uk-01", "Reality-443", "https://sub.example.com:2096/s/custom/alice-01"} {
		if !strings.Contains(html, want) {
			t.Fatalf("rendered HTML missing %q", want)
		}
	}

	// Exhausted / disabled / expired checks
	bundle.Client.Enable = false
	disabled := sub.BuildSubscriptionInfo(bundle, "", "/sub", "")
	if disabled.Status != "disabled" {
		t.Fatalf("expected disabled status, got %q", disabled.Status)
	}
	bundle.Client.Enable = true
	bundle.Client.ExpiryTime = time.Now().Add(-time.Hour).UnixMilli()
	expired := sub.BuildSubscriptionInfo(bundle, "", "/sub", "")
	if expired.Status != "expired" {
		t.Fatalf("expected expired status, got %q", expired.Status)
	}

	enBytes, err := sub.RenderSubscriptionHTMLWithLang(info, "en")
	if err != nil {
		t.Fatalf("RenderSubscriptionHTMLWithLang(en): %v", err)
	}
	enHTML := string(enBytes)
	if strings.Contains(enHTML, "已复制到剪贴板") || strings.Contains(enHTML, "复制失败，请手动复制") {
		t.Fatal("English subscription HTML still contains hardcoded Chinese copy toast strings")
	}
	for _, want := range []string{"Copied to clipboard", "Copy failed, please copy manually"} {
		if !strings.Contains(enHTML, want) {
			t.Fatalf("English subscription HTML missing %q", want)
		}
	}
}
