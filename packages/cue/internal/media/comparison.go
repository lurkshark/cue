package media

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
)

var (
	ErrReelRangesRequired    = errors.New("the placement must resolve uniquely on both renders")
	ErrSimilarityUnavailable = errors.New("the dry sample cannot be searched in this audio")
)

type ReelRange struct {
	StartFrame int64 `json:"start_frame"`
	EndFrame   int64 `json:"end_frame"`
}

type ReelPlacement struct {
	ID, DryDigest, Scene string
	SceneStartFrame      int64
	ReelRange
	DirectEndFrame int64
	Treatment      ReelTreatment
}

// ReelLayout is tied to the complete, unmodified render that supplied it.
type ReelLayout struct {
	Chapters   []ReelChapter
	Placements []ReelPlacement
}

type ReelChapter struct {
	Scene string
	ReelRange
}

func (l *ReelLayout) MapScene(frame int64) (string, int64) {
	if l != nil {
		// On a transition, report the incoming chapter's clock.
		i := sort.Search(len(l.Chapters), func(i int) bool { return l.Chapters[i].StartFrame > frame })
		if i > 0 && frame < l.Chapters[i-1].EndFrame {
			c := l.Chapters[i-1]
			return c.Scene, frame - c.StartFrame
		}
	}
	return "", 0
}

func (l *ReelLayout) Placement(id string) (ReelPlacement, bool) {
	var found ReelPlacement
	if l != nil {
		for _, p := range l.Placements {
			if p.ID == id {
				if found.ID != "" {
					return ReelPlacement{}, false
				}
				found = p
			}
		}
	}
	return found, found.ID != ""
}

type ReelOccurrence struct {
	Method string `json:"method"`
	ReelRange
	DirectEndFrame  int64          `json:"direct_end_frame"`
	Scene           string         `json:"scene,omitempty"`
	SceneStartFrame *int64         `json:"scene_start_frame,omitempty"`
	Placement       string         `json:"placement,omitempty"`
	DryDigest       string         `json:"dry_digest,omitempty"`
	Treatment       *ReelTreatment `json:"treatment,omitempty"`
	Score           *float64       `json:"score,omitempty"`
	Uncertain       *bool          `json:"uncertain,omitempty"`
}

func (p ReelPlacement) Occurrence() ReelOccurrence {
	hit := ReelOccurrence{
		Method: "manifest", ReelRange: p.ReelRange, DirectEndFrame: p.DirectEndFrame,
		Scene: p.Scene, Placement: p.ID, DryDigest: p.DryDigest, Treatment: &p.Treatment,
	}
	if hit.Scene != "" {
		hit.SceneStartFrame = &p.SceneStartFrame
	}
	return hit
}

type ReelDiagnostic struct {
	Code string `json:"code"`
	Hint string `json:"hint"`
}

type ReelReport struct {
	Index       []ComparisonIndex `json:"index"`
	Occurrences *[]ReelOccurrence `json:"occurrences,omitempty"`
	Diagnostics []ReelDiagnostic  `json:"diagnostics,omitempty"`
}

type ComparisonIndex struct {
	Label            string `json:"label"`
	SourceDigest     string `json:"source_digest"`
	SourceSampleRate int64  `json:"source_sample_rate"`
	SourceStartFrame int64  `json:"source_start_frame"`
	SourceEndFrame   int64  `json:"source_end_frame"`
	ReelStartFrame   int    `json:"reel_start_frame"`
	ReelEndFrame     int    `json:"reel_end_frame"`
	*PreviewLevels
}

func FindReelOccurrences(layout *ReelLayout, digest string, scan func(excluded func(int64, int64) bool) ([]SoundMatch, error)) (ReelReport, error) {
	hits := make([]ReelOccurrence, 0)
	var covered []ReelRange
	if layout != nil {
		for _, p := range layout.Placements {
			if p.DryDigest != digest {
				continue
			}
			hits = append(hits, p.Occurrence())
			covered = append(covered, p.ReelRange)
		}
	}
	// Merge the known intervals so a long scan can check each candidate
	// against both the direct sound and its reflections in logarithmic time.
	slices.SortFunc(covered, compareReelRanges)
	merged := covered[:0]
	for _, span := range covered {
		if n := len(merged); n > 0 && span.StartFrame <= merged[n-1].EndFrame {
			merged[n-1].EndFrame = max(merged[n-1].EndFrame, span.EndFrame)
		} else {
			merged = append(merged, span)
		}
	}
	matches, err := scan(func(start, end int64) bool {
		i := sort.Search(len(merged), func(i int) bool { return merged[i].EndFrame > start })
		return i < len(merged) && merged[i].StartFrame < end
	})
	report := ReelReport{Occurrences: &hits}
	if errors.Is(err, ErrSimilarityUnavailable) {
		report.Diagnostics = []ReelDiagnostic{{
			Code: "SIMILARITY_UNAVAILABLE",
			Hint: "Use a shorter dry excerpt that fits in the target audio and within the search limit, or supply manual positions.",
		}}
	} else if err != nil {
		return ReelReport{}, err
	}
	for _, match := range matches {
		scene, local := layout.MapScene(match.StartFrame)
		hit := ReelOccurrence{
			Method: "similarity", ReelRange: ReelRange{match.StartFrame, match.EndFrame}, DirectEndFrame: match.EndFrame,
			Scene: scene, Score: &match.Score, Uncertain: &match.Uncertain,
		}
		if scene != "" {
			hit.SceneStartFrame = &local
		}
		hits = append(hits, hit)
	}
	slices.SortStableFunc(hits, func(a, b ReelOccurrence) int {
		return compareReelRanges(a.ReelRange, b.ReelRange)
	})
	return report, nil
}

