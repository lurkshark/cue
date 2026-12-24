package entry

import (
	"crypto/rand"
	"encoding/json"
	"strconv"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func collectionFromReport(report hosted.Report) (reportCollection, bool) {
	var c reportCollection
	if report.Projected {
		var table struct {
			Fields json.RawMessage
			Rows   []json.RawMessage
		}
		if json.Unmarshal(report.JSON, &table) != nil {
			return c, false
		}
		c.Fields, c.Values = table.Fields, table.Rows
	} else if report.JSON[0] == '[' {
		if json.Unmarshal(report.JSON, &c.Values) != nil {
			return c, false
		}
	}
	return c, len(c.Values) > 1
}

func (h reportPages) receipt(root string, identity project.Identity, mode string, reports []hosted.Report, audio []auditionReceipt, impact *project.ImpactSummary, commit *project.RunReceipt, candidates []project.ProposalSummary, limits hosted.Limits, deadline time.Time, program hosted.ProgramUsage) (json.RawMessage, *commandError) {
	values := make([]json.RawMessage, len(reports))
	var result any
	if mode == "eval" {
		result = reports[0].JSON
	} else {
		for i, report := range reports {
			values[i] = report.JSON
		}
		var next []string
		if mode == "save" {
			next = scopedArgs(root, "next")
		}
		result = struct {
			project.Identity
			hosted.ProgramUsage
			Mode       string                    `json:"mode"`
			Reports    []json.RawMessage         `json:"reports"`
			Impact     *project.ImpactSummary    `json:"impact,omitempty"`
			Receipt    *project.RunReceipt       `json:"receipt,omitempty"`
			Audio      []auditionReceipt         `json:"audio,omitempty"`
			Candidates []project.ProposalSummary `json:"candidates,omitempty"`
			NextArgs   []string                  `json:"next_args,omitempty"`
		}{identity, program, mode, values, impact, commit, audio, candidates, next}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, scriptError(err)
	}
	if err := hosted.CheckDeadline(deadline); err != nil {
		return nil, scriptError(err)
	}
	spare := limits.ResultBytes - (len(raw) + 1)
	if spare >= 0 {
		return json.RawMessage(raw), nil
	}

	id := rand.Text()
	var now time.Time
	if commit != nil {
		now = time.UnixMilli(commit.RecordedAt)
	} else {
		now = h.now()
	}
	snapshot := reportSnapshot{Identity: identity, Root: []byte(root),
		ExpiresAt: now.Add(reportPageLifetime).UnixMilli(), Budget: limits.ResultBytes,
		Collections: make(map[int]reportCollection)}
	ref := func(i int) string { return reportPagePrefix + id + ":" + strconv.Itoa(i) }
	wrap := func(page reportPage) any { return page }
	if mode == "eval" {
		wrap = func(page reportPage) any { return reportPageReceipt{identity, page} }
	}
	// Reserve a one-row page for collections that can reduce the receipt.
	// Small reports keep their usual shapes.
	for i, report := range reports {
		if err := hosted.CheckDeadline(deadline); err != nil {
			return nil, scriptError(err)
		}
		c, ok := collectionFromReport(report)
		if !ok {
			continue
		}
		first, _ := json.Marshal(wrap(c.page(ref(i), 0, 1, snapshot.ExpiresAt)))
		if savings := len(report.JSON) - len(first); savings > 0 {
			spare += savings
			snapshot.Collections[i] = c
			values[i] = first
		}
	}
	if spare < 0 {
		return nil, scriptError(hosted.LimitError("result_bytes"))
	}
	for i := range reports {
		c, ok := snapshot.Collections[i]
		if !ok {
			continue
		}
		if err := hosted.CheckDeadline(deadline); err != nil {
			return nil, scriptError(err)
		}
		if mode != "eval" && len(reports[i].JSON) <= len(values[i])+spare {
			spare -= len(reports[i].JSON) - len(values[i])
			values[i] = reports[i].JSON
			delete(snapshot.Collections, i)
			continue
		}
		page, end := largestReportPage(c, ref(i), 0, len(values[i])+spare+1, snapshot.ExpiresAt, wrap)
		if page == nil {
			return nil, scriptError(hosted.LimitError("result_bytes"))
		}
		spare -= len(page) - len(values[i])
		values[i] = page
		if end == len(c.Values) {
			delete(snapshot.Collections, i)
		} else if err := checkReportRows(c, snapshot, ref(i), end, deadline); err != nil {
			return nil, scriptError(err)
		}
	}
	if mode == "eval" {
		result = values[0]
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return nil, scriptError(err)
	}
	if len(raw)+1 > limits.ResultBytes {
		return nil, scriptError(hosted.LimitError("result_bytes"))
	}
	if len(snapshot.Collections) != 0 {
		if diagnostic := h.save(id, snapshot, deadline); diagnostic != nil {
			return nil, diagnostic
		}
	} else if err := hosted.CheckDeadline(deadline); err != nil {
		return nil, scriptError(err)
	}
	return json.RawMessage(raw), nil
}

// A continuation must be able to return every remaining row. Most rows can
// be checked against the largest possible metadata overhead without encoding
// another receipt. Check close cases with the exact metadata for that row.
func checkReportRows(c reportCollection, snapshot reportSnapshot, ref string, start int, deadline time.Time) error {
	maxHeader := c.page(ref, 0, 0, snapshot.ExpiresAt)
	maxHeader.Next = ref + ":" + strconv.Itoa(maxHeader.Total)
	raw, _ := json.Marshal(reportPageReceipt{snapshot.Identity, maxHeader})
	maxOverhead := len(raw) + 1
	for i := start; i < len(c.Values); i++ {
		if err := hosted.CheckDeadline(deadline); err != nil {
			return err
		}
		if len(c.Values[i])+maxOverhead <= snapshot.Budget {
			continue
		}
		raw, _ := json.Marshal(reportPageReceipt{snapshot.Identity, c.page(ref, i, i+1, snapshot.ExpiresAt)})
		if len(raw)+1 > snapshot.Budget {
			return hosted.LimitError("result_bytes")
		}
	}
	return nil
}
