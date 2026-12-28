package hosted

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type Nomination struct {
	Candidate *project.Candidate
	Windows   []project.ReviewSpan
}

type candidateState struct {
	Nomination
	nominationLine int
}

func (e *execution) closeProgramCandidates() {
	e.candidateMu.Lock()
	candidates := e.programCandidates
	e.candidateMu.Unlock()
	for _, candidate := range candidates {
		candidate.Close()
	}
}

func projectCandidate(o *object) (starlark.Value, error) {
	return bind(o, "candidate", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var label string
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "label", &label); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		if !utf8.ValidString(label) || strings.TrimSpace(label) == "" {
			return nil, errors.New("candidate requires a nonblank UTF-8 label")
		}
		e := o.host
		if err := e.requireCapability(project.RecipeAudioCapability); err != nil {
			return nil, err
		}
		candidate, err := e.working.CaptureProgramCandidate(label, e.loadAudio, e.programCache, project.ProgramCandidateLimits{
			Reserve: e.debitScratch, Capture: e.debitCapture, Scratch: e.programScratch,
			Decode: e.debitDecode, Spool: e.debitProgramSpool, Check: e.checkTime,
		})
		if err != nil {
			return nil, err
		}
		e.candidateMu.Lock()
		err = e.checkTime()
		if err == nil {
			e.programCandidates = append(e.programCandidates, candidate)
		}
		e.candidateMu.Unlock()
		if err != nil {
			candidate.Close()
			return nil, err
		}
		return newCandidate(o, candidate), nil
	})
}

func sceneCandidate(o *object) (starlark.Value, error) {
	return bind(o, "candidate", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var label string
		var edit, issueValue starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "label", &label, "edit", &edit, "issue?", &issueValue); err != nil {
			return nil, err
		}
		if err := o.requireWorking(); err != nil {
			return nil, err
		}
		if !utf8.ValidString(label) || strings.TrimSpace(label) == "" {
			return nil, errors.New("candidate requires a nonblank UTF-8 label")
		}
		var issue string
		if issueValue != nil {
			var ok bool
			if issue, ok = starlark.AsString(issueValue); !ok || issue == "" {
				return nil, errors.New("issue must be a bare issue ID")
			}
		}
		audio, err := audioValue(edit)
		if err != nil {
			return nil, err
		}
		take, prior, err := o.view().PerformanceSelection(o.id)
		if err != nil {
			return nil, err
		}
		before, err := loadPerformance(o, take, prior)
		if err != nil {
			return nil, err
		}
		e := o.host
		if err := e.debitCapture(int64(len(label)) + 256); err != nil {
			return nil, err
		}
		candidate, err := e.working.CaptureCandidate(label, take, prior, before, audio, issue, func(cost int64) error {
			if err := e.debitScratch(cost); err != nil {
				return err
			}
			return e.debitCapture(cost)
		})
		if err != nil {
			return nil, err
		}
		return newCandidate(o, candidate), nil
	})
}

func newCandidate(o *object, candidate *project.Candidate) *object {
	e := o.host
	e.candidateCount++
	return &object{
		host: e, family: "Candidate", id: strconv.Itoa(e.candidateCount), scope: o.id, revision: o.revision,
		data: &candidateState{Nomination: Nomination{Candidate: candidate}},
	}
}

func candidateListen(o *object) (starlark.Value, error) {
	return bind(o, "listen", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var start, end int64
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "start", &start, "end", &end); err != nil {
			return nil, err
		}
		c := o.data.(*candidateState)
		e := o.host
		reserve, release := e.programScratch()
		clip, err := c.Candidate.Clip(start, end, reserve, e.checkTime)
		release()
		if err != nil {
			return nil, err
		}
		if err := o.host.audition(clip, c.Candidate.Label()); err != nil {
			return nil, err
		}
		if c.Candidate.Cache() != nil {
			e.programAudition = true
		}
		window := clip.Metadata().TimeMap
		c.Windows = append(c.Windows, project.ReviewSpan{StartFrame: window.StartFrame, EndFrame: window.EndFrame})
		return starlark.None, nil
	})
}

func candidatePropose(o *object) (starlark.Value, error) {
	return bind(o, "propose", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 0); err != nil {
			return nil, err
		}
		if err := o.host.checkModuleEffect(); err != nil {
			return nil, err
		}
		if o.host.directApply {
			return nil, errors.New("candidate.propose is unavailable during direct apply. Use cue run --propose to save the comparison")
		}
		c := o.data.(*candidateState)
		if c.nominationLine == 0 {
			c.nominationLine = int(thread.CallFrame(1).Pos.Line)
			o.host.nominations = append(o.host.nominations, c)
		}
		return starlark.None, nil
	})
}

func clipAudioMillis(source media.Audio, start, end int64) (media.Audio, error) {
	if start < 0 || end <= start || end > media.DurationMS(source.Frames(), media.StereoRate) {
		return media.Audio{}, errors.New("choose a nonempty millisecond range within the audio duration")
	}
	return source.Clip(media.FrameAtMS(start, media.StereoRate), min(source.Frames(), media.FrameAtMS(end, media.StereoRate)))
}
