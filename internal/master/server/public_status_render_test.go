package server

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/service"
)

func f64ptr(v float64) *float64 { return &v }

func TestStatusPageRenderStates(t *testing.T) {
	now := time.Date(2026, 12, 25, 1, 45, 12, 0, time.UTC)

	t.Run("operational cards with metric levels and edges", func(t *testing.T) {
		cfg := service.StatusSettings{
			Enabled: true, Title: "Core Edge", Theme: "light", Layout: "cards",
			CPU: true, Memory: true, Disk: true,
		}
		rows := []service.PublicStatusRow{
			{Alias: "Tokyo", Online: true, CPU: f64ptr(0), Memory: f64ptr(74.2), Disk: f64ptr(92.4)},
			{Alias: "London", Online: true, CPU: f64ptr(112.5), Memory: nil, Disk: f64ptr(math.NaN())},
		}
		data := buildStatusPageData(cfg, rows, true, now)
		if data.Summary.State != "operational" || data.Summary.GridClass != "cols-2" || !data.Summary.UseBarStrip {
			t.Fatalf("unexpected summary: %+v", data.Summary)
		}
		var buf bytes.Buffer
		if err := statusTemplate.Execute(&buf, data); err != nil {
			t.Fatal(err)
		}
		html := buf.String()
		for _, want := range []string{
			"All Systems Operational", "100%", "0.0%", "74.2%", "92.4%", "112.5%",
			"is-ok", "is-warn", "is-crit", `width:100.0%`, `class="cards cols-2"`,
			"2026-12-25 01:45:12 UTC", "Avg CPU", "Avg Memory", "Avg Disk", "56.2%", "—",
		} {
			if !strings.Contains(html, want) {
				t.Fatalf("missing %q in rendered html", want)
			}
		}
		if strings.Contains(html, "ZgotmplZ") || strings.Contains(html, "NaN") {
			t.Fatal("unsafe or invalid rendered output")
		}
	})

	t.Run("degraded list layout without metrics", func(t *testing.T) {
		cfg := service.StatusSettings{
			Enabled: true, Title: "节点状态", Theme: "system", Layout: "list",
		}
		rows := []service.PublicStatusRow{
			{Alias: "SG-1", Online: true},
			{Alias: "US-1", Online: false},
			{Alias: "DE-1", Online: true},
		}
		data := buildStatusPageData(cfg, rows, false, now)
		if data.Summary.State != "degraded" || data.Summary.Availability != "66.7%" || data.ShowMetrics {
			t.Fatalf("unexpected summary: %+v", data.Summary)
		}
		var buf bytes.Buffer
		if err := statusTemplate.Execute(&buf, data); err != nil {
			t.Fatal(err)
		}
		html := buf.String()
		for _, want := range []string{"部分节点连接异常", "66.7%", `class="state-degraded"`, `class="list"`, "SG-1", "US-1"} {
			if !strings.Contains(html, want) {
				t.Fatalf("missing %q", want)
			}
		}
		for _, forbid := range []string{"CPU", "Memory", "内存", "Disk", "磁盘", "ZgotmplZ"} {
			if strings.Contains(html, forbid) {
				t.Fatalf("unexpected %q", forbid)
			}
		}
	})

	t.Run("large fleet falls back to progress track and empty state renders", func(t *testing.T) {
		cfg := service.StatusSettings{Enabled: true, Title: "Fleet", Theme: "dark", Layout: "cards"}
		rows := make([]service.PublicStatusRow, 50)
		for i := range rows {
			rows[i] = service.PublicStatusRow{Alias: fmt.Sprintf("N-%d", i+1), Online: i%5 != 0}
		}
		data := buildStatusPageData(cfg, rows, true, now)
		if data.Summary.UseBarStrip || data.Summary.Online != 40 || data.Summary.Offline != 10 {
			t.Fatalf("unexpected large summary: %+v", data.Summary)
		}
		var buf bytes.Buffer
		if err := statusTemplate.Execute(&buf, data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), `class="avail-fill"`) || strings.Contains(buf.String(), "ZgotmplZ") {
			t.Fatal("missing progress track or got ZgotmplZ")
		}

		emptyData := buildStatusPageData(cfg, nil, false, now)
		if emptyData.Summary.State != "empty" {
			t.Fatalf("unexpected empty state: %+v", emptyData.Summary)
		}
		buf.Reset()
		if err := statusTemplate.Execute(&buf, emptyData); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "暂无可展示节点") {
			t.Fatal("missing empty state message")
		}
	})
}
