package project

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

const previewPlaybackStage = "preview"
const reelPlaybackStage = "reel"

func FilePlaybackSource(path string, facts mix.Facts) PlaybackSource {
	return PlaybackSource{Ref: path, Path: path, Digest: facts.Digest, Stage: FilePlaybackStage, Frames: facts.Frames, SampleRate: facts.SampleRate}
}

func (a ScriptAudio) playbackSource() PlaybackSource {
	source := a.Playback
	if source.SampleRate == 0 {
		source.SampleRate = mix.WorkingRate
		source.Frames = a.PlaybackOffset + a.Value.Frames()
	}
	if source.Stage == "" {
		source.Stage = previewPlaybackStage
	}
	if source.Digest == "" {
		source.Digest = a.Value.RecipeDigest()
	}
	if source.Ref == "" {
		source.Ref = source.Stage + ":" + source.Digest
	}
	return source
}

func (a ScriptAudio) playbackRange(start, end int64) PlaybackRange {
	return workingPlaybackRange(a.playbackSource(), a.PlaybackOffset+start, a.PlaybackOffset+end)
}

func workingPlaybackRange(source PlaybackSource, start, end int64) PlaybackRange {
	nativeFrame := func(working int64) int64 {
		return min(source.Frames, working/mix.WorkingRate*source.SampleRate+working%mix.WorkingRate*source.SampleRate/mix.WorkingRate)
	}
	return playbackRange(nativeFrame(start), nativeFrame(end), source.SampleRate)
}

func (a ScriptAudio) ClipForPlayback(value mix.Value, start, end int64) ScriptAudio {
	clipped := ScriptAudio{Value: value, Origin: AudioOrigin{Kind: "edit"}, PlaybackOffset: a.PlaybackOffset + start, Playback: a.playbackSource(), sceneMix: a.sceneMix, scriptProgram: a.scriptProgram, issueID: a.issueID, ProgramMaster: a.ProgramMaster}
	if a.deferredValue != nil {
		clipped.deferredValue = func(windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
			shifted := make([]ReviewSpan, len(windows))
			for i, span := range windows {
				shifted[i] = ReviewSpan{span.StartFrame + start, span.EndFrame + start}
			}
			original, err := a.deferredValue(shifted, options)
			if err != nil {
				return mix.Value{}, err
			}
			return original.Clip(start, end)
		}
	}
	clipped.Segments = clipPlaybackSegments(a.Segments, start, end)
	if a.Recipe != nil {
		clipped.Recipe = &AudioRecipe{Operation: "clip", Frames: value.Frames(), Inputs: []*AudioRecipe{a.Recipe},
			Times: map[string]int64{"start_ms": start, "end_ms": end}}
	}
	return clipped
}

func clipPlaybackSegments(segments []PlaybackSegment, start, end int64) []PlaybackSegment {
	var clipped []PlaybackSegment
	for _, segment := range segments {
		clipFrom := max(start, segment.ReelRange.StartFrame)
		clipTo := min(end, segment.ReelRange.EndFrame)
		if clipFrom >= clipTo {
			continue
		}
		original := segment.ReelRange
		segment.Contributors = clipPlaybackSegments(segment.Contributors, clipFrom-original.StartFrame, clipTo-original.StartFrame)
		segment.ReelRange = playbackRange(clipFrom-start, clipTo-start, mix.WorkingRate)
		portion := func(frame int64) int64 {
			reelFrames := original.EndFrame - original.StartFrame
			sourceFrames := segment.SourceRange.EndFrame - segment.SourceRange.StartFrame
			return segment.SourceRange.StartFrame + (frame-original.StartFrame)*sourceFrames/reelFrames
		}
		segment.SourceRange = playbackRange(portion(clipFrom), portion(clipTo), segment.Source.SampleRate)
		clipped = append(clipped, segment)
	}
	return clipped
}

func (a ScriptAudio) EditedForPlayback(value mix.Value) ScriptAudio {
	edited := ScriptAudio{Value: value, Origin: AudioOrigin{Kind: "edit"}}
	if a.Value.Frames() == value.Frames() {
		edited.PlaybackOffset = a.PlaybackOffset
	}
	frames := edited.PlaybackOffset + value.Frames()
	if rate := a.Playback.SampleRate; rate > 0 && a.Value.Frames() == value.Frames() {
		native := a.Playback.Frames
		working := native/rate*mix.WorkingRate + (native%rate*mix.WorkingRate+rate-1)/rate
		frames = max(frames, working)
	}
	edited.Playback = PlaybackSource{Ref: a.Playback.Ref, Path: a.Playback.Path, Scene: a.Playback.Scene, Stage: previewPlaybackStage,
		Frames: frames, SampleRate: mix.WorkingRate}
	return edited
}

