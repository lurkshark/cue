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
	"path/filepath"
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
	Cache *ProgramCacheStats       `json:"cache,omitempty"`
	Stale *bool                    `json:"stale,omitempty"`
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

func (v *DeliverySnapshot) RenderScene(ctx context.Context, id string, keepStems bool, progress DeliveryProgress) (RenderedScene, error) {
	p := v.project
	progress.report(ScenePrefix+id, 0, false)
	cache := p.deliveryCache(false)
	defer cache.close()
	inputs, inputErr := v.sceneDeliveryInputs(id)
	work := newDeliveryWork()
	key := deliveryKey("scene render", inputs.key, keepStems)
	if inputErr == nil && inputs.frames > 0 && verifyAudioAssets(ctx, p, inputs.assets, map[string]bool{}) == nil {
		if saved, ok := v.cachedSceneRender(ctx, cache, key, id, keepStems, inputs); ok {
			work.deliveryRange(ScenePrefix+id, ReviewSpan{EndFrame: saved.Frames}, true)
			saved.Cache = &work
			err := p.recordSceneRender(&saved, id, inputs.sceneRevision, inputs.record)
			progress.report(ScenePrefix+id, 0.98, true)
			return saved, err
		}
	}
	if inputErr != nil {
		// Invalid catalog inputs should never produce a reusable entry.
		cache = &deliveryCache{}
	}
	result, err := v.renderScene(ctx, id, keepStems, &work, cache, key, progress)
	if err != nil {
		return result, err
	}
	work.deliveryRange(ScenePrefix+id, ReviewSpan{EndFrame: result.Frames}, work.DrySourceDecodedFrames == 0)
	result.Cache = &work
	progress.report(ScenePrefix+id, 0.98, true)
	return result, nil
}

var sceneStemNames = []string{media.DialogueStem, media.EffectsStem, media.AmbienceStem, media.MusicStem, media.UnscoredStem, media.MasterStem}

func (v *DeliverySnapshot) cachedSceneRender(ctx context.Context, cache *deliveryCache, key, id string, keepStems bool, inputs sceneDeliveryInputs) (RenderedScene, bool) {
	names := []string{media.MasterStem}
	result := RenderedScene{Identity: v.Identity}
	if keepStems {
		names = sceneStemNames
		result.Stems = make(map[string]RenderedAudio, len(names))
	}
	size := int64(44) + inputs.frames*media.StereoFrameBytes
	for _, name := range names {
		var part RenderedAudio
		file, ok := cache.load(ctx, deliveryKey("scene WAV", key, name), size, &part)
		if !ok {
			return RenderedScene{}, false
		}
		file.Close()
		if v.project.verifyMedia(renderWAVName(part.Digest), part.Digest) != nil {
			return RenderedScene{}, false
		}
		if name == media.MasterStem {
			part.Ref = sceneRenderRef(id, inputs.sceneRevision, inputs.record, part.Digest)
			result.RenderedAudio = part
		}
		if keepStems {
			result.Stems[name] = part
		}
	}
	return result, true
}

