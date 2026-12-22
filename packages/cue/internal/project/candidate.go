package project

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// Candidate owns the staged state at capture and a single mix for audition.
type Candidate struct {
	work       *WorkingCopy
	label      string
	sceneID    string
	preview    stagedPerformance
	operations json.RawMessage
	impact     ImpactSummary
}

type performanceInput struct {
	Source     Take   `json:"source"`
	PriorRef   string `json:"prior_edit,omitempty"`
	PriorSHA   string `json:"prior_edit_digest,omitempty"`
	PriorState string `json:"prior_edit_state,omitempty"`
}

type performanceOperation struct {
	Digest string `json:"digest"`
	Frames int64  `json:"frames"`
	EditTiming
	performanceInput
}

func (edit stagedPerformance) input() performanceInput {
	input := performanceInput{Source: edit.take}
	if edit.previous != nil {
		input.PriorRef, input.PriorSHA = edit.previous.Ref, edit.previous.Digest
		input.PriorState = fingerprint(edit.previous)
	}
	return input
}

func (w *WorkingCopy) CaptureCandidate(label string, take Take, prior *PerformanceEdit, before, audio media.Audio, issue string, reserve func(int64) error) (*Candidate, error) {
	frozen := w.snapshot()
	edit, err := frozen.stagePerformanceEdit(take, prior, before, audio, issue, reserve)
	if err != nil {
		return nil, err
	}
	sceneID := strings.TrimPrefix(take.Scene, ScenePrefix)
	if _, changed := frozen.edits.performance[sceneID]; !changed {
		if err := edit.identifyPreview(); err != nil {
			return nil, err
		}
	}
	operations, err := frozen.captureOperations()
	if err != nil {
		return nil, err
	}
	if err := reserve(int64(len(operations))); err != nil {
		return nil, err
	}
	impact, err := frozen.Impact()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(impact)
	if err != nil {
		return nil, err
	}
	if err := reserve(int64(len(body))); err != nil {
		return nil, err
	}
	return &Candidate{frozen, label, sceneID, edit, operations, impact}, nil
}

func (c *Candidate) Audio() media.Audio { return c.preview.audio }
func (c *Candidate) Label() string      { return c.label }

type proposalOperations struct {
	Title       string                          `json:"title,omitempty"`
	Bible       *string                         `json:"bible,omitempty"`
	Strategy    string                          `json:"strategy,omitempty"`
	Scenes      map[string]InspectionScene      `json:"scenes,omitempty"`
	Voices      map[string]Voice                `json:"voices,omitempty"`
	Membership  map[string]SceneEvent           `json:"membership,omitempty"`
	NewScenes   []string                        `json:"new_scenes,omitempty"`
	NewVoices   []string                        `json:"new_voices,omitempty"`
	Performance map[string]performanceOperation `json:"performance,omitempty"`
}

func (w *WorkingCopy) captureOperations() (json.RawMessage, error) {
	edits := w.edits
	operations := proposalOperations{
		Bible: edits.bible, Strategy: edits.strategy, Scenes: edits.scenes,
		Voices: edits.voices, Membership: edits.membership, NewScenes: edits.newScenes, NewVoices: edits.newVoices,
		Performance: make(map[string]performanceOperation, len(edits.performance)),
	}
	if w.Title != w.base.Title {
		operations.Title = w.Title
	}
	for id, edit := range edits.performance {
		operations.Performance[id] = performanceOperation{
			Digest: edit.audio.Metadata().Digest, Frames: edit.audio.Frames(),
			EditTiming: edit.timing, performanceInput: edit.input(),
		}
	}
	return json.Marshal(operations)
}

func (c *Candidate) performanceAssets() map[string]stagedPerformance {
	assets := maps.Clone(c.work.edits.performance)
	assets[c.sceneID] = c.preview
	return assets
}

func (c *Candidate) performanceInputs() []performanceInput {
	assets := c.performanceAssets()
	inputs := make([]performanceInput, 0, len(assets))
	for _, id := range slices.Sorted(maps.Keys(assets)) {
		inputs = append(inputs, assets[id].input())
	}
	return inputs
}
