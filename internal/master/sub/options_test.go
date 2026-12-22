package sub_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
)

func TestProcessInbounds(t *testing.T) {
	inbounds := []model.Inbound{
		{ID: 1, NodeID: 10, Remark: "beta", Protocol: "vless"},
		{ID: 2, NodeID: 20, Remark: "Alpha", Protocol: "trojan"},
		{ID: 3, NodeID: 20, Remark: "[A] Relay", Protocol: "vless"},
		{ID: 4, NodeID: 10, Remark: "alpha", Protocol: "trojan"},
		{ID: 5, NodeID: 10, Remark: "ungrouped", Protocol: "vless"},
	}
	nodes := map[uint]model.Node{10: {Name: "[a] Edge"}, 20: {Name: "West"}}
	groups := []model.SubscriptionGroup{
		{Region: "US", InboundIDs: []uint{4, 99, 3, 4}},
		{Region: "JP", InboundIDs: []uint{2, 3, 1}},
	}
	for _, tc := range []struct {
		name string
		opts model.SubscriptionOptions
		want []uint
	}{
		{"intersection", model.SubscriptionOptions{}, []uint{4, 3, 2, 1}},
		{"group", model.SubscriptionOptions{Sort: "group"}, []uint{4, 3, 2, 1}},
		{"stable name", model.SubscriptionOptions{Sort: "name"}, []uint{3, 4, 2, 1}},
		{"stable protocol", model.SubscriptionOptions{Sort: "protocol"}, []uint{4, 2, 3, 1}},
		{"stable region", model.SubscriptionOptions{Sort: "region"}, []uint{2, 1, 4, 3}},
		{"literal on node or remark", model.SubscriptionOptions{Include: "[a]", Exclude: "BeTa"}, []uint{4, 3}},
		{"exclude node", model.SubscriptionOptions{Exclude: "EDGE"}, []uint{3, 2}},
		{"first group wins before filter", model.SubscriptionOptions{Regions: []string{"JP"}, Protocols: []string{"VLESS"}}, []uint{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ids []uint
			for _, ib := range sub.ProcessInbounds(inbounds, groups, nodes, tc.opts) {
				ids = append(ids, ib.ID)
			}
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("got IDs %v, want %v", ids, tc.want)
			}
		})
	}
	if got := sub.ProcessInbounds(inbounds, nil, nodes, model.SubscriptionOptions{}); len(got) != 0 {
		t.Fatal("empty group selection returned inbounds")
	}
}

func TestInboundRegionsFirstMembership(t *testing.T) {
	regions := sub.InboundRegions([]model.SubscriptionGroup{
		{InboundIDs: []uint{1}},
		{Region: "JP", InboundIDs: []uint{1, 2, 3}},
		{Region: "US", InboundIDs: []uint{2}},
	})
	if r, ok := regions[1]; !ok || r != "" || regions[2] != "JP" || regions[3] != "JP" {
		t.Fatalf("unexpected first regions: %v", regions)
	}
}

func TestProfileName(t *testing.T) {
	opts := model.SubscriptionOptions{
		RenamePattern: `^host-(\d+)-user$`, RenameReplacement: `Edge $1`,
		Prefix: "[", Suffix: "]", AddFlag: true,
	}
	if err := sub.ValidateOptions(opts); err != nil {
		t.Fatal(err)
	}
	rename := sub.NewProfileNamer(opts)
	if got := rename("host-42-user", "JP"); got != "🇯🇵 [Edge 42]" {
		t.Fatalf("unexpected transformed name %q", got)
	}
	if got := rename("host-42-user", ""); got != "[Edge 42]" {
		t.Fatalf("unexpected unflagged name %q", got)
	}
	opts.RenamePattern = `(.)`
	opts.RenameReplacement = strings.Repeat("$1", 64)
	got := sub.NewProfileNamer(opts)("\n"+strings.Repeat("界", 1000), "US")
	if len(got) > 512 || !utf8.ValidString(got) || !strings.HasPrefix(got, "🇺🇸 [界") || !strings.HasSuffix(got, "]") {
		t.Fatalf("unsafe expanded name %q", got)
	}
}

func TestValidateOptionsRejectsInvalidFields(t *testing.T) {
	for _, opts := range []model.SubscriptionOptions{
		{RenamePattern: "("}, {RenameReplacement: "$1"}, {Sort: "random"},
		{RenameRules: []model.RenameRule{{Pattern: "ok"}, {Pattern: "("}}},
		{RenameRules: make([]model.RenameRule, 33)}, {ClashOverride: "proxies: []"},
		{Protocols: []string{"unknown"}}, {Regions: []string{"USA"}},
		{Include: "a\nb"}, {Prefix: "\x00"}, {Suffix: "\u2028"},
		{RenamePattern: strings.Repeat(".", 257)},
		{RenamePattern: ".", RenameReplacement: strings.Repeat("a", 129)},
	} {
		if err := sub.ValidateOptions(opts); err == nil {
			t.Errorf("accepted invalid options: %+v", opts)
		}
	}
}
