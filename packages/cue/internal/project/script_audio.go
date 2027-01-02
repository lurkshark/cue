package project

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

var (
	ErrStaleAudio  = errors.New("stored audio source is missing or has changed")
	ErrSilentAudio = errors.New("audio contains no signal")
)

type AudioOrigin struct {
	Kind string `json:"kind"`
	Path string `json:"path,omitempty"`
	Take string `json:"take,omitempty"`
}

type AudioWork struct {
	DecodedFrames    int64 `json:"decoded_frames"`
	ValidationPasses int64 `json:"validation_passes"`
}

type ScriptAudio struct {
	Value          mix.Value
	Recipe         *AudioRecipe
	Facts          mix.Facts
	Source         *mix.Source
	Origin         AudioOrigin
	Playback       PlaybackSource
	PlaybackOffset int64
	Segments       []PlaybackSegment
	ProgramMaster  bool

	PlacementPositions map[string]ReviewSpan
	sceneMix           *scriptMixRecord
	scriptProgram      *ScriptProgram
	deferredValue      func([]ReviewSpan, mix.ReadOptions) (mix.Value, error)
	issueID            string
}

// ValueForRead prepares the given window while preserving the audio's clock.
// A program and audio derived from it may have silent placeholders outside it.
func (a ScriptAudio) ValueForRead(start, end int64, options mix.ReadOptions) (mix.Value, error) {
	if a.deferredValue == nil {
		return a.Value, nil
	}
	if start < 0 || end > a.Value.Frames() || end <= start {
		return mix.Value{}, ErrPlaybackRange
	}
	return a.deferredValue([]ReviewSpan{{start, end}}, options)
}

// Stored names are fully determined by the digest, never by a caller path.
type audioAsset struct {
	Ref        string `json:"ref"`
	Digest     string `json:"digest"`
	Format     string `json:"format"`
	Render     string `json:"render,omitempty"`
	VoiceMedia string `json:"voice_media,omitempty"`
	Invalid    bool   `json:"invalid,omitempty"`
}

func (a audioAsset) name() string {
	switch a.VoiceMedia {
	case ListeningPurpose:
		return (ListeningSample{SourceDigest: a.Digest, format: a.Format}).filename()
	case GenerationPurpose:
		return (GenerationReference{Digest: a.Digest}).filename()
	}
	if strings.HasPrefix(a.Ref, RenderPrefix) {
		if a.Render == "program" {
			return mixWAVName(a.Digest)
		}
		return renderWAVName(a.Digest)
	}
	if strings.HasPrefix(a.Ref, SoundPrefix) {
		return (Sound{Digest: a.Digest}).wavName()
	}
	return recordingMediaName(a.Digest, a.Format)
}

func (a audioAsset) verify(p *Project) error {
	return a.verifyChecked(p, nil)
}

func (a audioAsset) verifyChecked(p *Project, check func() error) error {
	if !validMediaDigest(a.Digest) || (a.Format != "wav" && a.Format != "mp3") {
		return sceneProblem(ErrStaleAudio, a.Ref, "invalid audio identity")
	}
	err := p.verifyMediaChecked(a.name(), a.Digest, check)
	if check != nil {
		if stopped := check(); stopped != nil {
			return stopped
		}
	}
	if a.Invalid {
		if err == nil {
			return sceneProblem(ErrStaleAudio, a.Ref, "the unavailable recording has since been restored")
		}
		return nil
	}
	if err != nil {
		return sceneProblem(ErrStaleAudio, a.Ref, err.Error())
	}
	return nil
}

func verifyAudioAssets(ctx context.Context, p *Project, assets []audioAsset, verified map[string]bool) error {
	for _, asset := range assets {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := asset.readKey()
		if !verified[name] {
			if err := asset.verifyChecked(p, ctx.Err); err != nil {
				return err
			}
			verified[name] = true
		}
	}
	return nil
}

