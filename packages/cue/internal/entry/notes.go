package entry

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type note struct {
	Revision string `json:"revision"`
	Digest   string `json:"sha256"`
	Start    int64  `json:"start_frame"`
	End      int64  `json:"end_frame"`
	Text     string `json:"text"`
}

func (p *project) recordNote(first, last, text, revision string) (any, *diagnostic) {
	if revision != p.Revision {
		return nil, &diagnostic{"STALE_PROJECT", "Use cue next to review the current revision before reporting."}
	}
	if p.Take == nil {
		return nil, &diagnostic{"NO_TAKE", "Import a take before reviewing it."}
	}
	start, e1 := strconv.ParseInt(first, 10, 64)
	end, e2 := strconv.ParseInt(last, 10, 64)
	if e1 != nil || e2 != nil || start < 0 || start >= end || end > p.Take.Frames {
		return nil, &diagnostic{"INVALID_RANGE", "Report a nonempty interval within the recording in source frames, end exclusive."}
	}
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return nil, &diagnostic{"INVALID_NOTE", "Describe what you heard over the specified range."}
	}
	updated := *p
	updated.Notes = append(p.Notes, note{p.Revision, p.Take.Digest, start, end, text})
	if problem := p.save(updated); problem != nil {
		return nil, problem
	}
	return map[string]any{"project": p.ID, "revision": p.Revision, "ref": takeRef, "sha256": p.Take.Digest}, nil
}

func (p *project) reports() []note {
	reports := []note{}
	for _, n := range p.Notes {
		if n.Revision == p.Revision && n.Digest == p.Take.Digest {
			reports = append(reports, n)
		}
	}
	return reports
}

func (p *project) showNotes() (any, *diagnostic) {
	if p.Take == nil {
		return nil, &diagnostic{"NO_TAKE", "Use cue next to import a take."}
	}
	return map[string]any{
		"project": p.ID, "revision": p.Revision, "ref": takeRef,
		"sha256": p.Take.Digest, "notes": p.reports(),
	}, nil
}

func (p *project) resume(result map[string]any) {
	reports := p.reports()
	if len(reports) == 0 {
		return
	}
	result["history"] = "cue show notes"
	result["last_note"] = reports[len(reports)-1]
	slices.SortFunc(reports, func(a, b note) int { return cmp.Compare(a.Start, b.Start) })

	// Sweep the union once, retaining the first gap for the next page.
	var through, heard int64
	var page []string
	for _, n := range reports {
		if n.Start > through && page == nil {
			page = p.Take.page(through, n.Start)
		}
		if n.End > through {
			heard += n.End - max(through, n.Start)
			through = n.End
		}
	}
	result["heard_frames"] = heard
	if heard == p.Take.Frames {
		result["coverage"] = "complete"
		result["guidance"] = "Listening reports cover the whole recording. Approval is separate. Compare the observation with cue show brief and cue show scene before deciding on a repair."
		delete(result, "next_args")
		return
	}
	if page == nil {
		page = p.Take.page(through, p.Take.Frames)
	}
	result["coverage"] = "partial"
	result["next_args"] = page
}
