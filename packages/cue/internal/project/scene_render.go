package project

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

const RenderPrefix = "render:"
const renderPlaybackStage = "rendered"

type RenderedScene struct {
	Identity
	RenderedAudio
	Stems map[string]RenderedAudio `json:"stems,omitempty"`
}

type RenderedAudio struct {
	Ref        string  `json:"ref"`
	Digest     string  `json:"digest"`
	Frames     int64   `json:"frames"`
	DurationMS int64   `json:"duration_ms"`
	Peak       float64 `json:"peak"`
}

type PerformanceCheck struct {
	Frames     int64                   `json:"frames"`
	DurationMS int64                   `json:"duration_ms"`
	Peak       float64                 `json:"peak"`
	Overloads  int64                   `json:"overloads"`
	Warnings   []PerformanceCutWarning `json:"warnings"`
}

type PerformanceCutWarning struct {
	CutFrame       int64  `json:"cut_frame"`
	SuggestedFrame *int64 `json:"suggested_frame,omitempty"`
}

func (p *Project) RenderScene(ctx context.Context, id string, keepStems bool) (RenderedScene, error) {
	var result RenderedScene
	var audio ScriptAudio
	var stems map[string]mix.Value
	var finishedMix bool
	var sourceRecord scriptMixRecord
	snapshot, err := p.inspectProgram(ctx)
	if err != nil {
		return RenderedScene{}, err
	}
	defer snapshot.Close()
	err = func(view *Inspection) error {
		result.Identity = view.Identity
		scene, err := view.Scene(id)
		if err != nil {
			return err
		}
		if scene.Retired || scene.Draft {
			return sceneProblem(ErrTakeMissing, scene.Ref, "a usable recording is missing for this active, ready scene")
		}
		sourceRecord, err = programRun(view).soundRecord(id, true)
		if err != nil {
			return err
		}
		recordedMix, err := view.tx.scriptMixRecord("scene_id", id)
		if err != nil {
			return err
		}
		if err := recordedMix.Settings.checkTiming(id); err != nil {
			return err
		}
		take, err := view.tx.scriptTakeSelection(id, performanceJob)
		if err != nil {
			return err
		}
		if take == "" {
			return sceneProblem(ErrTakeMissing, scene.Ref, "a selected performance recording is missing")
		}
		chosen, err := view.tx.requireTake(take)
		if err != nil {
			return err
		}
		if keepStems && !recordedMix.Layered {
			strategy, err := view.tx.recordingStrategy()
			if err != nil {
				return err
			}
			if strategy.Layout != layeredLayout {
				return sceneProblem(ErrMixStrategy, scene.Ref, "stems require a layered scene")
			}
			run := NewChangeRun(view, p, time.Time{})
			recordedMix, err = run.makeMixRecord(id, recordedMix.Settings, true)
			if err != nil {
				return err
			}
		}
		if recordedMix.Ref != "" || keepStems {
			if err := recordedMix.checkGapEvidence(view.tx, scene.Scene, chosen); err != nil {
				return err
			}
			if chosen.Peak == 0 {
				return sceneProblem(ErrSilentAudio, take, "select a usable performance recording containing a signal")
			}
			finishedMix = true
			if keepStems {
				audio, stems, err = recordedMix.openLayered(p.openEditSource, mix.ReadOptions{BeforeDecode: func(int64) error { return ctx.Err() }}, true)
			} else {
				audio, err = recordedMix.open(p.openEditSource)
			}
			return err
		}
		raw, err := p.openEditSource(assetForTake(chosen))
		if err != nil {
			return err
		}
		if chosen.Peak == 0 {
			return sceneProblem(ErrSilentAudio, take, "select a usable performance recording containing a signal")
		}
		record, err := view.tx.scriptEdit(id, "")
		if err != nil {
			return err
		}
		audio = raw
		if record.Take == take && record.Frames != 0 {
			audio, err = record.open(p.openEditSource)
		}
		return err
	}(snapshot.Inspection)
	if err != nil {
		return RenderedScene{}, err
	}
	if audio.Value.Frames() == 0 {
		return RenderedScene{}, sceneProblem(ErrTakeMissing, ScenePrefix+id, "the selected recording is missing usable audio")
	}
	if keepStems {
		staged := make(map[string]string, len(stems))
		result.Stems = make(map[string]RenderedAudio, len(stems))
		for _, name := range []string{media.DialogueStem, media.EffectsStem, media.AmbienceStem, media.MusicStem, media.UnscoredStem, media.MasterStem} {
			stage := "render-stage-" + rand.Text()
			defer p.metadata.Remove(stage)
			rendered, err := p.stageSceneValue(ctx, id, stage, stems[name], true)
			if err != nil {
				return RenderedScene{}, fmt.Errorf("%s stem: %w", name, err)
			}
			result.Stems[name], staged[name] = rendered, stage
		}
		for name, stem := range result.Stems {
			if err := p.publishMedia(staged[name], renderWAVName(stem.Digest), stem.Digest); err != nil {
				return RenderedScene{}, err
			}
		}
		result.RenderedAudio = result.Stems[media.MasterStem]
		result.Ref = sceneRenderRef(id, sourceRecord, result.Digest)
		result.Stems[media.MasterStem] = result.RenderedAudio
		return result, p.recordSceneRender(result, id, sourceRecord)
	}
	stage := "render-stage-" + rand.Text()
	defer p.metadata.Remove(stage)
	result.RenderedAudio, err = p.stageSceneValue(ctx, id, stage, audio.Value, finishedMix)
	if err != nil {
		return RenderedScene{}, err
	}
	if err := p.publishMedia(stage, renderWAVName(result.Digest), result.Digest); err != nil {
		return RenderedScene{}, err
	}
	result.Ref = sceneRenderRef(id, sourceRecord, result.Digest)
	return result, p.recordSceneRender(result, id, sourceRecord)
}

