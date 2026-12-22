package project

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

var ErrComparisonRange = errors.New("comparison range is empty or outside the selected take")

type ComparisonLine struct {
	Scene string `json:"scene"`
	Cue   string `json:"cue"`
}

type ComparisonSelector struct {
	ComparisonLine
	StartMS, EndMS int64
}

type ComparisonExcerpt struct {
	ComparisonLine
	Label, Digest, Ref   string
	Window               media.Window
	StartFrame, EndFrame int64
}

type VoiceComparison struct {
	Identity
	Voice      Voice
	Excerpts   []ComparisonExcerpt
	Unresolved []ComparisonLine
}

type performanceExcerpt struct {
	ComparisonSelector
	take Take
}

type comparisonSources struct {
	VoiceComparison
	samples    []ListeningSample
	generation *GenerationReference
	selected   []performanceExcerpt
}

func (p *Project) CompareVoice(id string, selectors []ComparisonSelector) (VoiceComparison, error) {
	sources, err := p.comparisonSources(strings.TrimPrefix(id, VoicePrefix), selectors)
	if err != nil {
		return VoiceComparison{}, err
	}
	for i, sample := range sources.samples {
		window, err := p.listeningExcerpt(sample)
		if err != nil {
			return VoiceComparison{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
		}
		label := fmt.Sprintf("%d. %s", i+1, filepath.Base(sample.SourcePath))
		sources.addReference(window, label, sample.SourceDigest)
	}
	if ref := sources.generation; ref != nil {
		if !validMediaDigest(ref.Digest) || !validMediaDigest(ref.SourceDigest) {
			return VoiceComparison{}, ErrVoiceSampleStore
		}
		window, err := p.referenceExcerpt(ref.filename(), ref.Digest)
		if err != nil {
			return VoiceComparison{}, fmt.Errorf("%w: %w", ErrVoiceSampleStore, err)
		}
		sources.addReference(window, "Generation reference · "+filepath.Base(ref.SourcePath), ref.SourceDigest)
	}
	for _, item := range sources.selected {
		window, err := p.ReadTakeExcerpt(item.take, func(rate int64) (int64, int64) {
			return media.FrameAtMS(item.StartMS, rate), media.FrameAtMS(item.EndMS, rate)
		})
		if err != nil {
			return VoiceComparison{}, &SceneProblem{Subject: item.take.Ref, err: err, detail: "restore the retained original"}
		}
		start, end, valid := window.WindowAtMS(item.StartMS, item.EndMS)
		if !valid {
			return VoiceComparison{}, sceneProblem(ErrComparisonRange, item.Scene+":"+item.Cue, "check the duration of "+item.take.Ref)
		}
		sources.Excerpts = append(sources.Excerpts, ComparisonExcerpt{
			ComparisonLine: item.ComparisonLine, Ref: item.take.Ref, Label: item.Scene + " · " + item.Cue,
			Digest: window.Digest, Window: window, StartFrame: start, EndFrame: end,
		})
	}
	return sources.VoiceComparison, nil
}

func (s *comparisonSources) addReference(window media.Window, label, digest string) {
	frames := min(window.Frames, referenceExcerptMS*window.SampleRate/1000)
	s.Excerpts = append(s.Excerpts, ComparisonExcerpt{Label: label, Digest: digest, Window: window, EndFrame: frames})
}

func (p *Project) comparisonSources(id string, selectors []ComparisonSelector) (comparisonSources, error) {
	var items comparisonSources
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return items, err
	}
	if tx != nil {
		defer tx.close()
	}
	items.Voice, err = tx.requireVoice(id)
	if err != nil {
		return items, err
	}
	items.Identity, err = tx.identity(p.initial)
	if err != nil {
		return items, err
	}
	items.samples, err = tx.listeningSamples(id)
	if err != nil {
		return items, err
	}
	if len(items.samples) == 0 {
		items.generation, err = tx.activeGenerationReference(id)
		if err != nil {
			return items, err
		}
	}

	if len(selectors) == 0 {
		selectors, err = tx.voiceLines(id)
		if err != nil {
			return items, err
		}
	}
	if len(selectors) == 0 {
		return items, nil
	}
	selections, err := tx.rawSelections()
	if err != nil {
		return items, err
	}
	scenes := make(map[string]Scene)
	takes := make(map[string]Take)
	for _, selector := range selectors {
		sceneID := strings.TrimPrefix(selector.Scene, ScenePrefix)
		if !catalogID.MatchString(sceneID) || !catalogID.MatchString(selector.Cue) {
			return items, sceneProblem(ErrSceneID, selector.Scene+":"+selector.Cue, "use valid scene and cue IDs")
		}
		scene, found := scenes[sceneID]
		if !found {
			stored, err := tx.scene(sceneID)
			if err != nil && !errors.Is(err, ErrSceneMissing) {
				return items, err
			}
			scene, err = stored.document()
			if err != nil {
				return items, err
			}
			scenes[sceneID] = scene
		}
		takeID := selections[sceneID][performanceJob]
		if takeID == "" || scene.Draft || scene.Retired || !scene.hasVoiceLine(id, selector.Cue) {
			items.Unresolved = append(items.Unresolved, selector.ComparisonLine)
			continue
		}
		take, found := takes[takeID]
		if !found {
			take, err = tx.take(takeID)
			if err != nil {
				return items, err
			}
			takes[takeID] = take
		}
		// Cue-level confirmation is supplied by verified anchors. Authored timing
		// and general heard reports carry no mapping to a line in this take.
		if selector.EndMS == 0 {
			items.Unresolved = append(items.Unresolved, selector.ComparisonLine)
			continue
		}
		items.selected = append(items.selected, performanceExcerpt{selector, take})
	}
	return items, nil
}

func (s Scene) hasVoiceLine(voice, line string) bool {
	for _, cue := range s.Cues {
		if cue.ID == line {
			return cue.Kind == "dialogue" && cue.Voice == voice
		}
	}
	return false
}

func (c *catalogTx) voiceLines(voice string) ([]ComparisonSelector, error) {
	if !c.hasSceneBook {
		return nil, nil
	}
	rows, err := c.Query(`SELECT id, script FROM current_scenes WHERE NOT retired AND NOT draft ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []ComparisonSelector
	for rows.Next() {
		var id string
		var stored storedScene
		if err := rows.Scan(&id, &stored.script); err != nil {
			return nil, err
		}
		scene, err := stored.document()
		if err != nil {
			return nil, err
		}
		for _, cue := range scene.Cues {
			if cue.Kind == "dialogue" && cue.Voice == voice {
				lines = append(lines, ComparisonSelector{ComparisonLine: ComparisonLine{ScenePrefix + id, cue.ID}})
			}
		}
	}
	return lines, rows.Err()
}
