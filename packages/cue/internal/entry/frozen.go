package entry

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

type frozen struct {
	batch
	Evidence issue  `json:"issue"`
	Nonce    string `json:"nonce"`
}

// Bind each ID to the complete comparison, including its order and evidence.
// Recompute on open so corrupted metadata cannot silently retarget a choice.
func (f frozen) identity() string {
	f.Options = append([]audition(nil), f.Options...)
	for i := range f.Options {
		f.Options[i].ID = ""
	}
	data, _ := json.Marshal(f)
	return hash(data)[:32]
}

func (p *project) validOptions() bool {
	for _, f := range p.Frozen {
		if p.Take == nil || f.Project != p.ID || f.Take != p.Take.Digest || !f.Evidence.valid(p) || f.Evidence.ID != f.IssueID || f.Evidence.Observation.Revision != f.Revision || len(f.Options) == 0 || len(f.Options) > 6 {
			return false
		}
		key := f.identity()
		for i, o := range f.Options {
			if o.ID != fmt.Sprintf("cut:%s-%d", key, i+1) || o.Frames <= 0 || o.Frames > 60*48000 {
				return false
			}
		}
	}
	return true
}

func (p *project) currentOptions() []audition {
	var all []audition
	for _, f := range p.Frozen {
		if p.Issue != nil && f.IssueID == p.Issue.ID && f.Revision == p.Revision {
			all = append(all, f.Options...)
		}
	}
	return all
}

func (p *project) findOption(id string) (*frozen, *audition) {
	for i := range p.Frozen {
		f := &p.Frozen[i]
		for j := range f.Options {
			if f.Options[j].ID == id {
				return f, &f.Options[j]
			}
		}
	}
	return nil, nil
}

var unknownOption = &diagnostic{"UNKNOWN_OPTION", "Choose a saved ID from cue show issue."}
var damagedOption = &diagnostic{"DAMAGED_OPTION", "Restore the frozen WAV matching the digest in cue show ID."}

func (p *project) showOption(id string) (any, *diagnostic) {
	f, o := p.findOption(id)
	if o == nil {
		return nil, unknownOption
	}
	r := map[string]any{"project": p.ID, "revision": p.Revision, "base_revision": f.Revision, "issue": f.Evidence, "option": o, "take_sha256": f.Take, "script_sha256": f.Script, "approval": "pending"}
	r["active"] = p.Active == id
	if p.Active == id {
		r["verification"] = "pending"
		if v := p.latestCheck(); v != nil {
			r["verification"] = v.Result
		}
	}
	var comparison []map[string]any
	for _, entry := range f.Options {
		comparison = append(comparison, map[string]any{"id": entry.ID, "label": entry.Label, "frames": entry.Frames, "sha256": entry.Digest})
	}
	r["comparison"] = comparison
	if receipt := p.receiptFor(id); receipt != nil {
		r["receipt"] = receipt
		var checks []verification
		for _, v := range p.Checks {
			if v.ID == id {
				checks = append(checks, v)
			}
		}
		r["checks"] = checks
	}
	if f.Room != "" {
		r["room_sha256"] = f.Room
	}
	return r, nil
}

// Publish immutable media before committing references. Never follow or
// overwrite a conflicting destination, even on a retry.
func (p *project) storeAudio(data []byte, digest string) *diagnostic {
	dest := p.mediaPath(digest)
	failure := &diagnostic{"SAVE_FAILED", "Check space and permissions in .cue."}
	tmp, err := os.CreateTemp(filepath.Dir(p.marker), ".audio-*")
	if err != nil {
		return failure
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if tmp.Close() != nil || err != nil {
		return failure
	}
	if err = os.Link(tmp.Name(), dest); err == nil {
		return nil
	}
	if !os.IsExist(err) {
		return failure
	}
	if _, d := p.savedAudio(digest); d != nil {
		return &diagnostic{"MEDIA_CONFLICT", "Check the conflicting .cue/" + digest + ".wav."}
	}
	return nil
}

func (p *project) savedAudio(digest string) (*wave.Source, *diagnostic) {
	file, err := openStored(p.mediaPath(digest))
	if err != nil {
		return nil, damagedOption
	}
	w, d := readSource(file)
	if d != nil || w.Digest != digest {
		return nil, damagedOption
	}
	return w, nil
}

func (p *project) freeze(b *batch, sources wave.Sources) (*frozen, *diagnostic) {
	if bed := sources["room"]; bed != nil {
		if d := p.storeAudio(bed.Data, bed.Digest); d != nil {
			return nil, d
		}
	}
	for i := range b.Options {
		o := &b.Options[i]
		data, err := sources.Render(o.Clips)
		if err != nil {
			return nil, &diagnostic{"INVALID_RECIPE", err.Error()}
		}
		o.Digest = hash(data)
		if d := p.storeAudio(data, o.Digest); d != nil {
			return nil, d
		}
	}
	f := &frozen{*b, *p.Issue, rand.Text()}
	key := f.identity()
	for i := range f.Options {
		f.Options[i].ID = fmt.Sprintf("cut:%s-%d", key, i+1)
	}
	return f, nil
}

func (p *project) reviewOption(id string, args []string) (any, *diagnostic) {
	stage := "audition"
	if id == "edit" {
		if p.Active == "" {
			return nil, &diagnostic{"NO_EDIT", "Use cue next and compare saved options first."}
		}
		id, stage = p.Active, "edit"
	}
	f, o := p.findOption(id)
	if o == nil {
		return nil, unknownOption
	}
	var w *wave.Source
	var d *diagnostic
	if stage == "edit" {
		w, d = p.render(f, o)
	} else {
		w, d = p.savedAudio(o.Digest)
	}
	if d != nil {
		return nil, d
	}
	var start int64
	end := w.Frames
	if len(args) == 4 {
		var e1, e2 error
		start, e1 = strconv.ParseInt(args[0], 10, 64)
		end, e2 = strconv.ParseInt(args[1], 10, 64)
		if e1 != nil || e2 != nil || start < 0 || end <= start || end > w.Frames || end-start > 480000 {
			return nil, &diagnostic{"INVALID_RANGE", "Use up to ten seconds in 48000 Hz output frames, end exclusive."}
		}
	}
	path := args[len(args)-1]
	if d := writeExcerpt(w.Info, bytes.NewReader(w.Data), path, start, end); d != nil {
		return nil, d
	}
	r := map[string]any{"project": p.ID, "revision": p.Revision, "id": id, "label": o.Label, "stage": stage, "sha256": o.Digest, "start_frame": start, "end_frame": end, "sample_rate_hz": 48000, "path": path}
	if stage == "edit" {
		r["verify_args"] = []string{"verify", id, "--revision", p.Revision, "--heard", strconv.FormatInt(start, 10), strconv.FormatInt(end, 10), "--result", "RESULT", "--note", "TEXT"}
		r["guidance"] = verifyHelp
	}
	return r, nil
}

const proposeHelp = "Save alternatives with cue run --propose FILE [--room WAV]. Recover IDs with cue show issue. Inspect cue show ID. Hear cue review ID [START END] --out PATH (48 kHz output frames). After selection use the comparison in cue show ID to replay alternatives. After undo find that ID in last_undo. Approval remains pending."
