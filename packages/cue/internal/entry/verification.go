package entry

import "strconv"

type verification struct {
	ID     string `json:"id"`
	Result string `json:"result"`
	note
}

func (v verification) valid(o *audition) bool {
	return o != nil && v.Revision != "" && v.Digest == o.Digest && v.Start >= 0 && v.End > v.Start && v.End <= o.Frames && meaningful(v.Text) && (v.Result == "pass" || v.Result == "fail")
}

func (p *project) verify(id, rev, first, last, result, text string) (any, *diagnostic) {
	if p.Active == "" || id != p.Active || rev != p.Revision {
		return nil, staleChoice
	}
	f, o := p.findOption(id)
	start, e1 := strconv.ParseInt(first, 10, 64)
	end, e2 := strconv.ParseInt(last, 10, 64)
	if e1 != nil || e2 != nil || start < 0 || end <= start || end > o.Frames {
		return nil, &diagnostic{"INVALID_RANGE", "Specify the output range actually heard in 48000 Hz frames."}
	}
	v := verification{id, result, note{rev, o.Digest, start, end, text}}
	if !v.valid(o) {
		return nil, &diagnostic{"INVALID_VERIFICATION", verifyHelp}
	}
	if _, d := p.render(f, o); d != nil {
		return nil, d
	}
	updated := *p
	updated.Checks = append(p.Checks, v)
	return map[string]any{"project": p.ID, "revision": p.Revision, "check": v, "approval": "pending"}, p.save(updated)
}

const verifyHelp = "Listen to the committed passage before using verify_args from cue review edit. Replace RESULT with pass or fail and TEXT with what you heard. Verification applies to that range and revision only. Human approval is separate."
