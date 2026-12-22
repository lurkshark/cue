package entry

import (
	"errors"
	"io"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

func probe(path string) (*wave.Info, *diagnostic) {
	f, problem := openAudio(path)
	if problem != nil {
		return nil, problem
	}
	defer f.Close()
	return inspect(f)
}

func inspect(input io.Reader) (*wave.Info, *diagnostic) {
	info, err := wave.Inspect(input)
	if errors.Is(err, wave.ErrInvalid) {
		return nil, &diagnostic{"INVALID_AUDIO", "Supply an intact mono or stereo signed 16-bit PCM WAV file."}
	}
	if err != nil {
		return nil, &diagnostic{"AUDIO_UNREADABLE", "Check read access to the recording file."}
	}
	return info, nil
}

func openAudio(path string) (*os.File, *diagnostic) {
	// Reject non-files before opening so a pipe cannot block the caller.
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, &diagnostic{"AUDIO_NOT_FOUND", "Check the recording path relative to the current folder."}
	}
	unreadable := &diagnostic{"AUDIO_UNREADABLE", "Choose a readable regular WAV file."}
	if err != nil || !info.Mode().IsRegular() {
		return nil, unreadable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, unreadable
	}
	return f, nil
}
