package entry

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type termRequest struct {
	action  string
	term    string
	reading *string
	apply   bool
	base    string
	note    project.PronunciationNote
}

func parseTerms(args []string) (termRequest, *commandError) {
	invalid := &commandError{Code: "USAGE", Message: "Choose one terms operation with its required values.", Hint: "Run cue help terms for usage."}
	if len(args) == 0 {
		return termRequest{}, nil
	}
	req := termRequest{action: args[0]}
	if len(args) < 2 || strings.HasPrefix(args[1], "--") {
		return termRequest{}, invalid
	}
	req.term, args = args[1], args[2:]
	switch req.action {
	case "--note":
		req.note.Term = req.term
		fields := map[string]*string{
			"--voice": &req.note.Voice, "--reading": &req.note.Reading, "--reason": &req.note.Reason,
			"--evidence": &req.note.Evidence, "--supersedes": &req.note.Supersedes,
		}
		for len(args) > 0 {
			field := fields[args[0]]
			if len(args) < 2 || field == nil || args[1] == "" || strings.HasPrefix(args[1], "--") {
				return termRequest{}, invalid
			}
			*field = args[1]
			delete(fields, args[0])
			args = args[2:]
		}
		if req.note.Voice == "" || req.note.Reading == "" || req.note.Reason == "" || req.note.Evidence == "" {
			return termRequest{}, invalid
		}
		return req, nil
	case "--find":
		if len(args) != 0 {
			return termRequest{}, invalid
		}
		return req, nil
	case "--set":
		if len(args) == 0 || strings.HasPrefix(args[0], "--") {
			return termRequest{}, invalid
		}
		req.reading = &args[0]
		args = args[1:]
	case "--remove":
	default:
		return termRequest{}, invalid
	}
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--apply":
		req.apply = true // The project command diagnoses a missing base.
	case len(args) == 3 && args[0] == "--apply" && args[1] == "--base" && !strings.HasPrefix(args[2], "--"):
		req.apply, req.base = true, args[2]
	case len(args) == 3 && args[0] == "--base" && args[2] == "--apply" && !strings.HasPrefix(args[1], "--"):
		req.apply, req.base = true, args[1]
	default:
		return termRequest{}, invalid
	}
	return req, nil
}

func terms(override string, args []string) (any, *commandError) {
	req, diagnostic := parseTerms(args)
	if diagnostic != nil {
		return nil, diagnostic
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()

	switch req.action {
	case "":
		id, suggestions, err := p.GlossarySuggestions()
		if err != nil {
			return nil, projectError(err)
		}
		return struct {
			projectResult
			Suggestions []project.TermSuggestion `json:"suggestions"`
			Guidance    string                   `json:"guidance"`
		}{projectResult{id, scopedArgs(override, "terms", "--find", "<text>")}, suggestions,
			"Replace <text> with a suggested term or any exact phrase to find its dialogue."}, nil
	case "--find":
		id, lookup, err := p.FindTerm(req.term)
		if err != nil {
			return nil, readingError(req.term, err)
		}
		return struct {
			projectResult
			project.TermLookup
		}{projectResult{id, scopedArgs(override, "terms")}, lookup}, nil
	case "--note":
		id, note, affected, err := p.SavePronunciationNote(req.note)
		if err != nil {
			return nil, readingError(req.term, err)
		}
		return struct {
			projectResult
			Note     project.PronunciationNote `json:"note"`
			Affected []project.GlossaryLine    `json:"affected_cues"`
		}{projectResult{id, scopedArgs(override, "terms", "--find", req.term)}, note, affected}, nil
	default:
		return editReading(p, override, req)
	}
}

func editReading(p *project.Project, override string, req termRequest) (any, *commandError) {
	preview, err := p.EditReading(req.term, req.reading, req.apply, req.base)
	var diagnostic *commandError
	if err != nil {
		diagnostic = readingError(req.term, err)
		if !errors.Is(err, project.ErrReadingBlocked) {
			return nil, diagnostic
		}
	}
	next := scopedArgs(override, "terms", "--find", req.term)
	var guidance string
	switch {
	case len(preview.Blocked) != 0:
		guidance = "Resolve the blocked dialogue and rerun the preview."
	case !req.apply:
		next = scopedArgs(override, "terms", req.action, req.term)
		if req.reading != nil {
			next = append(next, *req.reading)
		}
		next = append(next, "--apply", "--base", preview.Revision)
		guidance = "Review the spoken lines and run next_args to apply this glossary edit."
	}
	if !req.apply && req.reading != nil {
		missing := 0
		for _, variant := range preview.CaseVariants {
			if variant.Reading == "" {
				missing++
			}
		}
		if missing == 1 {
			guidance += " 1 case variant has no glossary reading and needs its own terms --set."
		} else {
			guidance += fmt.Sprintf(" %d case variants have no glossary reading. Each needs its own terms --set.", missing)
		}
	}
	return struct {
		project.ReadingPreview
		NextArgs []string      `json:"next_args"`
		Guidance string        `json:"guidance,omitempty"`
		Error    *commandError `json:"error,omitempty"`
	}{preview, next, guidance, diagnostic}, diagnostic
}

func readingError(term string, err error) *commandError {
	diagnostic := &commandError{Message: err.Error(), Subject: term}
	switch {
	case errors.Is(err, project.ErrInvalidTerm):
		diagnostic.Code = "INVALID_TERM"
		diagnostic.Hint = "Supply a nonblank UTF-8 phrase. For glossary edits, omit bracketed acting tags."
	case errors.Is(err, project.ErrInvalidReading):
		diagnostic.Code = "INVALID_READING"
		diagnostic.Hint = "Supply a nonblank UTF-8 reading in plain text without markup."
	case errors.Is(err, project.ErrReadingBase):
		diagnostic.Code = "READING_BASE_REQUIRED"
		diagnostic.Hint = "Preview the glossary edit and pass its revision with --apply --base REV."
	case errors.Is(err, project.ErrStaleReading):
		diagnostic.Code = "STALE_READING_BASE"
		diagnostic.Hint = "Preview the glossary edit again to review the affected lines at the current revision."
	case errors.Is(err, project.ErrReadingBlocked):
		diagnostic.Code = "READING_BLOCKED"
		diagnostic.Hint = "Correct malformed acting markup or move the tag outside the affected phrase, then preview again."
	case errors.Is(err, project.ErrPronunciationNote):
		diagnostic.Code = "INVALID_PRONUNCIATION_NOTE"
		diagnostic.Hint = "Use cue terms --find TERM to check the speaker and current note. Supply the reason and an intact, relevant take:ID."
	default:
		return projectError(err)
	}
	return diagnostic
}
