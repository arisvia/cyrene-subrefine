package pipeline_test

import (
	"testing"

	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/core/pipeline"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

func TestFilterRegions(t *testing.T) {
	in := []*model.ProxyNode{
		{Tag: "🇭🇰 IPLC-01", Type: model.ProtoVLESS, Server: "1.1.1.1", Port: 443},
		{Tag: "Tokyo-02", Type: model.ProtoTrojan, Server: "1.1.1.2", Port: 443},
		{Tag: "US West", Type: model.ProtoShadowsocks, Server: "1.1.1.3", Port: 443},
		{Tag: "Unknown-Node", Type: model.ProtoVLESS, Server: "1.1.1.4", Port: 443},
	}

	got := tags(pipeline.FilterWithOptions(in, pipeline.FilterOptions{
		Regions: []string{"hk", "JP"},
	}))
	if !equal(got, []string{"🇭🇰 IPLC-01", "Tokyo-02"}) {
		t.Fatalf("regions allow-list got %v", got)
	}

	got = tags(pipeline.FilterWithOptions(in, pipeline.FilterOptions{
		ExcludeRegions: []string{"us"},
	}))
	if !equal(got, []string{"🇭🇰 IPLC-01", "Tokyo-02", "Unknown-Node"}) {
		t.Fatalf("regions deny-list got %v", got)
	}
}

func TestSortByRegex(t *testing.T) {
	in := nodes(
		[2]string{"US-02", model.ProtoVLESS},
		[2]string{"Other-Node", model.ProtoVLESS},
		[2]string{"JP-01", model.ProtoVLESS},
		[2]string{"HK-02", model.ProtoVLESS},
		[2]string{"HK-01", model.ProtoVLESS},
	)

	got := tags(pipeline.SortWithOptions(in, pipeline.SortOptions{
		By:       "regex",
		Order:    "asc",
		Patterns: []string{"HK", "JP|日本"},
	}))
	if !equal(got, []string{"HK-01", "HK-02", "JP-01", "Other-Node", "US-02"}) {
		t.Fatalf("regex sort asc got %v", got)
	}

	gotDesc := tags(pipeline.SortWithOptions(in, pipeline.SortOptions{
		By:       "regex",
		Order:    "desc",
		Patterns: []string{"HK", "JP"},
	}))
	if !equal(gotDesc, []string{"HK-02", "HK-01", "JP-01", "US-02", "Other-Node"}) {
		t.Fatalf("regex sort desc got %v", gotDesc)
	}
}

func TestDeduplicateRenameDuplicates(t *testing.T) {
	a := &model.ProxyNode{Tag: "HK", Type: model.ProtoShadowsocks, Server: "1.1.1.1", Port: 8388, Method: "aes-256-gcm", Password: "p1"}
	sameCfg := a.Clone()
	sameCfg.Tag = "HK"
	b := &model.ProxyNode{Tag: "HK", Type: model.ProtoShadowsocks, Server: "2.2.2.2", Port: 8388, Method: "aes-256-gcm", Password: "p2"}
	existing02 := &model.ProxyNode{Tag: "HK 02", Type: model.ProtoShadowsocks, Server: "3.3.3.3", Port: 8388, Method: "aes-256-gcm", Password: "p3"}

	got := tags(pipeline.DeduplicateWithOptions([]*model.ProxyNode{a, sameCfg, b, existing02}, pipeline.DeduplicateOptions{
		RenameDuplicates: true,
	}))
	if !equal(got, []string{"HK", "HK 03", "HK 02"}) {
		t.Fatalf("rename duplicates got %v", got)
	}
}

func TestDecorateUDPAndValidate(t *testing.T) {
	udpOn := true
	in := nodes([2]string{"A", model.ProtoShadowsocks})
	out := pipeline.Decorate(in, pipeline.DecoratorOptions{UDP: &udpOn})
	if out[0].UDP == nil || !*out[0].UDP {
		t.Fatalf("expected UDP true, got %+v", out[0].UDP)
	}
	if in[0].UDP != nil {
		t.Fatal("Decorate mutated input node")
	}

	if err := pipeline.ValidateSteps([]storage.PipelineStep{
		{Type: "filter", Regions: []string{"HK", "jp"}},
		{Type: "sort", By: "regex", SortPatterns: []string{"HK|JP"}},
	}); err != nil {
		t.Fatalf("expected valid enhanced steps, got %v", err)
	}

	if err := pipeline.ValidateSteps([]storage.PipelineStep{
		{Type: "filter", Regions: []string{"HKG"}},
	}); err == nil {
		t.Fatal("expected invalid ISO2 code error")
	}

	if err := pipeline.ValidateSteps([]storage.PipelineStep{
		{Type: "sort", By: "regex"},
	}); err == nil {
		t.Fatal("expected empty regex sort patterns error")
	}

	if err := pipeline.ValidateSteps([]storage.PipelineStep{
		{Type: "sort", By: "regex", SortPatterns: []string{"["}},
	}); err == nil {
		t.Fatal("expected bad regex in sort_patterns error")
	}
}

func TestExecuteCompareTracking(t *testing.T) {
	n1 := &model.ProxyNode{Tag: "HK-Raw-01", Type: model.ProtoVLESS, Server: "1.1.1.1", Port: 443, UUID: "u1"}
	n1Dup := n1.Clone()
	n1Dup.Tag = "HK-Raw-Dup"
	n2 := &model.ProxyNode{Tag: "Traffic Left 100G", Type: model.ProtoTrojan, Server: "2.2.2.2", Port: 443, Password: "p2"}
	n3 := &model.ProxyNode{Tag: "Tokyo-Edge", Type: model.ProtoShadowsocks, Server: "3.3.3.3", Port: 8388, Method: "aes-128-gcm", Password: "p3"}

	steps := []storage.PipelineStep{
		{Type: "filter", Exclude: "Traffic"},
		{Type: "deduplicate"},
		{Type: "rename", Pattern: "-Raw", Repl: ""},
		{Type: "sort", By: "regex", SortPatterns: []string{"Tokyo", "HK"}},
		{Type: "flag", FlagMode: "add"},
	}

	out, cmp := pipeline.Execute([]*model.ProxyNode{n1, n1Dup, n2, n3}, steps)
	if !equal(tags(out), []string{"🇯🇵 Tokyo-Edge", "🇭🇰 HK-01"}) {
		t.Fatalf("unexpected executed tags: %v", tags(out))
	}
	if cmp.RawCount != 4 || cmp.FinalCount != 2 {
		t.Fatalf("counts mismatch: %+v", cmp)
	}
	if len(cmp.Steps) != 5 || cmp.Steps[0].Dropped != 1 || cmp.Steps[1].Dropped != 1 {
		t.Fatalf("step stats mismatch: %+v", cmp.Steps)
	}
	if len(cmp.Dropped) != 2 || cmp.Dropped[0].Reason != "filter" || cmp.Dropped[1].Reason != "duplicate" {
		t.Fatalf("dropped records mismatch: %+v", cmp.Dropped)
	}
	if len(cmp.Renamed) != 2 || cmp.Renamed[0].Before != "Tokyo-Edge" || cmp.Renamed[1].Before != "HK-Raw-01" {
		t.Fatalf("renamed diffs mismatch: %+v", cmp.Renamed)
	}
}
