package entry

import (
	"bytes"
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
		settings.Acoustics, err = decodeAcoustics(acoustics)
	}
	return settings, err
}

func decodeAcoustics(body json.RawMessage) (media.Acoustics, error) {
	var acoustics media.Acoustics
	var reflections []json.RawMessage
	_, err := decodeObjectFields(json.NewDecoder(bytes.NewReader(body)), map[string]any{
		"highpass_hz": &acoustics.HighpassHz, "lowpass_hz": &acoustics.LowpassHz, "width": &acoustics.Width,
		"end_pan": &acoustics.EndPan, "reflections": &reflections,
	})
	if err != nil {
		return acoustics, fmt.Errorf("acoustics: %w", err)
	}
	if len(reflections) > media.MaxReflections {
		return acoustics, fmt.Errorf("supply at most %d reflections", media.MaxReflections)
	}
	for i, raw := range reflections {
		var tap media.Reflection
		_, err := decodeObjectFields(json.NewDecoder(bytes.NewReader(raw)), map[string]any{
			"delay_ms": &tap.DelayMS, "gain_db": &tap.GainDB, "pan": &tap.Pan, "lowpass_hz": &tap.LowpassHz,
		})
		if err != nil {
			return acoustics, fmt.Errorf("reflection %d: %w", i+1, err)
		}
		acoustics.Reflections = append(acoustics.Reflections, tap)
	}
	return acoustics, nil
}