func sceneRenderRef(id string, inputs scriptMixRecord, digest string) string {
	return RenderPrefix + fingerprint("scene-render", id, inputs, digest)
}

func (p *Project) stageSceneValue(ctx context.Context, id, stage string, value mix.Value, finishedMix bool) (RenderedAudio, error) {
	var result RenderedAudio
	hash := sha256.New()
	reader := scenePCMReader{ctx: ctx, value: value, finishedMix: finishedMix, firstOverload: -1}
	err := p.stageMedia(stage, func(file *os.File) error {
		return media.WriteStereoWAV(io.MultiWriter(file, hash), value.Frames(), &reader)
	})
	if err != nil {
		switch {
		case errors.Is(err, mix.ErrMixOverload):
			return RenderedAudio{}, sceneProblem(mix.ErrMixOverload, ScenePrefix+id, "the scene overloads; reduce the edit's level and render again")
		case errors.Is(err, mix.ErrDecode), errors.Is(err, mix.ErrChangedSource), errors.Is(err, mix.ErrTruncated), errors.Is(err, mix.ErrMissing):
			return RenderedAudio{}, sceneProblem(ErrStaleAudio, ScenePrefix+id, "the recording is damaged: "+err.Error())
		}
		return RenderedAudio{}, err
	}
	if reader.firstOverload >= 0 {
		return RenderedAudio{}, mixOverload(id, reader.firstOverload, reader.mixPeak)
	}
	result.Digest = fmt.Sprintf("%x", hash.Sum(nil))
	result.Ref = RenderPrefix + result.Digest
	result.Frames, result.DurationMS = value.Frames(), media.DurationMS(value.Frames(), mix.WorkingRate)
	result.Peak = reader.peak
	return result, nil
}

func renderWAVName(digest string) string { return "render-" + digest + ".wav" }

func (p *Project) renderPlayback(digest string) (PlaybackSource, string, error) {
	if !validMediaDigest(digest) {
		return PlaybackSource{}, "", ErrPlaybackUnavailable
	}
	name := renderWAVName(digest)
	facts, _, err := mix.Open(mix.Source{Name: RenderPrefix + digest, Open: func() (mix.SourceReader, int64, error) {
		return p.openScriptAudioFile(name)
	}}, mix.OpenOptions{})
	if err != nil || facts.Digest != digest {
		return PlaybackSource{}, "", ErrPlaybackUnavailable
	}
	return PlaybackSource{Ref: RenderPrefix + digest, Digest: digest, Stage: renderPlaybackStage, Frames: facts.Frames, SampleRate: facts.SampleRate}, name, nil
}

// Buffer working PCM in bounded blocks while determining the exact retained
// peak. The staged WAV is discarded if any block overloads.
type scenePCMReader struct {
	ctx           context.Context
	value         mix.Value
	at            int64
	peak          float64
	pending       bytes.Reader
	finishedMix   bool
	firstOverload int64
	mixPeak       float64
}

