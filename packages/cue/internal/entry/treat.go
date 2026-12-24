package entry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const treatUsage = "cue treat FILE SETTINGS.json --out NEW.wav"

func treat(args []string) (any, *commandError) {
	if len(args) != 4 || args[0] == "" || args[1] == "" || args[2] != "--out" || args[3] == "" {
		return nil, &commandError{Code: "USAGE", Message: "Treat requires a source, a JSON settings file, and --out.", Hint: treatUsage}
	}
	source, settingsPath, out := args[0], args[1], args[3]
	settings, err := readTreatment(settingsPath)
	if err != nil {
		return nil, treatmentError(settingsPath, err)
	}
	file, err := media.OpenAudio(source)
	if err != nil {
		return nil, audioError(source, err)
	}
	defer file.Close()
	info, err := media.Inspect(file, source)
	if err != nil {
		return nil, audioError(source, err)
	}
	if info.Frames == 0 {
		return nil, audioError(source, fmt.Errorf("%w: the source has no audio frames", media.ErrDecode))
	}
	if media.StereoWAVSize(media.StereoFrames(info.Frames, info.SampleRate)) > math.MaxUint32+8 {
		return nil, treatmentSizeError(source)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, audioError(source, err)
	}
	check := func() error { return nil }
	audio, err := media.ReadWorkingAudio(file, source, info, check)
	if err != nil {
		return nil, audioError(source, err)
	}
	result, err := audio.Treat(settings, func(int64) error { return nil }, check)
	if errors.Is(err, media.ErrWAVTooLarge) {
		return nil, treatmentSizeError(source)
	}
	if err != nil {
		return nil, treatmentError(settingsPath, err)
	}
	if err := project.WriteAudioExport(out, result.WriteWAV); err != nil {
		return nil, exportReelError(out, err)
	}
	return struct {
		Path         string   `json:"path"`
		SourceDigest string   `json:"source_digest"`
		SampleRate   int      `json:"sample_rate"`
		Channels     int      `json:"channels"`
		Frames       int64    `json:"frames"`
		DurationMS   int64    `json:"duration_ms"`
		Clipped      bool     `json:"clipped"`
		NextArgs     []string `json:"next_args"`
	}{
		Path: out, SourceDigest: info.Digest, SampleRate: media.StereoRate, Channels: 2, Frames: result.Frames(),
		DurationMS: media.DurationMS(result.Frames(), media.StereoRate), Clipped: result.HasClipping(),
		NextArgs: []string{"listen", out, "--stereo"},
	}, nil
}

func treatmentError(path string, err error) *commandError {
	return &commandError{Code: "INVALID_TREATMENT", Subject: path, Message: err.Error(),
		Hint: "Use a readable JSON settings file and correct the indicated settings. Run cue help treat for the accepted fields and ranges."}
}

func treatmentSizeError(path string) *commandError {
	return &commandError{Code: "AUDIO_WAV_TOO_LARGE", Subject: path, Message: media.ErrWAVTooLarge.Error(),
		Hint: "Choose a shorter source for treatment to fit in a stereo PCM16 WAV."}
}

func readTreatment(path string) (media.Treatment, error) {
	var settings media.Treatment
	file, err := os.Open(path)
	if err != nil {
		return settings, err
	}
	defer file.Close()
	var acoustics json.RawMessage
	dec := json.NewDecoder(file)
	_, err = decodeObjectFields(dec, map[string]any{
		"fade_in_ms": &settings.FadeInMS, "fade_out_ms": &settings.FadeOutMS,
		"gain_db": &settings.GainDB, "pan": &settings.Pan, "acoustics": &acoustics,
	})
	if err != nil {
		return settings, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return settings, errors.New("settings must contain a single JSON object")
	}
	if acoustics != nil {
		settings.Acoustics, err = project.DecodeAcoustics(acoustics)
	}
	return settings, err
}
