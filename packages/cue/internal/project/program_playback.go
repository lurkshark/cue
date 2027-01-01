package project

import (
	"bytes"
	"context"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

func (p *Project) prepareCurrentProgramPage(ctx context.Context, options PlaybackOptions) (Identity, playbackHandle, []byte, error) {
	view, err := p.inspectProgram(ctx)
	if err != nil {
		return Identity{}, playbackHandle{}, nil, err
	}
	defer view.Close()
	program, err := programRun(view.Inspection).Program(true)
	if err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	profile := program.deliveryProfile()
	source := program.source()
	if profile != (MasterProfile{}) {
		source.Stage = previewPlaybackStage
		source.Digest = program.deliveryFingerprint()
	}
	h := playbackHandle{PlaybackEntry: PlaybackEntry{Label: "program", Source: source, Stage: source.Stage}}
	if err := choosePlaybackPage(&h, options, nil); err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	readOptions := mix.ReadOptions{BeforeDecode: func(int64) error { return ctx.Err() }}
	start, end := h.PhysicalStart, h.PhysicalEnd
	first, last := start, end
	if !options.Stereo {
		// Keep filter context on either side of the page and preserve the
		// phase of the conversion that starts at the requested range boundary.
		const ratio = media.StereoRate / media.CompactRate
		const contextFrames = 64 * ratio
		first = max(0, start-h.Conversion.Start-contextFrames)/ratio*ratio + h.Conversion.Start
		last = min(h.Conversion.End, end+contextFrames+ratio)
	}
	windows := []ReviewSpan{{first, last}}
	if profile.LoudnessLUFS != nil {
		windows = []ReviewSpan{{0, program.Frames}}
	}
	value, err := program.programValue(p.openEditSource, windows, readOptions)
	if err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	reader, _, err := deliveryPCM(ctx, value, profile, readOptions)
	if err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	reader.value, err = reader.value.Clip(first, last)
	if err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	var wav bytes.Buffer
	if err := media.WriteStereoWAV(&wav, last-first, reader); err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	if err := reader.ceilingError("program"); err != nil {
		return view.Identity, playbackHandle{}, nil, err
	}
	h.WorkingOffset, h.PhysicalStart, h.PhysicalEnd = first, start-first, end-first
	h.Conversion = media.ListenInterval{Start: 0, End: last - first}
	h.Snapshot = snapshotName(wav.Bytes())
	h.PageSnapshot = true
	return view.Identity, h, wav.Bytes(), nil
}