const sceneReadBlock = 10 * mix.WorkingRate

func (r *scenePCMReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.pending.Len() == 0 {
		if r.at == r.value.Frames() {
			return 0, io.EOF
		}
		frames := make([]mix.Frame, min(sceneReadBlock, r.value.Frames()-r.at))
		levels, err := mix.ReadMix(r.value, r.at, frames, mix.ReadOptions{BeforeDecode: func(int64) error { return r.ctx.Err() }}, func(sample mix.ClippedSample) {
			if r.finishedMix && r.firstOverload < 0 {
				r.firstOverload = sample.Frame
			}
		})
		if err != nil {
			return 0, err
		}
		r.mixPeak = max(r.mixPeak, levels.Peak)
		if !r.finishedMix && levels.Overloads != 0 {
			return 0, mix.ErrMixOverload
		}
		data := make([]byte, len(frames)*4)
		for i, frame := range frames {
			for channel, sample := range frame {
				r.peak = max(r.peak, magnitude(int(sample))/32768)
				binary.LittleEndian.PutUint16(data[i*4+channel*2:], uint16(sample))
			}
		}
		r.at += int64(len(frames))
		r.pending.Reset(data)
	}
	return r.pending.Read(dst)
}

func (p *Project) checkPerformance(tx *catalogTx, scene string) (*PerformanceCheck, error) {
	selected, err := tx.scriptTakeSelection(scene, performanceJob)
	if err != nil || selected == "" {
		return nil, err
	}
	record, err := tx.scriptEdit(scene, "")
	if err != nil || record.Frames == 0 || record.Take != selected {
		return nil, err
	}
	audio, err := record.open(p.openEditSource)
	if err != nil {
		return nil, err
	}
	value := audio.Value
	report := &PerformanceCheck{Frames: value.Frames(), DurationMS: media.DurationMS(value.Frames(), mix.WorkingRate), Warnings: []PerformanceCutWarning{}}
	options := mix.ReadOptions{BeforeDecode: func(int64) error { return tx.ctx.Err() }}
	buffer := make([]mix.Frame, min(sceneReadBlock, value.Frames()))
	for at := int64(0); at < value.Frames(); at += int64(len(buffer)) {
		levels, err := mix.ReadMix(value, at, buffer[:min(int64(len(buffer)), value.Frames()-at)], options, nil)
		if err != nil {
			return report, err
		}
		report.Peak = max(report.Peak, levels.Peak)
		report.Overloads += levels.Overloads
	}
	if _, err := editJoinWindows(audio); err != nil {
		return report, err
	}
	warnings, err := value.CutWarnings(options)
	if err != nil {
		return report, err
	}
	for _, warning := range warnings {
		report.Warnings = append(report.Warnings, PerformanceCutWarning{warning.Frame, warning.SuggestedFrame})
	}
	return report, nil
}

func (p *Project) playbackEditRecord(h playbackHandle) (scriptEditRecord, error) {
	var record scriptEditRecord
	if p == nil {
		return record, ErrPlaybackUnavailable
	}
	err := p.ReadInspection(func(view *Inspection) error {
		var err error
		record, err = view.tx.scriptEdit(strings.TrimPrefix(h.Source.Ref, EditPrefix), h.Source.Revision)
		return err
	})
	if err != nil {
		return record, err
	}
	if record.Frames == 0 || record.Digest != h.Source.Digest {
		return record, ErrPlaybackUnavailable
	}
	return record, nil
}

func (p *Project) playbackEdit(h playbackHandle) ([]byte, string, error) {
	record, err := p.playbackEditRecord(h)
	if err != nil {
		return nil, "", err
	}
	audio, err := record.open(p.openEditSource)
	if err != nil {
		return nil, "", err
	}
	value, err := audio.Value.Clip(h.PhysicalStart, h.PhysicalEnd)
	if err != nil {
		return nil, "", err
	}
	var wav bytes.Buffer
	options := mix.ReadOptions{}
	if h.Stereo {
		err = mix.WriteWAV(&wav, value, options)
		return wav.Bytes(), "stereo", err
	}
	method, err := mix.WriteListeningWAV(&wav, value, options)
	return wav.Bytes(), string(method), err
}