func MakePlaybackReel(clips []ScriptAudio, labels []string, gains []*float64) (ScriptAudio, error) {
	if len(clips) == 0 || len(clips) != len(labels) {
		return ScriptAudio{}, ErrPlaybackRange
	}
	const gap = 180 * (mix.WorkingRate / 1000)
	parts := make([]ScriptAudio, 0, len(clips))
	segments := make([]PlaybackSegment, 0, len(clips))
	var cursor int64
	for index, clip := range clips {
		if clip.Value.Frames() <= 0 || strings.TrimSpace(labels[index]) == "" {
			return ScriptAudio{}, ErrPlaybackRange
		}
		part := clip
		var spacing int64
		if index != 0 {
			spacing = gap
		}
		if cursor > math.MaxInt64-spacing-clip.Value.Frames() {
			return ScriptAudio{}, ErrPlaybackRange
		}
		cursor += spacing
		segment := PlaybackSegment{
			Label: labels[index], ReelRange: playbackRange(cursor, cursor+clip.Value.Frames(), mix.WorkingRate),
			Source: clip.playbackSource(), SourceRange: clip.playbackRange(0, clip.Value.Frames()), Contributors: clip.Segments,
		}
		if gains != nil {
			segment.GainDB = gains[index]
			var err error
			part, err = BuildAudio("gain", nil, map[string]float64{"db": *segment.GainDB}, nil, []ScriptAudio{clip})
			if err != nil {
				return ScriptAudio{}, err
			}
		}
		parts = append(parts, part)
		segments = append(segments, segment)
		cursor += clip.Value.Frames()
	}
	audio, err := BuildAudio("concat", map[string]int64{"gap_ms": gap}, nil, nil, parts)
	if err != nil {
		return ScriptAudio{}, err
	}
	audio.Segments = segments
	audio.Playback = PlaybackSource{Stage: reelPlaybackStage, Digest: audio.Value.RecipeDigest(), SampleRate: mix.WorkingRate, Frames: audio.Value.Frames()}
	return audio, nil
}

func snapshotName(wav []byte) string { return "script-" + byteDigest(wav) + ".wav" }

func PrepareScriptPlayback(store PlaybackStore, audio ScriptAudio, label string, options mix.ReadOptions, captureAudio func(string, []byte)) (PlaybackEntry, PreparedPlayback, error) {
	source := audio.playbackSource()
	frames := audio.Value.Frames()
	if frames <= 0 {
		return PlaybackEntry{}, PreparedPlayback{}, ErrPlaybackRange
	}
	var wav bytes.Buffer
	wav.Grow(media.WAVSize(frames, 2))
	value, err := audio.ValueForRead(0, frames, options)
	if err != nil {
		return PlaybackEntry{}, PreparedPlayback{}, err
	}
	if err := mix.WriteWAV(&wav, value, options); err != nil {
		return PlaybackEntry{}, PreparedPlayback{}, err
	}
	snapshot := wav.Bytes()
	from, to, pages, err := framePage(0, frames, mix.WorkingRate, 1, false)
	if err != nil {
		return PlaybackEntry{}, PreparedPlayback{}, err
	}
	if label == "" {
		switch {
		case source.Path != "":
			label = filepath.Base(source.Path)
		case source.Stage == RawReviewStage || source.Stage == SoundStage:
			label = source.Ref
		case source.Stage == reelPlaybackStage:
			label = "Review reel"
		default:
			label = "Preview"
		}
	}
	h := playbackHandle{
		PlaybackEntry: PlaybackEntry{ID: newAudioID(), Label: label, Stage: source.Stage, Source: source,
			Range: audio.playbackRange(from, to), Segments: clipPlaybackSegments(audio.Segments, from, to)},
		WorkingOffset: audio.PlaybackOffset, AllSegments: audio.Segments, Created: store.now, Snapshot: snapshotName(snapshot), PhysicalStart: from, PhysicalEnd: to,
		Conversion: media.ListenInterval{Start: 0, End: frames}, Page: 1, Pages: pages,
	}
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	data, method, err := (*Project)(nil).playbackWAV(ctx, h, snapshot)
	if err != nil {
		return PlaybackEntry{}, PreparedPlayback{}, err
	}
	if err := ctx.Err(); err != nil {
		return PlaybackEntry{}, PreparedPlayback{}, err
	}
	h.URL, err = store.publish(ctx, data)
	if err == nil && captureAudio != nil {
		captureAudio(h.ID, data)
	}
	h.Mix = method
	if pages > 1 {
		h.MoreArgs = playbackPageArgs(h.ID, 2, PlaybackOptions{})
	}
	return h.PlaybackEntry, PreparedPlayback{handle: h, snapshot: snapshot, issue: audio.issueID}, err
}
