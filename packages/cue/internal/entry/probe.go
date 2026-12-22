package entry

import (
	"errors"
	"io/fs"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func probe(path string) (any, *commandError) {
	result, err := media.Probe(path)
	if err == nil {
		return result, nil
	}
	return nil, audioError(path, err)
}

func audioError(path string, err error) *commandError {
	diagnostic := &commandError{Message: err.Error(), Subject: path}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		diagnostic.Code = "MEDIA_FILE_NOT_FOUND"
		diagnostic.Hint = "Check the file path from your working directory or supply an absolute path."
	case errors.Is(err, media.ErrUnsupported):
		diagnostic.Code = "UNSUPPORTED_AUDIO_FORMAT"
		diagnostic.Hint = "Export the audio as a mono or stereo PCM16 WAV or MP3."
	case errors.Is(err, media.ErrTruncatedPCM):
		diagnostic.Code = "TRUNCATED_PCM"
		diagnostic.Hint = "Copy the complete WAV again or re-export it from the original recording."
	case errors.Is(err, media.ErrPartialFrame):
		diagnostic.Code = "PARTIAL_PCM_FRAME"
		diagnostic.Hint = "Re-export the WAV with complete frames for all channels."
	case errors.Is(err, media.ErrDecode):
		diagnostic.Code = "AUDIO_DECODE_FAILED"
		diagnostic.Hint = "Replace the file with an intact copy or re-encode the original recording as PCM16 WAV or MP3."
	default:
		diagnostic.Code = "MEDIA_READ_FAILED"
		diagnostic.Hint = "Choose a readable, regular audio file and retry."
	}
	return diagnostic
}
