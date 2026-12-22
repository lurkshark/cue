package project

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// The spool uses program frame offsets. Silence stays sparse and processing
// holds only one chapter, one overlap, or one group of intersecting placements.
func (v *Inspection) spoolProgramPCM(plan ProgramPlan, pcm *os.File, options programAudioOptions) (programTimeline, error) {
	timeline, err := v.inspectProgramTimeline(plan, options, func(chapter programScene, report ProgramChapter, audio media.Audio) error {
		reserve := options.reserve
		if reserve == nil {
			reserve = placementScratch(options.check)
		}
		return writeProgramChapter(pcm, report.StartFrame, chapter.overlap, audio, reserve, options.check)
	})
	if err != nil {
		return timeline, err
	}
	if err := pcm.Truncate(timeline.frames * media.StereoFrameBytes); err != nil {
		return timeline, fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	if err := v.overlayProgramPCM(pcm, timeline.placements, options); err != nil {
		return timeline, err
	}
	return timeline, nil
}

func writeProgramChapter(pcm *os.File, start, overlap int64, audio media.Audio, reserve func(int64) error, check func() error) error {
	at := io.NewOffsetWriter(pcm, start*media.StereoFrameBytes)
	if overlap != 0 {
		left, err := readProgramPCM(pcm, start, overlap, reserve, check)
		if err != nil {
			return err
		}
		right, err := audio.Clip(0, overlap)
		if err != nil {
			return err
		}
		joined, err := media.JoinAudio([]media.JoinPart{{Audio: left}, {Audio: right, Overlap: overlap}}, reserve, check)
		if err != nil {
			return err
		}
		if joined.HasClipping() {
			return programOverload()
		}
		if err := writeProgramPCM(at, joined); err != nil {
			return err
		}
		if overlap == audio.Frames() {
			return nil
		}
		audio, err = audio.Clip(overlap, audio.Frames())
		if err != nil {
			return err
		}
	}
	return writeProgramPCM(at, audio)
}

func (v *Inspection) overlayProgramPCM(pcm *os.File, placements []Placement, options programAudioOptions) error {
	if len(placements) == 0 {
		return nil
	}
	if options.reserve != nil {
		if err := options.reserve(int64(len(placements)) * 384); err != nil {
			return err
		}
	}
	order := make([]int, len(placements))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		return cmp.Compare(placements[i].StartFrame, placements[j].StartFrame)
	})
	for len(order) != 0 {
		start, end := placements[order[0]].StartFrame, placements[order[0]].EndFrame
		count := 1
		for count < len(order) && placements[order[count]].StartFrame < end {
			end = max(end, placements[order[count]].EndFrame)
			count++
		}
		group := order[:count]
		order = order[count:]
		// Preserve the plan's summation order even when placements are
		// declared in a different order than their program start times.
		slices.Sort(group)
		local := make([]Placement, 0, len(group))
		for _, i := range group {
			item := placements[i]
			item.StartFrame -= start
			item.DirectEndFrame -= start
			item.EndFrame -= start
			local = append(local, item)
		}
		mixOptions := options
		if mixOptions.reserve == nil {
			mixOptions.reserve = placementScratch(options.check)
		}
		base, err := readProgramPCM(pcm, start, end-start, mixOptions.reserve, options.check)
		if err != nil {
			return err
		}
		mixed, err := v.mixProgramPlacements(base, local, mixOptions)
		if err != nil {
			return err
		}
		if err := writeProgramPCM(io.NewOffsetWriter(pcm, start*media.StereoFrameBytes), mixed); err != nil {
			return err
		}
	}
	return nil
}

func readProgramPCM(pcm *os.File, start, frames int64, reserve func(int64) error, check func() error) (media.Audio, error) {
	return media.ReadStereoPCM(io.NewSectionReader(pcm, start*media.StereoFrameBytes, frames*media.StereoFrameBytes), frames, reserve, check)
}

func writeProgramPCM(w io.Writer, audio media.Audio) error {
	if err := audio.WritePCM(w); err != nil {
		return fmt.Errorf("%w: %w", ErrMixArtifactStore, err)
	}
	return nil
}
