package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type mixDraft struct {
	digest string
	cuts   []media.MixCut
	tailMS int64
}

func mixDraftBody(path string) ([]byte, error) {
	body, err := readRegularFile(path)
	if err != nil {
		return nil, sceneProblem(ErrInvalidMixDraft, path, err.Error())
	}
	if !utf8.Valid(body) {
		return nil, sceneProblem(ErrInvalidMixDraft, path, "the draft must be UTF-8")
	}
	return body, nil
}

func readMixDraft(path string) (mixDraft, error) {
	var draft mixDraft
	body, err := mixDraftBody(path)
	if err != nil {
		return draft, err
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

type layeredDraft struct {
	dialogueDigest string
	leadMS, tailMS int64
	gaps           []layeredGapDraft
	layers         map[string]layeredSoundDraft
}

type layeredGapDraft struct {
	name                     string
	atMS, durationMS, holdMS *int64
	fadeMS                   int64
	effects                  []string
}

type layeredSoundDraft struct {
	digest                 string
	start                  layeredAnchor
	until                  *layeredAnchor
	offsetMS               int64
	trimStartMS, trimEndMS int64
	crossfadeMS            int64
	duckDB                 float64
	normalizePeak          *float64
	treatment              media.Treatment
}

type layeredAnchor struct {
	anchor, gap, after *string
}

// An editable draft retains the presence and values of authored fields, even
// when they have the same effect as renderer defaults.
type layeredDraftDocument struct {
	Version        int                       `json:"version"`
	DialogueDigest string                    `json:"dialogue_sha256"`
	LeadMS         *int64                    `json:"lead_in_ms,omitempty"`
	TailMS         *int64                    `json:"tail_ms,omitempty"`
	Gaps           []map[string]any          `json:"gaps,omitzero"`
	Layers         map[string]map[string]any `json:"layers,omitzero"`
}

// Call after parsing and validating the draft's JSON fields.
func editLayeredDraft(body []byte) (layeredDraftDocument, error) {
	var document layeredDraftDocument
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	err := decoder.Decode(&document)
	return document, err
}

func (d layeredDraftDocument) prepare(subject string) (json.RawMessage, layeredDraft, error) {
	body, err := json.Marshal(d)
	if err != nil {
		return nil, layeredDraft{}, err
	}
	draft, err := parseLayeredDraft(body, subject)
	return body, draft, err
}

func parseLayeredDraft(body []byte, subject string) (layeredDraft, error) {
	draft := layeredDraft{layers: make(map[string]layeredSoundDraft)}
	var err error
	var version int
	var gaps []json.RawMessage
	var layers json.RawMessage
	if err := decodeMixFields(body, map[string]any{
		"version": &version, "dialogue_sha256": &draft.dialogueDigest,
		"lead_in_ms": &draft.leadMS, "tail_ms": &draft.tailMS, "gaps": &gaps, "layers": &layers,
	}); err != nil {
		return draft, sceneProblem(ErrInvalidMixDraft, subject, err.Error())
	}
	if version != 1 || draft.dialogueDigest == "" {
		return draft, sceneProblem(ErrInvalidMixDraft, subject, "supply version 1 and dialogue_sha256 for the selected performance")
	}
	for i, raw := range gaps {
		var label struct{ Name string }
		_ = json.Unmarshal(raw, &label)
		gapSubject := label.Name
		if strings.TrimSpace(gapSubject) == "" {
			gapSubject = subject
		}
		var gap layeredGapDraft
		if err := decodeMixFields(raw, map[string]any{
			"name": &gap.name, "at_ms": &gap.atMS, "duration_ms": &gap.durationMS,
			"fade_ms": &gap.fadeMS, "effects": &gap.effects, "hold_ms": &gap.holdMS,
		}); err != nil {
			return draft, sceneProblem(ErrInvalidMixDraft, gapSubject, fmt.Sprintf("gap %d: %s", i+1, err))
		}
		if strings.TrimSpace(gap.name) == "" || gap.atMS == nil {
			return draft, sceneProblem(ErrInvalidMixDraft, gapSubject, "supply a nonblank gap name and an original at_ms")
		}
		draft.gaps = append(draft.gaps, gap)
	}
	if layers != nil {
		err = visitMixFields(layers, func(id string, raw json.RawMessage) error {
			if _, duplicate := draft.layers[id]; duplicate {
				return sceneProblem(ErrInvalidMixDraft, id, "each sound cue can be a layer only once")
			}
			layer, err := readLayeredSound(raw)
			if err != nil {
				return sceneProblem(ErrInvalidMixDraft, id, err.Error())
			}
			draft.layers[id] = layer
			return nil
		})
		if err != nil && !errors.Is(err, ErrInvalidMixDraft) {
			err = sceneProblem(ErrInvalidMixDraft, subject, err.Error())
		}
	}
	return draft, err
}

func readLayeredSound(raw json.RawMessage) (layeredSoundDraft, error) {
	var layer layeredSoundDraft
	var acoustics, until json.RawMessage
	err := decodeMixFields(raw, map[string]any{
		"audio_sha256": &layer.digest, "anchor": &layer.start.anchor, "gap": &layer.start.gap, "after": &layer.start.after,
		"offset_ms": &layer.offsetMS, "trim_start_ms": &layer.trimStartMS, "trim_end_ms": &layer.trimEndMS,
		"until": &until, "crossfade_ms": &layer.crossfadeMS, "duck_db": &layer.duckDB,
		"normalize_peak": &layer.normalizePeak,
		"fade_in_ms":     &layer.treatment.FadeInMS, "fade_out_ms": &layer.treatment.FadeOutMS,
		"gain_db": &layer.treatment.GainDB, "pan": &layer.treatment.Pan, "acoustics": &acoustics,
	})
	if err == nil && acoustics != nil {
		layer.treatment.Acoustics, err = DecodeAcoustics(acoustics)
	}
	if err == nil && until != nil {
		layer.until = &layeredAnchor{}
		err = decodeMixFields(until, map[string]any{
			"anchor": &layer.until.anchor, "gap": &layer.until.gap, "after": &layer.until.after,
		})
		if err != nil {
			err = fmt.Errorf("until: %w", err)
		}
	}
	if err == nil && layer.digest == "" {
		err = fmt.Errorf("supply audio_sha256 for the selected recording")
	}
	return layer, err
}

// DecodeAcoustics reads the room-treatment fields shared by treat and layered drafts.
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
