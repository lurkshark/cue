package project

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"reflect"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// Layered and placement mixes share the scene's review history and repair links.
type layeredMixSettings struct {
	Draft    json.RawMessage `json:"draft"`
	Manifest MixReport       `json:"manifest"`
}

type MixAudioLoader func(ref string, info media.ProbeResult, read func() (media.Audio, error)) (media.Audio, error)

func InvalidLayeredDraft(id, detail string) error {
	return sceneProblem(ErrInvalidMixDraft, ScenePrefix+id, detail)
}

func (w *WorkingCopy) SetLayers(id string, body []byte, load MixAudioLoader, reserve func(int64) error, check func() error) error {
	scene, view, err := w.layeredMixScene(id)
	if err != nil {
		return err
	}
	draft, err := parseLayeredDraft(body, scene.Ref)
	if err != nil {
		return err
	}
	settings, err := w.editPlacementSettings(id)
	if err != nil {
		return err
	}
	if len(settings.current.Placements) != 0 || settings.current.hasAutomation() {
		return sceneProblem(ErrInvalidMixDraft, scene.Ref, "clear placements and gain envelopes before setting a layered draft")
	}
	selected := view.selections[id]
	if selected[performanceJob] == "" {
		return missingMixSelection(scene.Ref)
	}
	take, err := w.tx.take(selected[performanceJob])
	if err != nil {
		return err
	}
	read := func(take Take, subject string) (media.Audio, error) {
		return load(take.Ref, take.ProbeResult, func() (media.Audio, error) {
			audio, err := w.TakeAudio(take, check)
			if err != nil {
				return media.Audio{}, sceneProblem(ErrReviewSource, subject, err.Error())
			}
			return audio, nil
		})
	}
	options := layeredRenderOptions{stems: true, reserve: reserve, check: check, load: read}
	mix, err := compileLayeredMix(w.tx, scene.Scene, take, selected, draft, scene.Ref, options)
	if err != nil {
		return err
	}
	report := mix.mixReport(mixSource(take, scene.Revision))
	if saved := settings.before.Layered; saved != nil {
		prior, err := parseLayeredDraft(saved.Draft, scene.Ref)
		if err != nil {
			return err
		}
		if reflect.DeepEqual(prior, draft) && fingerprint(saved.Manifest) == fingerprint(report) {
			delete(w.edits.placements, id)
			delete(w.edits.placementMixes, id)
			w.approval = nil
			return nil
		}
	}
	settings.current.Layered = &layeredMixSettings{Draft: bytes.Clone(body), Manifest: report}
	w.keepPlacementSettings(id, settings)
	w.edits.placementMixes[id] = stagedPlacementMix{
		audio: mix.audio, take: take, frames: mix.audio.Frames(), placements: settings,
	}
	return nil
}

func (v *Inspection) layeredMixScene(id string) (InspectionScene, *approvalView, error) {
	scene, err := v.Scene(id)
	if err != nil {
		return scene, nil, err
	}
	if err := checkMixSceneReadiness(scene.SceneSummary, scene.Retired); err != nil {
		return scene, nil, err
	}
	view, err := v.approvals()
	if err != nil {
		return scene, nil, err
	}
	if view.strategy.Layout != layeredLayout {
		return scene, nil, sceneProblem(ErrMixStrategy, scene.Ref, "choose a layered scene for this draft")
	}
	return scene, view, nil
}

// Check the live bindings before using the committed mix as a current result.
// Historical review reads continue to use their exact saved WAV.
func (p *Project) verifyLayeredInputs(tx *catalogTx, scene Scene, selected map[string]string, report MixReport, check func() error) error {
	verify := func(job, subject, digest, ref string) error {
		if selected[job] == "" {
			return sceneProblem(ErrMixSelection, subject, "select the recording bound to this layered draft")
		}
		take, err := tx.take(selected[job])
		if err != nil {
			return err
		}
		if take.Digest != digest || ref != "" && take.Ref != ref {
			return sceneProblem(ErrMixDraftSource, subject, "recheck and set the layered draft for the current recording")
		}
		if err := p.verifyOriginalWith(take, func(r io.Reader) (string, error) {
			return media.DigestChecked(r, check)
		}); err != nil {
			if stopped := check(); stopped != nil {
				return stopped
			}
			return sceneProblem(ErrReviewSource, subject, err.Error())
		}
		return nil
	}
	if err := verify(performanceJob, report.Take, report.SourceDigest, report.Take); err != nil {
		return err
	}
	stems := layeredSoundStems(scene)
	for _, id := range slices.Sorted(maps.Keys(report.Layers)) {
		layer := report.Layers[id]
		if stems[id] != layer.Stem {
			return sceneProblem(ErrInvalidMixDraft, id, "recheck the layered draft against the current scene cues")
		}
		if err := verify(id, id, layer.SourceDigest, layer.Take); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) readLayeredMix(mix *placementMix, check func() error) (media.Audio, error) {
	file, err := p.openStoredMedia(placementMixWAV(mix.digest))
	if err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, mix.ref, err.Error())
	}
	defer file.Close()
	audio, err := media.ReadWorkingAudio(file, mix.ref, mix.reviewSource().ProbeResult, check)
	if err != nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, mix.ref, err.Error())
	}
	return audio.WithEditMap(MixReviewStage, mix.digest, mix.spans, nil), nil
}

func (v *Inspection) LayeredMixAudio(id string, load MixAudioLoader, check func() error) (media.Audio, bool, error) {
	settings, err := v.placementSettings(id)
	if err != nil || settings.Layered == nil {
		return media.Audio{}, false, err
	}
	scene, view, err := v.layeredMixScene(id)
	if err != nil {
		return media.Audio{}, true, err
	}
	if err := v.project.verifyLayeredInputs(v.tx, scene.Scene, view.selections[id], settings.Layered.Manifest, check); err != nil {
		return media.Audio{}, true, err
	}
	audio, err := v.loadLayeredMixAudio(id, load, check)
	return audio, true, err
}

func (v *Inspection) loadLayeredMixAudio(id string, load MixAudioLoader, check func() error) (media.Audio, error) {
	if v.edits != nil {
		if staged, ok := v.edits.placementMixes[id]; ok {
			return staged.audio, nil
		}
	}
	mix, err := v.tx.placementMix("scene_id", id)
	if err != nil {
		return media.Audio{}, err
	}
	if mix == nil {
		return media.Audio{}, sceneProblem(ErrReviewSource, ScenePrefix+id, "restore the committed layered mix")
	}
	return load(mix.ref, mix.reviewSource().ProbeResult, func() (media.Audio, error) {
		return v.project.readLayeredMix(mix, check)
	})
}
