package entry

import (
	"github.com/lurkshark/cue/packages/cue/internal/wave"
	"io"
)

type directKey struct {
	Key string `json:"key"`
	ID  string `json:"id"`
}

func loadRoom(path string) (*wave.Source, *diagnostic) {
	if path == "" {
		return nil, nil
	}
	f, d := openAudio(path)
	if d != nil {
		return nil, d
	}
	return readSource(f)
}

func (p *project) direct(args []string, in io.Reader) (any, *diagnostic) {
	var room string
	if len(args) == 9 && args[1] == "--room" {
		room = args[2]
		args = append([]string{args[0]}, args[3:]...)
	}
	if len(args) != 7 || args[1] != "--revision" || args[3] != "--key" || args[5] != "--reason" {
		return nil, &diagnostic{"USAGE", directHelp}
	}
	rev, key, reason := args[2], args[4], args[6]
	if !meaningful(key) {
		return nil, &diagnostic{"INVALID_RECIPE", directHelp}
	}
	src, d := readScript(args[0], in)
	if d != nil {
		return nil, d
	}
	bed, d := loadRoom(room)
	var digest string
	if bed != nil {
		digest = bed.Digest
	}
	// Resolve completed requests before checking current issue or policy.
	// A retry is read-only and must never reinstall a superseded edit.
	for _, k := range p.Direct {
		if k.Key != key {
			continue
		}
		f, _ := p.findOption(k.ID)
		r := p.receiptFor(k.ID)
		if d != nil || f.Revision != rev || r.Reason != reason || f.Script != hash(src) || f.Room != digest {
			return nil, &diagnostic{"KEY_CONFLICT", "Use the same inputs, revision and reason or a new key."}
		}
		return r, nil
	}
	if d != nil {
		return nil, d
	}
	if rev != p.Revision {
		return nil, staleChoice
	}
	if p.Issue == nil {
		return nil, &diagnostic{"NO_ISSUE", issueHelp}
	}
	if p.mode() == "consultative" {
		return nil, &diagnostic{"PRODUCER_REQUIRED", "Use --propose and ask the producer to choose before applying."}
	}
	if !meaningful(reason) {
		return nil, reasonRequired
	}
	b, sources, d := p.prepare(src, bed)
	if d != nil {
		return nil, d
	}
	if len(b.Options) != 1 {
		return nil, &diagnostic{"INVALID_RECIPE", "Supply one option for direct apply. Use --propose for alternatives."}
	}
	f, d := p.freeze(b, sources)
	if d != nil {
		return nil, d
	}
	// Keep the plan and retry identity private until apply commits the receipt.
	staged := *p
	staged.Frozen = append(p.Frozen, *f)
	id := f.Options[0].ID
	staged.Direct = append(p.Direct, directKey{key, id})
	return staged.apply(id, reason, "")
}

const directHelp = "For one known option use cue run --apply FILE [--room WAV] --revision REV --key KEY --reason TEXT. To retry, use the identical inputs and key. Consultative work requires a proposal."