func (v *DeliverySnapshot) renderScene(ctx context.Context, id string, keepStems bool, work *ProgramCacheStats, cache *deliveryCache, key string, progress DeliveryProgress) (RenderedScene, error) {
	p := v.project
	var result RenderedScene
	var audio ScriptAudio
	var stems map[string]mix.Value
	var finishedMix bool
	var sourceRecord scriptMixRecord
	var sceneRevision string
	options := mix.ReadOptions{BeforeDecode: func(n int64) error {
		work.DrySourceDecodedFrames += n
		return ctx.Err()
	}}
	err := func(view *Inspection) error {
		result.Identity = view.Identity
		scene, err := view.Scene(id)
		if err != nil {
			return err
		}
		if scene.Retired || scene.Draft {
			return sceneProblem(ErrTakeMissing, scene.Ref, "a usable recording is missing for this active, ready scene")
		}
		sceneRevision = scene.Revision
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
				audio, stems, err = recordedMix.openLayered(p.openEditSource, options, true)
			} else {
				audio, err = recordedMix.openWithOptions(p.openEditSource, options)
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
	}(v.Inspection)
	if err != nil {
		return RenderedScene{}, err
	}
	if audio.Value.Frames() == 0 {
		return RenderedScene{}, sceneProblem(ErrTakeMissing, ScenePrefix+id, "the selected recording is missing usable audio")
	}
	stageDir := "render-stage-" + rand.Text()
	if err := p.metadata.Mkdir(stageDir, 0o700); err != nil {
		return RenderedScene{}, err
	}
	defer p.metadata.RemoveAll(stageDir)
	staged := make(map[string]string)
	prepare := func(name string, value mix.Value, finishedMix bool) (RenderedAudio, error) {
		var rendered RenderedAudio
		stage := filepath.Join(stageDir, name)
		partKey := deliveryKey("scene WAV", key, name)
		// All delivered scene WAVs use the canonical 44-byte PCM16 header.
		size := int64(44) + value.Frames()*media.StereoFrameBytes
		if file, ok := cache.load(ctx, partKey, size, &rendered); ok {
			defer file.Close()
			if p.verifyMedia(renderWAVName(rendered.Digest), rendered.Digest) != nil {
				err := p.stageMedia(stage, func(f *os.File) error {
					_, err := io.CopyN(f, programCheckedReader{file, ctx.Err}, size)
					return err
				})
				if err != nil {
					return RenderedAudio{}, err
				}
				staged[stage] = rendered.Digest
			}
			return rendered, nil
		}
		rendered, err := p.stageSceneValue(ctx, id, stage, value, finishedMix, options)
		if err != nil {
			return RenderedAudio{}, err
		}
		if file, err := p.openStoredMedia(stage); err == nil {
			cache.save(ctx, partKey, file, size, rendered)
			file.Close()
		}
		staged[stage] = rendered.Digest
		return rendered, nil
	}
	if keepStems {
		names := sceneStemNames
		result.Stems = make(map[string]RenderedAudio, len(stems))
		for i, name := range names {
			part := ScenePrefix + id + " " + name
			progress.report(part, 0.85*float64(i)/float64(len(names)), false)
			rendered, err := prepare(name, stems[name], true)
			if err != nil {
				return RenderedScene{}, fmt.Errorf("%s stem: %w", name, err)
			}
			result.Stems[name] = rendered
			progress.report(part, 0.85*float64(i+1)/float64(len(names)), true)
		}
		result.RenderedAudio = result.Stems[media.MasterStem]
	} else {
		result.RenderedAudio, err = prepare(media.MasterStem, audio.Value, finishedMix)
		if err != nil {
			return RenderedScene{}, err
		}
	}
	for stage, digest := range staged {
		if err := p.publishMedia(stage, renderWAVName(digest), digest); err != nil {
			return RenderedScene{}, err
		}
	}
	result.Ref = sceneRenderRef(id, sceneRevision, sourceRecord, result.Digest)
	if keepStems {
		result.Stems[media.MasterStem] = result.RenderedAudio
	}
	err = p.recordSceneRender(&result, id, sceneRevision, sourceRecord)
	return result, err
}

func sceneRenderRef(id, sceneRevision string, inputs scriptMixRecord, digest string) string {
	return RenderPrefix + fingerprint("scene-render", id, sceneRevision, inputs, digest)
}

func (p *Project) stageSceneValue(ctx context.Context, id, stage string, value mix.Value, finishedMix bool, options mix.ReadOptions) (RenderedAudio, error) {
	var result RenderedAudio
	hash := sha256.New()
	reader := scenePCMReader{ctx: ctx, value: value, finishedMix: finishedMix, firstOverload: -1, options: options}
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
	options       mix.ReadOptions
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
		levels, err := mix.ReadMix(r.value, r.at, frames, r.options, func(sample mix.ClippedSample) {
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

func (p *Project) checkPerformance(tx *catalogTx, scene string, options mix.ReadOptions) (*PerformanceCheck, error) {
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
