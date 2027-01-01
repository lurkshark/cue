package project

import (
	"math/big"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type FinalPause struct {
	Cue           string   `json:"cue"`
	RequestedMS   *big.Int `json:"requested_ms"`
	Status        string   `json:"status"`
	AvailableMS   *int64   `json:"available_ms,omitempty"`
	Evidence      string   `json:"evidence,omitempty"`
	ListenArgs    []string `json:"listen_args"`
	ListenStartMS int64    `json:"-"`
	ListenEndMS   int64    `json:"-"`
}

func closingPause(cues []Cue) (*FinalPause, Cue) {
	var pause *FinalPause
	for i := len(cues) - 1; i >= 0; i-- {
		cue := cues[i]
		if cue.Kind == "music" {
			continue
		}
		if cue.Kind != "pause" {
			return pause, cue
		}
		if pause == nil {
			pause = &FinalPause{RequestedMS: new(big.Int)}
		}
		pause.Cue = cue.ID
		pause.RequestedMS.Add(pause.RequestedMS, big.NewInt(cue.DurationMS))
	}
	return pause, Cue{}
}

func (p *Project) checkSelectedRecording(tx *catalogTx, take Take, pause *FinalPause, lastSound Cue, integrity map[string]string) (RecordingJob, error) {
	return p.checkSelectedRecordingWithOptions(tx, take, pause, lastSound, integrity, CompileOptions{})
}

func (p *Project) checkSelectedRecordingWithOptions(tx *catalogTx, take Take, pause *FinalPause, lastSound Cue, integrity map[string]string, options CompileOptions) (RecordingJob, error) {
	entry := RecordingJob{Job: take.Job, Take: take.Ref}
	if pause == nil {
		entry.Status = p.originalIntegrity(take, integrity)
		return entry, nil
	}

	mark, err := tx.confirmedDialogueMark(take, lastSound)
	if err != nil {
		return RecordingJob{}, err
	}
	var ending media.QuietEnding
	var measureEnding *media.QuietEnding
	if mark == nil {
		measureEnding = &ending
	}
	entry.Status, err = p.inspectOriginalEnding(take, options, measureEnding)
	if err != nil {
		return RecordingJob{}, err
	}
	integrity[take.originalName()] = entry.Status
	if entry.Status == RecordingUsable {
		pause.describe(take, mark, ending)
		entry.FinalPause = pause
	}
	return entry, nil
}

func (p *FinalPause) describe(take Take, mark *TakeMark, ending media.QuietEnding) {
	const leadInMS = 350
	p.ListenEndMS = take.DurationMS
	var startMS, endFrame int64
	switch {
	case mark != nil:
		p.Evidence = "mark"
		startMS = mark.StartMS
		endFrame = min(take.Frames, media.FrameAtMS(mark.EndMS, take.SampleRate))
	case ending.EventEnd != 0:
		p.Evidence = "measured"
		startMS = media.FloorMS(ending.EventStart, take.SampleRate)
		endFrame = ending.EventEnd
	default:
		p.Status = "unclear"
		p.ListenStartMS = max(0, media.FloorMS(ending.EventStart, take.SampleRate)-leadInMS)
		return
	}

	p.ListenStartMS = max(0, startMS-leadInMS)
	available := take.Frames - endFrame
	availableMS := media.DurationMS(available, take.SampleRate)
	p.AvailableMS = &availableMS
	p.Status = "met"
	// Compare the source frames before rounding the displayed duration.
	if p.RequestedMS.Cmp(big.NewInt(media.FloorMS(2*available, take.SampleRate))) > 0 {
		p.Status = "short"
	}
}
