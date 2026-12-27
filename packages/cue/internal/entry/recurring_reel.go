package entry

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	sampleReelUsage = "cue reel FILE SAMPLE [--program MANIFEST] [--before-ms N] [--after-ms N] [--match-level] [--out NEW_DIR]"
	manualReelUsage = "cue reel FILE --at MS [--at MS ...] --duration-ms N [--match-level] [--out NEW_DIR]"
)

type recurringReelRequest struct {
	target, sample, manifest, out string
	starts                        []int64
	duration, before, after       int64
	matchLevel                    bool
}

func parseRecurringReel(args []string) (recurringReelRequest, *commandError) {
	var req recurringReelRequest
	usage := &commandError{Code: "USAGE", Message: "Supply a sample or manual positions with a positive duration.", Hint: "Run cue help reel for both argument forms."}
	if len(args) < 2 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return req, usage
	}
	req.target, args = args[0], args[1:]
	if !strings.HasPrefix(args[0], "--") {
		if args[0] == "" {
			return req, usage
		}
		req.sample, args = args[0], args[1:]
	}
	seen := make(map[string]bool)
	for len(args) != 0 {
		flag := args[0]
		args = args[1:]
		if seen[flag] && flag != "--at" {
			return req, usage
		}
		seen[flag] = true
		if flag == "--match-level" {
			req.matchLevel = true
			continue
		}
		if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
			return req, usage
		}
		value := args[0]
		args = args[1:]
		switch flag {
		case "--program":
			req.manifest = value
		case "--out":
			req.out = value
		case "--at", "--duration-ms", "--before-ms", "--after-ms":
			ms, err := strconv.ParseInt(value, 10, 64)
			if err != nil || ms < 0 {
				return req, usage
			}
			switch flag {
			case "--at":
				req.starts = append(req.starts, ms)
			case "--duration-ms":
				req.duration = ms
			case "--before-ms":
				req.before = ms
			case "--after-ms":
				req.after = ms
			}
		default:
			return req, usage
		}
	}
	if req.sample == "" {
		if len(req.starts) == 0 || req.duration == 0 || seen["--program"] || seen["--before-ms"] || seen["--after-ms"] {
			return req, usage
		}
	} else if seen["--at"] || seen["--duration-ms"] {
		return req, usage
	}
	return req, nil
}

type recurringReelResult struct {
	media.ReelReport
	SampleRate     int      `json:"sample_rate"`
	Channels       int      `json:"channels"`
	ReelStartFrame int      `json:"reel_start_frame"`
	ReelEndFrame   int      `json:"reel_end_frame"`
	Path           string   `json:"path,omitempty"`
	AudioURL       string   `json:"audio_url,omitempty"`
	Guidance       string   `json:"guidance"`
	NextArgs       []string `json:"next_args,omitempty"`
}

func (handles audioHandles) recurringReel(args []string) (any, *commandError) {
	req, diag := parseRecurringReel(args)
	if diag != nil {
		return nil, diag
	}
	file, err := media.OpenAudio(req.target)
	if err != nil {
		return nil, audioError(req.target, err)
	}
	defer file.Close()
	info, err := media.Inspect(file, req.target)
	if err != nil {
		return nil, audioError(req.target, err)
	}
	report, ranges, labels, diag := req.excerpts(file, info)
	if diag != nil {
		return nil, diag
	}
	if req.out != "" {
		if _, err := os.Lstat(req.out); err == nil {
			return nil, occupiedReelDirectory(req.out)
		}
	}
	reel := media.NewComparison(report)
	result := recurringReelResult{SampleRate: reel.Rate, Channels: reel.Channels, Guidance: listenGuidance}
	if len(ranges) == 0 {
		result.ReelReport = reel.ReelReport
		result.Guidance = "No occurrences were found. Try another dry sample or use --at and --duration-ms to compare manual ranges."
		return result, nil
	}
	var frames int64
	for _, span := range ranges {
		length := media.StereoFrames(span.EndFrame-span.StartFrame, info.SampleRate)
		if length > media.MaxStereoWAVFrames-frames {
			return nil, exportReelError(req.out, media.ErrWAVTooLarge)
		}
		frames += length + media.ReelGapMS*media.StereoRate/1000
	}
	frames -= media.ReelGapMS * media.StereoRate / 1000
	if req.out == "" && base64.StdEncoding.EncodedLen(reel.WAVSize(int(frames))) > reelInlineLimit {
		return nil, recurringReelSizeError()
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, audioError(req.target, err)
	}
	windows, err := media.ReadReelWindows(file, req.target, info, ranges)
	if err != nil {
		if req.manifest != "" && errors.Is(err, media.ErrReelSourceChanged) {
			return nil, invalidReelManifest(req.manifest, err)
		}
		return nil, audioError(req.target, err)
	}
	for i, window := range windows {
		if err := reel.AppendWindow(window, ranges[i], labels[i], req.matchLevel, func() error { return nil }); err != nil {
			return nil, exportReelError(req.out, err)
		}
	}
	result.ReelReport, result.ReelEndFrame = reel.ReelReport, reel.Frames
	if req.out != "" {
		result.Path, err = project.WriteReelDirectory(req.out, reel.WriteWAV)
		switch {
		case errors.Is(err, fs.ErrExist):
			return nil, occupiedReelDirectory(req.out)
		case err != nil:
			return nil, exportReelError(req.out, err)
		}
		result.NextArgs = []string{"listen", result.Path, "--stereo"}
		return result, nil
	}
	result.AudioURL = wavDataURL
	if !fitsListenBudget(reelInlineLimit, result, base64.StdEncoding.EncodedLen(reel.WAVSize(reel.Frames))) {
		return nil, recurringReelSizeError()
	}
	wav, err := reel.WAV(0, reel.Frames)
	if err != nil {
		return nil, audioError(req.target, err)
	}
	saved, problem := handles.savePlayback(wav)
	if problem != nil {
		return nil, problem
	}
	result.AudioURL = saved
	return result, nil
}