func compareReelRanges(a, b ReelRange) int {
	switch {
	case a.StartFrame < b.StartFrame:
		return -1
	case a.StartFrame > b.StartFrame:
		return 1
	default:
		return 0
	}
}

func (h ReelOccurrence) Label(rate int64) string {
	where := fmt.Sprintf("at %d ms", FloorMS(h.StartFrame, rate))
	if h.Scene != "" {
		where += " in " + h.Scene
	}
	if h.Method == "manifest" {
		return h.Placement + " (manifest) " + where
	}
	if h.Uncertain != nil && *h.Uncertain {
		return "Approximate waveform match (uncertain) " + where
	}
	return "Approximate waveform match " + where
}

func (r ReelRange) Context(beforeMS, afterMS, frames, rate int64) ReelRange {
	return ReelRange{
		max(0, r.StartFrame-FrameAtMS(beforeMS, rate)),
		r.EndFrame + min(frames-r.EndFrame, FrameAtMS(afterMS, rate)),
	}
}

type Comparison struct {
	Reel
	ReelReport
}

func NewComparison(report ReelReport) Comparison {
	report.Index = []ComparisonIndex{}
	return Comparison{Reel{Rate: StereoRate, Channels: 2}, report}
}

func (c *Comparison) AppendWindow(w Window, span ReelRange, label string, matchLevel bool, check func() error) error {
	frames := span.EndFrame - span.StartFrame
	if frames <= 0 {
		return ErrAnalysisRange
	}
	length := StereoFrames(frames, w.SampleRate)
	if len(c.clips) != 0 {
		length += ReelGapMS * StereoRate / 1000
	}
	if length > MaxStereoWAVFrames-int64(c.Frames) {
		return ErrWAVTooLarge
	}
	if label == "" {
		label = "Excerpt " + strconv.Itoa(len(c.Index)+1)
	}
	c.Reel.Append(w, frames)
	clip := &c.clips[len(c.clips)-1]
	entry := ComparisonIndex{
		Label: label, SourceDigest: w.Digest, SourceSampleRate: w.SampleRate,
		SourceStartFrame: span.StartFrame, SourceEndFrame: span.EndFrame,
		ReelStartFrame: clip.start, ReelEndFrame: clip.end,
	}
	if matchLevel {
		peak, err := c.clipPeak(*clip, check)
		if err != nil {
			return err
		}
		clip.gain, entry.PreviewLevels = matchedGain(peak)
	}
	c.Index = append(c.Index, entry)
	return nil
}

func (c *Comparison) AppendAudio(a Audio, label string, matchLevel bool, check func() error) error {
	w := a.reelWindow()
	return c.AppendWindow(w, ReelRange{a.origin, a.origin + a.Frames()}, label, matchLevel, check)
}

func (a Audio) reelWindow() Window {
	return Window{
		audioInfo: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: a.Frames(), Digest: a.source.Digest},
		pcm:       a.pcm, pcmChannels: 2,
	}
}

func (c *Comparison) AppendAudioRange(a Audio, span ReelRange, digest, label string, matchLevel bool, check func() error) error {
	part, err := a.Clip(span.StartFrame, span.EndFrame)
	if err != nil {
		return err
	}
	w := part.reelWindow()
	w.Digest = digest
	return c.AppendWindow(w, span, label, matchLevel, check)
}

func (c Comparison) Audio(reserve func(int64) error, check func() error) (Audio, error) {
	size := int64(c.Frames) * StereoFrameBytes
	if err := reserve(size); err != nil {
		return Audio{}, err
	}
	a := Audio{pcm: make([]byte, 0, size), stage: "preview", reelReport: &c.ReelReport,
		source: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: int64(c.Frames)}}
	const block = 16384
	for start := 0; start < c.Frames; start += block {
		if err := check(); err != nil {
			return Audio{}, err
		}
		var err error
		a.pcm, err = c.Reel.appendPCM(a.pcm, start, min(start+block, c.Frames))
		if err != nil {
			return Audio{}, err
		}
	}
	digest, err := a.WAVDigest(check)
	a.source.Digest = digest
	return a, err
}
