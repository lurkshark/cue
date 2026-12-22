package entry

import (
	"crypto/rand"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

type policy struct {
	Mode       string `json:"mode"`
	Preference string `json:"preference"`
}

func (c policy) valid() bool {
	return (c.Mode == "delegated" || c.Mode == "consultative" || c.Mode == "autonomous") && meaningful(c.Preference)
}

func (p *project) mode() string {
	if p.Policy == nil {
		return "delegated"
	}
	return p.Policy.Mode
}

func (p *project) setPolicy(mode, preference string) (any, *diagnostic) {
	c := policy{mode, preference}
	if !c.valid() {
		return nil, &diagnostic{"INVALID_POLICY", choiceHelp}
	}
	updated := *p
	updated.Policy = &c
	return updated.next(), p.save(updated)
}

type receipt struct {
	Project      string `json:"project"`
	Revision     string `json:"revision"`
	ID           string `json:"id"`
	Digest       string `json:"sha256"`
	Actor        string `json:"actor"`
	Reason       string `json:"reason"`
	Policy       string `json:"policy"`
	Choice       string `json:"producer_choice,omitempty"`
	Verification string `json:"verification"`
	Approval     string `json:"approval"`
}

type reversal struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

func (p *project) receiptFor(id string) *receipt {
	for i := range p.Receipts {
		if p.Receipts[i].ID == id {
			return &p.Receipts[i]
		}
	}
	return nil
}

func (p *project) validChoices() bool {
	if p.Policy != nil && !p.Policy.valid() {
		return false
	}
	for _, r := range p.Receipts {
		_, o := p.findOption(r.ID)
		if o == nil || r.Project != p.ID || r.Digest != o.Digest || !meaningful(r.Revision) || !meaningful(r.Reason) || r.Approval != "pending" || r.Verification != "pending" {
			return false
		}
	}
	for _, v := range p.Checks {
		_, o := p.findOption(v.ID)
		if p.receiptFor(v.ID) == nil || !v.valid(o) {
			return false
		}
	}
	return p.Active == "" || p.receiptFor(p.Active) != nil
}

func (p *project) render(f *frozen, o *audition) (*wave.Source, *diagnostic) {
	take, d := p.rawSource()
	if d != nil {
		return nil, &diagnostic{"DAMAGED_TAKE", "Restore the source WAV before rendering."}
	}
	sources := wave.Sources{"take": take}
	if f.Room != "" {
		room, d := p.savedAudio(f.Room)
		if d != nil {
			return nil, &diagnostic{"DAMAGED_ROOM", "Restore .cue/" + f.Room + ".wav before rendering."}
		}
		sources["room"] = room
	}
	cuts := slices.Clone(o.Clips)
	data, err := sources.Render(cuts)
	if err != nil || !slices.Equal(cuts, o.Clips) || hash(data) != o.Digest {
		return nil, damagedOption
	}
	w, err := wave.Decode(data)
	if err != nil || w.Frames != o.Frames {
		return nil, damagedOption
	}
	return w, nil
}

var staleChoice = &diagnostic{"STALE_PROJECT", "Use cue next. Compare the current brief and prepare fresh options."}
var reasonRequired = &diagnostic{"INVALID_REASON", "Give a nonblank reason for this decision."}
var producerRequired = &diagnostic{"PRODUCER_REQUIRED", "Ask the producer to choose this exact option. Report their explicit choice with --producer-choice TEXT."}

func (p *project) apply(id, reason, choice string) (any, *diagnostic) {
	if r := p.receiptFor(id); r != nil {
		return r, nil
	}
	f, o := p.findOption(id)
	if o == nil {
		return nil, unknownOption
	}
	if f.Revision != p.Revision || p.Issue == nil || *p.Issue != f.Evidence {
		return nil, staleChoice
	}
	if !meaningful(reason) {
		return nil, reasonRequired
	}
	if p.mode() == "consultative" && !meaningful(choice) {
		return nil, producerRequired
	}
	if _, d := p.savedAudio(o.Digest); d != nil {
		return nil, d
	}
	if _, d := p.render(f, o); d != nil {
		return nil, d
	}
	updated := *p
	updated.Revision = rand.Text()
	updated.Issue = nil
	updated.Active = id
	r := receipt{Project: p.ID, Revision: updated.Revision, ID: id, Digest: o.Digest, Reason: reason, Actor: "agent", Policy: p.mode(), Approval: "pending", Verification: "pending"}
	if meaningful(choice) {
		r.Actor = "producer-reported"
		r.Choice = choice
	}
	updated.Receipts = append(p.Receipts, r)
	return r, p.save(updated)
}

func (p *project) undo(id, rev, reason string) (any, *diagnostic) {
	if p.Active == "" || p.Active != id || p.Revision != rev {
		return nil, staleChoice
	}
	if !meaningful(reason) {
		return nil, reasonRequired
	}
	if _, d := p.rawSource(); d != nil {
		return nil, d
	}
	updated := *p
	updated.Revision = rand.Text()
	updated.Issue = nil
	updated.Active = ""
	updated.Reversals = append(p.Reversals, reversal{id, updated.Revision, reason})
	return updated.next(), p.save(updated)
}

func (p *project) decisionGuidance(r map[string]any) {
	r["policy"] = p.mode()
	if n := len(p.Reversals); n > 0 {
		r["last_undo"] = p.Reversals[n-1]
	}
	if p.Active == "" {
		return
	}
	// Keep the raw cursor available without restarting intake on the listener.
	if args, ok := r["next_args"]; ok {
		r["raw_next_args"] = args
	}
	_, edit := p.findOption(p.Active)
	receipt := p.receiptFor(p.Active)
	r["stage"] = "edit"
	r["active_id"], r["reason"] = p.Active, receipt.Reason
	r["edit_sha256"], r["edit_frames"] = receipt.Digest, edit.Frames
	r["verification"], r["approval"] = "pending", "pending"
	r["next_args"] = []string{"review", "edit", "--out", "PATH"}
	task := "Listen to the edit before using verify_args."
	if v := p.latestCheck(); v != nil {
		r["verification"] = v.Result
		r["checked_output_frames"] = []int64{v.Start, v.End}
		r["next_args"] = []string{"show", p.Active}
		task = "The reported edit range passed. Inspect the evidence."
		if v.Result == "fail" {
			task = "Edit check failed. Inspect the evidence and reconsider or use cue undo."
		}
	}
	r["guidance"] = task + " Use cue show " + p.Active + " or cue review edit [START END] --out PATH (48000 Hz). Coverage refers to raw audio. Approval is separate."
}

func (p *project) latestCheck() *verification {
	for i := len(p.Checks) - 1; i >= 0; i-- {
		v := &p.Checks[i]
		if v.ID == p.Active && v.Revision == p.Revision {
			return v
		}
	}
	return nil
}

const choiceHelp = `Use cue apply ID --reason TEXT for a reversible local choice. Consult the producer on significant changes. Only on explicit direction set cue policy MODE --preference TEXT (delegated by default, autonomous within brief, consultative requires appending --producer-choice TEXT to apply). A reported choice is not approval. Review with cue review edit [START END] --out PATH. Restore raw with cue undo ID --revision REV --reason TEXT.`
