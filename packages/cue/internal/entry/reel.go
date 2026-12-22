package entry

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const reelInlineLimit = 1 << 20

type reelCoordinates struct {
	SourceSampleRate int64 `json:"source_sample_rate"`
	SourceStartFrame int64 `json:"source_start_frame"`
	SourceEndFrame   int64 `json:"source_end_frame"`
}

type reelIndexEntry struct {
	Label          string `json:"label"`
	SourceDigest   string `json:"source_digest"`
	ReelStartFrame int    `json:"reel_start_frame"`
	ReelEndFrame   int    `json:"reel_end_frame"`
	*reelCoordinates
}

func (e reelIndexEntry) portion(reel media.Reel, span media.ReelSlice) reelIndexEntry {
	e.ReelStartFrame, e.ReelEndFrame = span.Start, span.End
	if e.reelCoordinates != nil {
		start, end := reel.SourceOffsets(span)
		e.reelCoordinates = &reelCoordinates{
			SourceSampleRate: e.SourceSampleRate,
			SourceStartFrame: e.SourceStartFrame + start,
			SourceEndFrame:   e.SourceStartFrame + end,
		}
	}
	return e
}

func reelPageArgs(query []string, number int64) []string {
	args := make([]string, 0, len(query)+2)
	return append(append(args, query...), "--page", strconv.FormatInt(number, 10))
}

func invalidReelPage() *commandError {
	return &commandError{Code: "INVALID_REEL_PAGE", Message: "The page must be a positive integer within the comparison.",
		Hint: "Run the original comparison without --page and follow next_args."}
}

func reelSizeError(hint string) *commandError {
	return &commandError{Code: "AUDIO_RESPONSE_TOO_LARGE", Message: "The comparison metadata and audio exceed the 1 MiB inline response limit.", Hint: hint}
}

// Try the largest page first because the final page can omit its continuation.
func reelPageEnd(start, end int, fits func(int) bool) int {
	if end <= start || fits(end) {
		return end
	}
	low, high := start+1, end-1
	for low <= high {
		middle := low + (high-low)/2
		if fits(middle) {
			start, low = middle, middle+1
		} else {
			high = middle - 1
		}
	}
	return start
}

func exportReelError(path string, err error) *commandError {
	switch {
	case errors.Is(err, fs.ErrExist):
		return &commandError{Code: "AUDIO_OUTPUT_EXISTS", Message: err.Error(), Hint: "Choose a fresh WAV path.", Subject: path}
	case errors.Is(err, media.ErrWAVTooLarge):
		return &commandError{Code: "REEL_WAV_TOO_LARGE", Message: err.Error(), Hint: "Split the plan into shorter reels and export each to its own WAV.", Subject: path}
	default:
		return &commandError{Code: "AUDIO_WRITE_FAILED", Message: err.Error(), Hint: "Choose a fresh WAV path in an existing writable directory outside project metadata.", Subject: path}
	}
}

func reelAudioURL(wav []byte) string {
	return wavDataURL + base64.StdEncoding.EncodeToString(wav)
}
