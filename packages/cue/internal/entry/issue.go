package entry

import (
	"crypto/rand"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type issue struct {
	ID          string `json:"id"`
	Scene       phrase `json:"scene_id"`
	Expect      string `json:"expectation"`
	Compare     string `json:"comparison"`
	Observation note   `json:"observation"`
}

func meaningful(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != ""
}

func (i *issue) valid(p *project) bool {
	return i != nil && meaningful(i.ID) && p.Scene != nil && i.Scene == p.Scene.ID && meaningful(i.Expect) && meaningful(i.Compare) && slices.Contains(p.Notes, i.Observation)
}

func (p *project) showIssue() (any, *diagnostic) {
	if p.Issue == nil {
		return nil, &diagnostic{"NO_ISSUE", issueHelp}
	}
	return map[string]any{"project": p.ID, "revision": p.Revision, "issue": p.Issue, "options": p.currentOptions(), "guidance": "Compare independent options with cue run. See cue repair --help."}, nil
}

func (p *project) cite(number, rev, expect, compare string) (any, *diagnostic) {
	if rev != p.Revision {
		return nil, &diagnostic{"STALE_PROJECT", "Check cue next and listen on this revision."}
	}
	if p.Issue != nil {
		return nil, &diagnostic{"ISSUE_EXISTS", "Continue with cue show issue."}
	}
	n, err := strconv.Atoi(number)
	notes := p.reports()
	if err != nil || n < 1 || n > len(notes) {
		return nil, &diagnostic{"INVALID_NOTE", "Choose a report from cue show notes, counting from 1."}
	}
	if !meaningful(expect) || !meaningful(compare) {
		return nil, &diagnostic{"INVALID_ISSUE", issueHelp}
	}
	updated := *p
	updated.Issue = &issue{rand.Text(), p.Scene.ID, expect, compare, notes[n-1]}
	if d := p.save(updated); d != nil {
		return nil, d
	}
	return updated.showIssue()
}

const issueHelp = "Use cue issue N --revision REV --expect TEXT --compare TEXT with the report number from cue show notes (start at 1) and current revision from cue next. Describe the intended sound. Compare a local edit, a redirected retake and acceptance. No purchases."