func (r recurringReelRequest) excerpts(file io.ReadSeeker, info media.ProbeResult) (media.ReelReport, []media.ReelRange, []string, *commandError) {
	if r.sample == "" {
		ranges := make([]media.ReelRange, 0, len(r.starts))
		labels := make([]string, 0, len(r.starts))
		for i, startMS := range r.starts {
			if r.duration > math.MaxInt64-startMS {
				return media.ReelReport{}, nil, nil, invalidBatchRange(r.target, "The manual range exceeds the audio duration.")
			}
			start, end, valid := info.WindowAtMS(startMS, startMS+r.duration)
			if !valid {
				return media.ReelReport{}, nil, nil, invalidBatchRange(r.target, "The manual range is empty or exceeds the audio duration.")
			}
			ranges = append(ranges, media.ReelRange{StartFrame: start, EndFrame: end})
			labels = append(labels, fmt.Sprintf("Excerpt %d at %d ms", i+1, startMS))
		}
		return media.ReelReport{}, ranges, labels, nil
	}
	sampleInfo, err := media.Probe(r.sample)
	if err != nil {
		return media.ReelReport{}, nil, nil, audioError(r.sample, err)
	}
	if sampleInfo.Peak == 0 {
		return media.ReelReport{}, nil, nil, &commandError{Code: "SILENT_AUDIO", Subject: r.sample,
			Message: "The sound sample has no nonzero samples.", Hint: "Choose a sample containing the sound and use cue probe to check its peak."}
	}
	var layout *media.ReelLayout
	if r.manifest != "" {
		verified, err := project.ReadProgramReelLayout(r.manifest, info, sampleInfo)
		if err != nil {
			return media.ReelReport{}, nil, nil, invalidReelManifest(r.manifest, err)
		}
		layout = &verified
	}
	var sampleErr error
	report, err := media.FindReelOccurrences(layout, sampleInfo.Digest, func(excluded func(int64, int64) bool) ([]media.SoundMatch, error) {
		if !media.ReelSampleFits(sampleInfo.Frames, sampleInfo.SampleRate, info.Frames, info.SampleRate) {
			return nil, media.ErrSimilarityUnavailable
		}
		sample, err := media.ReadSoundSample(r.sample)
		if err != nil {
			sampleErr = err
			return nil, err
		}
		if sample.Digest() != sampleInfo.Digest {
			sampleErr = media.ErrReelSourceChanged
			return nil, sampleErr
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		return sample.SearchReel(file, r.target, info, excluded)
	})
	if sampleErr != nil {
		return media.ReelReport{}, nil, nil, audioError(r.sample, sampleErr)
	}
	if err != nil {
		if r.manifest != "" && errors.Is(err, media.ErrReelSourceChanged) {
			return media.ReelReport{}, nil, nil, invalidReelManifest(r.manifest, err)
		}
		return media.ReelReport{}, nil, nil, audioError(r.target, err)
	}
	ranges := make([]media.ReelRange, 0, len(*report.Occurrences))
	labels := make([]string, 0, len(*report.Occurrences))
	for _, hit := range *report.Occurrences {
		ranges = append(ranges, hit.Context(r.before, r.after, info.Frames, info.SampleRate))
		labels = append(labels, hit.Label(info.SampleRate))
	}
	return report, ranges, labels, nil
}

func invalidReelManifest(path string, err error) *commandError {
	return &commandError{Code: "INVALID_REEL_MANIFEST", Subject: path, Message: err.Error(),
		Hint: "Use the manifest from the same cue render program receipt as the exported master, or remove --program to search by waveform alone."}
}

func recurringReelSizeError() *commandError {
	return reelSizeError("Use --out NEW_DIR to save the complete stereo reel, or request narrower windows.")
}

func occupiedReelDirectory(path string) *commandError {
	return &commandError{Code: "AUDIO_OUTPUT_EXISTS", Subject: path,
		Message: "The reel destination already exists.", Hint: "Choose a new directory for --out."}
}
