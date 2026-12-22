package project

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// ProgramPlacement augments the existing placement coordinates with the
// treatment applied to the rendered dry selection.
type ProgramPlacement struct {
	PlacementInfo
	Treatment *media.ReelTreatment `json:"treatment,omitempty"`
}

func manifestPlacements(placements []Placement, reserve func(int64) error) ([]ProgramPlacement, error) {
	if err := reserve(int64(len(placements)) * 512); err != nil {
		return nil, err
	}
	result := make([]ProgramPlacement, 0, len(placements))
	for _, p := range placements {
		treatment := p.Treatment.ReelSettings()
		result = append(result, ProgramPlacement{p.PlacementInfo, &treatment})
	}
	return result, nil
}

func (p ProgramPlacement) reelPlacement(offset int64, scene string, local int64) media.ReelPlacement {
	return media.ReelPlacement{
		ID: p.ID, DryDigest: p.DryDigest, Scene: scene, SceneStartFrame: local,
		ReelRange:      media.ReelRange{StartFrame: offset + p.StartFrame, EndFrame: offset + p.EndFrame},
		DirectEndFrame: offset + p.DirectEndFrame, Treatment: *p.Treatment,
	}
}

func PlacementReelLayout(scene string, frames int64, placements []Placement, reserve func(int64) error) (media.ReelLayout, error) {
	items, err := manifestPlacements(placements, reserve)
	if err != nil {
		return media.ReelLayout{}, err
	}
	manifest := ProgramManifest{Chapters: []ProgramChapter{{Scene: ScenePrefix + scene, EndFrame: frames, Placements: items}}}
	return manifest.reelLayout(reserve)
}

func (m ProgramManifest) reelLayout(reserve func(int64) error) (media.ReelLayout, error) {
	count := len(m.Placements)
	for _, chapter := range m.Chapters {
		count += len(chapter.Placements)
	}
	if err := reserve(int64(count)*240 + int64(len(m.Chapters))*48); err != nil {
		return media.ReelLayout{}, err
	}
	layout := media.ReelLayout{
		Chapters:   make([]media.ReelChapter, 0, len(m.Chapters)),
		Placements: make([]media.ReelPlacement, 0, count),
	}
	for _, c := range m.Chapters {
		layout.Chapters = append(layout.Chapters, media.ReelChapter{
			Scene: c.Scene, ReelRange: media.ReelRange{StartFrame: c.StartFrame, EndFrame: c.EndFrame},
		})
		for _, p := range c.Placements {
			layout.Placements = append(layout.Placements, p.reelPlacement(c.StartFrame, c.Scene, p.StartFrame))
		}
	}
	for _, p := range m.Placements {
		scene, local := layout.MapScene(p.StartFrame)
		layout.Placements = append(layout.Placements, p.reelPlacement(0, scene, local))
	}
	return layout, nil
}

func ReadProgramReelLayout(path string, master, sample media.ProbeResult) (media.ReelLayout, error) {
	file, err := media.OpenAudio(path)
	if err != nil {
		return media.ReelLayout{}, err
	}
	defer file.Close()
	const maxManifestBytes = 16 << 20
	in := &io.LimitedReader{R: file, N: maxManifestBytes + 1}
	dec := json.NewDecoder(in)
	var manifest ProgramManifest
	if err := dec.Decode(&manifest); err != nil {
		return media.ReelLayout{}, err
	}
	if _, err := dec.Token(); err != io.EOF || in.N <= 0 {
		return media.ReelLayout{}, errors.New("supply one program manifest within 16 MiB")
	}
	if err := manifest.validateReel(master, sample); err != nil {
		return media.ReelLayout{}, err
	}
	return manifest.reelLayout(func(int64) error { return nil })
}

func (m ProgramManifest) validateReel(master, sample media.ProbeResult) error {
	if m.Digest != master.Digest || m.Format != "wav" || master.Format != m.Format ||
		m.SampleRate != media.StereoRate || int64(m.SampleRate) != master.SampleRate ||
		m.Channels != 2 || m.Channels != master.Channels || m.Frames != master.Frames ||
		m.DurationMS != master.DurationMS {
		return errors.New("the manifest digest, format or frame extent disagrees with the master")
	}
	if len(m.Chapters) == 0 {
		return errors.New("the program manifest has no chapters")
	}
	seen := make(map[string]bool, len(m.Chapters))
	transition := 0
	var prior ProgramChapter
	var priorOverlap int64
	for _, c := range m.Chapters {
		id, scoped := strings.CutPrefix(c.Scene, ScenePrefix)
		if !scoped || !catalogID.MatchString(id) || seen[c.Scene] ||
			c.StartFrame < 0 || c.StartFrame >= c.EndFrame || c.EndFrame > m.Frames {
			return fmt.Errorf("invalid or repeated chapter %q or chapter frames outside the master", c.Scene)
		}
		seen[c.Scene] = true
		var overlap int64
		if prior.EndFrame > c.StartFrame {
			overlap = prior.EndFrame - c.StartFrame
			if transition >= len(m.Transitions) || c.EndFrame < prior.EndFrame ||
				c.StartFrame < prior.StartFrame+priorOverlap ||
				m.Transitions[transition] != (ProgramOverlap{prior.Scene, c.Scene, c.StartFrame, prior.EndFrame}) {
				return fmt.Errorf("invalid chapter overlap into %s", c.Scene)
			}
			transition++
		}
		if err := validateManifestPlacements(c.Placements, c.EndFrame-c.StartFrame, sample); err != nil {
			return err
		}
		prior, priorOverlap = c, overlap
	}
	if transition != len(m.Transitions) {
		return errors.New("the transition list disagrees with the chapter bounds")
	}
	if err := validateManifestPlacements(m.Placements, m.Frames, sample); err != nil {
		return err
	}
	end := prior.EndFrame
	for _, placement := range m.Placements {
		end = max(end, placement.EndFrame)
	}
	if end != m.Frames {
		return errors.New("the chapter and placement bounds do not cover the declared program extent")
	}
	return nil
}

func validateManifestPlacements(placements []ProgramPlacement, frames int64, sample media.ProbeResult) error {
	seen := make(map[string]bool, len(placements))
	for _, p := range placements {
		digest, err := hex.DecodeString(p.DryDigest)
		if !catalogID.MatchString(p.ID) || seen[p.ID] || err != nil || len(digest) != 32 ||
			p.DryDigest != strings.ToLower(p.DryDigest) || p.UnresolvedReason != "" ||
			p.StartFrame < 0 || p.StartFrame >= p.DirectEndFrame ||
			p.DirectEndFrame > p.EndFrame || p.EndFrame > frames ||
			p.SourceStart < 0 || p.SourceEnd <= p.SourceStart || p.SourceEnd-p.SourceStart != p.DirectEndFrame-p.StartFrame {
			return fmt.Errorf("placement %q has inconsistent identity or frame bounds", p.ID)
		}
		if p.DryDigest == sample.Digest && p.SourceEnd > sample.Frames {
			return fmt.Errorf("placement %q references frames beyond the matched dry sample", p.ID)
		}
		if p.Treatment == nil {
			return fmt.Errorf("placement %q is missing its rendered treatment", p.ID)
		}
		extent, err := p.Treatment.Extent(p.DirectEndFrame - p.StartFrame)
		if err != nil || p.EndFrame-p.StartFrame != extent ||
			p.Treatment.GainDB != p.GainDB || p.Treatment.Pan != p.Pan {
			return fmt.Errorf("placement %q has inconsistent treatment or reflection bounds", p.ID)
		}
		seen[p.ID] = true
	}
	return nil
}
