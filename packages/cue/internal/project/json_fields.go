package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func decodeMixFields(body []byte, fields map[string]any) error {
	return visitMixFields(body, func(key string, raw json.RawMessage) error {
		dest, ok := fields[key]
		if !ok {
			return fmt.Errorf("unknown or repeated key %q", key)
		}
		delete(fields, key)
		if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dest) != nil {
			return fmt.Errorf("invalid value for %s", key)
		}
		return nil
	})
}

func visitMixFields(body []byte, visit func(string, json.RawMessage) error) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return fmt.Errorf("expected a JSON object")
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		key := token.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if err := visit(key, raw); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("expected a single JSON object")
	}
	return nil
}

func DecodeAcoustics(body json.RawMessage) (media.Acoustics, error) {
	var acoustics media.Acoustics
	var reflections []json.RawMessage
	err := decodeMixFields(body, map[string]any{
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
		if err := decodeMixFields(raw, map[string]any{
			"delay_ms": &tap.DelayMS, "gain_db": &tap.GainDB, "pan": &tap.Pan, "lowpass_hz": &tap.LowpassHz,
		}); err != nil {
			return acoustics, fmt.Errorf("reflection %d: %w", i+1, err)
		}
		acoustics.Reflections = append(acoustics.Reflections, tap)
	}
	return acoustics, nil
}
