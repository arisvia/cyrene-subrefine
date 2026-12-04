package pipeline

import (
	"github.com/arisvia/cyrene-subrefine/internal/core/model"
	"github.com/arisvia/cyrene-subrefine/internal/storage"
)

// StepStat captures node flow across a single pipeline step.
type StepStat struct {
	Index   int    `json:"index"`
	Type    string `json:"type"`
	In      int    `json:"in"`
	Out     int    `json:"out"`
	Dropped int    `json:"dropped"`
}

// RenameDiff captures a surviving node whose display tag changed across the pipeline.
type RenameDiff struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// DropRecord captures metadata for a node removed by filter or deduplicate.
// Sensitive credentials are intentionally omitted from diagnostic payloads.
type DropRecord struct {
	Tag       string `json:"tag"`
	Type      string `json:"type"`
	Server    string `json:"server"`
	Port      int    `json:"port"`
	StepIndex int    `json:"step_index"`
	StepType  string `json:"step_type"`
	Reason    string `json:"reason"` // "filter" | "duplicate"
}

// CompareResult summarizes pipeline transformations from raw source nodes to
// final deliverable nodes for console preview diagnostics.
type CompareResult struct {
	RawCount   int          `json:"raw_count"`
	FinalCount int          `json:"final_count"`
	Steps      []StepStat   `json:"steps,omitempty"`
	Renamed    []RenameDiff `json:"renamed,omitempty"`
	Dropped    []DropRecord `json:"dropped,omitempty"`
}

// Execute runs steps over nodes, returning cloned processed nodes plus a
// structured before/after diagnostic summary. Input nodes are never mutated.
func Execute(nodes []*model.ProxyNode, steps []storage.PipelineStep) ([]*model.ProxyNode, *CompareResult) {
	current := make([]*model.ProxyNode, len(nodes))
	origins := make([]string, len(nodes))
	for i, n := range nodes {
		current[i] = n.Clone()
		origins[i] = n.Tag
	}

	compare := &CompareResult{
		RawCount: len(nodes),
		Steps:    make([]StepStat, 0, len(steps)),
	}

	for idx, step := range steps {
		inCount := len(current)
		switch step.Type {
		case "rename":
			current = RegexRename(current, step.Pattern, step.Repl)

		case "filter":
			keep := buildFilterPredicate(FilterOptions{
				IncludePattern: step.Include,
				ExcludePattern: step.Exclude,
				Types:          step.Types,
				Regions:        step.Regions,
				ExcludeRegions: step.ExcludeRegions,
			})
			nextNodes := make([]*model.ProxyNode, 0, inCount)
			nextOrigins := make([]string, 0, inCount)
			for i, n := range current {
				if keep(n) {
					nextNodes = append(nextNodes, n)
					nextOrigins = append(nextOrigins, origins[i])
				} else {
					compare.Dropped = append(compare.Dropped, DropRecord{
						Tag:       n.Tag,
						Type:      n.Type,
						Server:    n.Server,
						Port:      n.Port,
						StepIndex: idx,
						StepType:  step.Type,
						Reason:    "filter",
					})
				}
			}
			current = nextNodes
			origins = nextOrigins

		case "deduplicate":
			seen := make(map[string]bool, inCount)
			nextNodes := make([]*model.ProxyNode, 0, inCount)
			nextOrigins := make([]string, 0, inCount)
			for i, n := range current {
				sig := n.Identity()
				if seen[sig] {
					compare.Dropped = append(compare.Dropped, DropRecord{
						Tag:       n.Tag,
						Type:      n.Type,
						Server:    n.Server,
						Port:      n.Port,
						StepIndex: idx,
						StepType:  step.Type,
						Reason:    "duplicate",
					})
					continue
				}
				seen[sig] = true
				nextNodes = append(nextNodes, n)
				nextOrigins = append(nextOrigins, origins[i])
			}
			if step.RenameDuplicates {
				disambiguateTags(nextNodes)
			}
			current = nextNodes
			origins = nextOrigins

		case "sort":
			sortByPermutation(
				len(current),
				SortOptions{By: step.By, Order: step.Order, Patterns: step.SortPatterns},
				func(i int) *model.ProxyNode { return current[i] },
				func(perm []int) {
					reNodes := make([]*model.ProxyNode, len(current))
					reOrigins := make([]string, len(origins))
					for dst, src := range perm {
						reNodes[dst] = current[src]
						reOrigins[dst] = origins[src]
					}
					current = reNodes
					origins = reOrigins
				},
			)

		case "decorate":
			current = Decorate(current, DecoratorOptions{
				Fingerprint: step.Fingerprint,
				Detour:      step.Detour,
				Insecure:    step.Insecure,
				UDP:         step.UDP,
			})

		case "flag":
			current = Flag(current, step.FlagMode)
		}

		outCount := len(current)
		dropped := 0
		if inCount > outCount {
			dropped = inCount - outCount
		}
		compare.Steps = append(compare.Steps, StepStat{
			Index:   idx,
			Type:    step.Type,
			In:      inCount,
			Out:     outCount,
			Dropped: dropped,
		})
	}

	compare.FinalCount = len(current)
	for i, n := range current {
		if origins[i] != n.Tag {
			compare.Renamed = append(compare.Renamed, RenameDiff{
				ID:     n.Identity(),
				Type:   n.Type,
				Before: origins[i],
				After:  n.Tag,
			})
		}
	}

	return current, compare
}
