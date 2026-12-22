package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type mixDraft struct {
	digest string
	cuts   []media.MixCut
	tailMS int64
}

func readMixDraft(path string) (mixDraft, error) {
	var draft mixDraft
	body, err := readRegularFile(path)
	if err != nil {
		return draft, sceneProblem(ErrInvalidMixDraft, path, err.Error())
	}
	if !utf8.Valid(body) {
		return draft, sceneProblem(ErrInvalidMixDraft, path, "the draft must be UTF-8")
	}
	var cuts []json.RawMessage
	if err := decodeMixFields(body, map[string]any{
		"audio_sha256": &draft.digest, "cuts": &cuts, "tail_ms": &draft.tailMS,
	}); err != nil {
		return draft, sceneProblem(ErrInvalidMixDraft, path, err.Error())
	}
	if draft.digest == "" || len(cuts) == 0 {
		return draft, sceneProblem(ErrInvalidMixDraft, path, "supply audio_sha256 and a nonempty cuts array")
	}
	for i, raw := range cuts {
		// Read the label separately so errors can identify the cut even when
		// the offending field precedes its name in the input object.
		var label struct{ Name string }
		_ = json.Unmarshal(raw, &label)
		cut := media.MixCut{}
		if err := decodeMixFields(raw, map[string]any{
			"name": &cut.Name, "start_ms": &cut.StartMS, "end_ms": &cut.EndMS,
			"gap_before_ms": &cut.GapBeforeMS, "gain_db": &cut.GainDB, "crossfade_ms": &cut.CrossfadeMS,
		}); err != nil {
			subject := label.Name
			if subject == "" {
				subject = path
			}
			return draft, sceneProblem(ErrInvalidMixDraft, subject, fmt.Sprintf("cut %d: %s", i+1, err))
		}
		draft.cuts = append(draft.cuts, cut)
	}
	return draft, nil
}

func decodeMixFields(body []byte, fields map[string]any) error {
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
		dest, ok := fields[key]
		if !ok {
			return fmt.Errorf("unknown or repeated key %q", key)
		}
		delete(fields, key)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dest) != nil {
			return fmt.Errorf("invalid value for %s", key)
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