func (p *Project) scriptAudioSource(asset audioAsset, stage string) mix.Source {
	return mix.Source{Name: asset.Ref, Open: func() (mix.SourceReader, int64, error) {
		if stage != "" {
			return p.openScriptAudioFile(stage)
		}
		if !validMediaDigest(asset.Digest) || (asset.Format != "wav" && asset.Format != "mp3") {
			return nil, 0, sceneProblem(ErrStaleAudio, asset.Ref, "invalid audio identity")
		}
		return p.openScriptAudioFile(asset.name())
	}}
}

func (p *Project) openScriptAudioFile(name string) (mix.SourceReader, int64, error) {
	file, err := p.openStoredMedia(name)
	if err != nil {
		return nil, 0, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, err
	}
	return file, info.Size(), nil
}

func (r *ChangeRun) storedAudio(ctx context.Context, asset audioAsset, origin AudioOrigin, base bool) (ScriptAudio, error) {
	stage := ""
	if !base {
		stage = r.audioStages[asset.name()]
	}
	source := r.storage.scriptAudioSource(asset, stage)
	facts, value, err := mix.Open(source, mix.OpenOptions{Context: ctx})
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			return ScriptAudio{}, context.Cause(ctx)
		}
		return ScriptAudio{}, sceneProblem(ErrStaleAudio, asset.Ref, err.Error())
	}
	if facts.Digest != asset.Digest {
		return ScriptAudio{}, sceneProblem(ErrStaleAudio, asset.Ref, "retained bytes do not match their digest")
	}
	if stage == "" {
		r.observeAudio(asset)
	}
	return ScriptAudio{Value: value, Recipe: recipeForSource(asset, facts, value), Facts: facts, Source: &source, Origin: origin}, nil
}

func (r *ChangeRun) observeAudio(asset audioAsset) {
	if r.audioReads == nil {
		r.audioReads = make(map[string]audioAsset)
	}
	r.audioReads[asset.readKey()] = asset
}

func (a audioAsset) readKey() string {
	if a.Invalid {
		return "invalid:" + a.name()
	}
	return a.name()
}

func assetForTake(take Take) audioAsset {
	return audioAsset{Ref: take.Ref, Digest: take.Digest, Format: take.Format}
}

func assetForSound(sound Sound) audioAsset {
	return audioAsset{Ref: sound.Ref, Digest: sound.Digest, Format: "wav"}
}

func (r *ChangeRun) TakeAudio(ctx context.Context, take Take, base bool) (ScriptAudio, error) {
	asset := assetForTake(take)
	audio, err := r.storedAudio(ctx, asset, AudioOrigin{Kind: "take", Take: take.Ref}, base)
	audio.Playback = sourceForTake(take)
	if !base && (take.Revision() == "" || r.audioStages[asset.name()] != "") {
		audio.Playback.Stage = previewPlaybackStage
	}
	return audio, err
}

func (r *ChangeRun) SoundAudio(ctx context.Context, sound Sound, base bool) (ScriptAudio, error) {
	audio, err := r.storedAudio(ctx, assetForSound(sound), AudioOrigin{Kind: "edit"}, base)
	audio.Playback = sourceForSound(sound)
	return audio, err
}

func (r *ChangeRun) RemoveAudioStages() {
	for _, stage := range r.audioStages {
		r.storage.metadata.Remove(stage)
	}
}

func (r *ChangeRun) keepAudioStage(asset audioAsset, stage string) {
	if r.audioStages == nil {
		r.audioStages = make(map[string]string)
	}
	name := asset.name()
	if _, alreadyStaged := r.audioStages[name]; alreadyStaged {
		r.storage.metadata.Remove(stage)
		return
	}
	r.audioStages[name] = stage
}

func (r *ChangeRun) materializeAudio(ctx context.Context, ref string, audio ScriptAudio, original, requireSignal bool, work *AudioWork) (mix.Facts, string, error) {
	if audio.Value.Frames() == 0 {
		return mix.Facts{}, "", sceneProblem(ErrSilentAudio, ref, "supply audio containing a signal")
	}
	stage := "script-audio-stage-" + rand.Text()
	facts := audio.Facts
	beforeDecode := func(frames int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		work.DecodedFrames += frames
		return nil
	}
	work.ValidationPasses++
	err := r.storage.stageMedia(stage, func(file *os.File) error {
		if original && audio.Source != nil {
			input, size, err := audio.Source.Open()
			if err != nil {
				return err
			}
			defer input.Close()
			reader := programCheckedReader{io.NewSectionReader(input, 0, size), ctx.Err}
			if _, err := io.Copy(file, reader); err != nil {
				return err
			}
			source := r.storage.scriptAudioSource(audioAsset{Ref: ref}, stage)
			facts, _, err = mix.Open(source, mix.OpenOptions{Context: ctx, Peaks: true, BeforeDecode: beforeDecode})
			if err != nil {
				return err
			}
			if facts.Digest != audio.Facts.Digest {
				return sceneProblem(ErrStaleAudio, ref, "input bytes changed after opening the recording")
			}
		} else {
			hash := sha256.New()
			output := &measuredWAV{writer: io.MultiWriter(file, hash), ctx: ctx}
			options := mix.ReadOptions{Context: ctx, BeforeDecode: beforeDecode}
			value, err := audio.ValueForRead(0, audio.Value.Frames(), options)
			if err != nil {
				return err
			}
			if err := mix.WriteWAV(output, value, options); err != nil {
				return err
			}
			frames := audio.Value.Frames()
			facts = mix.Facts{Format: "wav", SampleRate: mix.WorkingRate, Channels: 2, Frames: frames,
				DurationMS: media.DurationMS(frames, mix.WorkingRate), Digest: fmt.Sprintf("%x", hash.Sum(nil)),
				Peaks: &mix.Peaks{Channels: output.peaks[:], Mono: output.mono}}
		}
		if requireSignal && slices.Max(facts.Peaks.Channels) == 0 {
			return sceneProblem(ErrSilentAudio, ref, "supply audio containing a signal")
		}
		return file.Chmod(0o600)
	})
	return facts, stage, err
}

// The working WAV writer emits the header once, then whole stereo PCM blocks.
type measuredWAV struct {
	writer      io.Writer
	ctx         context.Context
	wroteHeader bool
	peaks       [2]float64
	mono        float64
}

func (w *measuredWAV) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.wroteHeader {
		for i := 0; i < len(p); i += 4 {
			left := int(int16(binary.LittleEndian.Uint16(p[i:])))
			right := int(int16(binary.LittleEndian.Uint16(p[i+2:])))
			w.peaks[0] = max(w.peaks[0], magnitude(left)/32768)
			w.peaks[1] = max(w.peaks[1], magnitude(right)/32768)
			w.mono = max(w.mono, magnitude(left+right)/65536)
		}
	}
	w.wroteHeader = true
	return w.writer.Write(p)
}

func magnitude(value int) float64 { return float64(max(value, -value)) }

func takeFacts(f mix.Facts) media.ProbeResult {
	result := media.ProbeResult{Format: f.Format, Peak: slices.Max(f.Peaks.Channels), DownmixedPeak: f.Peaks.Mono}
	result.Digest, result.SampleRate, result.Channels, result.Frames, result.DurationMS = f.Digest, f.SampleRate, f.Channels, f.Frames, f.DurationMS
	if f.Trim != nil {
		result.StartTrimFrames = &f.Trim.EncoderDelayFrames
		result.EndTrimFrames = &f.Trim.EncoderPaddingFrames
	}
	return result
}

func (a ScriptAudio) VerificationSource() (string, string) {
	if a.scriptProgram != nil && a.scriptProgram.committed {
		if a.ProgramMaster {
			return programDependency, a.scriptProgram.deliveryFingerprint()
		}
		return programDependency, a.scriptProgram.source().Digest
	}
	if a.sceneMix != nil {
		digest := a.sceneMix.source().Digest
		return "mix-result:" + digest, digest
	}
	if a.Playback.Stage == RawReviewStage || a.Playback.Stage == EditReviewStage {
		return a.Playback.Ref, a.Playback.Digest
	}
	return "uncommitted audio", ""
}
