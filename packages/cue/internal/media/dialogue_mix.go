package media

type DialogueGap struct {
	Name                            string
	SourceFrame, Frames, FadeFrames int64
	Insert                          bool
}

type DialogueGapSpan struct {
	Name        string `json:"name"`
	SourceFrame int64  `json:"source_frame"`
	StartFrame  int64  `json:"start_frame"`
	EndFrame    int64  `json:"end_frame"`
}

type SpeechActivitySpan struct {
	StartFrame int64 `json:"start_frame"`
	EndFrame   int64 `json:"end_frame"`
}

const (
	speechWindow = 20 * (StereoRate / 1000)
	speechBreak  = 500 * (StereoRate / 1000)
	duckAttack   = 120 * (StereoRate / 1000)
	duckRelease  = 400 * (StereoRate / 1000)
)

// DialogueTimeline keeps the split dialogue and its linear boundary fades
// together. Fades are applied during summation at full precision.
type DialogueTimeline struct {
	base  mixBase
	fades []GainEnvelope
	Gaps  []DialogueGapSpan
}

func CompileDialogue(source Audio, leadFrames int64, gaps []DialogueGap, reserve func(int64) error) (DialogueTimeline, error) {
	var timeline DialogueTimeline
	sourceFrames := source.Frames()
	if leadFrames < 0 || leadFrames > MaxStereoWAVFrames-sourceFrames {
		return timeline, &MixProblem{Reason: "lead-in and dialogue must fit within the WAV size limit"}
	}
	if err := reserve(160 * (int64(len(gaps))*2 + 2)); err != nil {
		return timeline, err
	}
	spans := make([]AudioSpan, 0, len(gaps)*2+2)
	var previousCut, fadeIn, position int64
	extent := leadFrames + sourceFrames
	addSilence := func(end int64, name string) {
		if position < end {
			spans = append(spans, AudioSpan{ResultStart: position, ResultEnd: end, Name: name})
		}
		position = end
	}
	addSource := func(cut, fadeOut int64) {
		length := cut - previousCut
		if length == 0 {
			return
		}
		end := position + length
		spans = append(spans, AudioSpan{
			ResultStart: position, ResultEnd: end, SourceStart: previousCut, SourceEnd: cut,
			SourceDigest: source.source.Digest, SourceRef: source.sourceRef,
		})
		if fadeIn > 0 {
			timeline.fades = append(timeline.fades, GainEnvelope{Start: position, End: position + fadeIn, FadeOut: fadeIn})
		}
		if fadeOut > 0 {
			timeline.fades = append(timeline.fades, GainEnvelope{Start: end - fadeOut, End: end, FadeIn: fadeOut})
		}
		position, previousCut = end, cut
	}
	addSilence(leadFrames, "")
	timeline.Gaps = make([]DialogueGapSpan, 0, len(gaps))
	for i, gap := range gaps {
		cut := gap.SourceFrame
		if cut < 0 || cut > sourceFrames || i > 0 && cut <= previousCut {
			return DialogueTimeline{}, &MixProblem{gap.Name, "gap cuts must be in strictly increasing original positions within the dialogue"}
		}
		if gap.Frames < 0 || gap.Frames > MaxStereoWAVFrames-extent {
			return DialogueTimeline{}, &MixProblem{gap.Name, "the gap must fit within the WAV size limit"}
		}
		if (gap.Insert || gap.FadeFrames == 0 && cut > 0 && cut < sourceFrames) && !source.QuietCut(cut) {
			if gap.Insert {
				return DialogueTimeline{}, &MixProblem{gap.Name, "effect inserts require a quiet cut in both dialogue channels"}
			}
			return DialogueTimeline{}, &MixProblem{gap.Name, "choose a quiet cut in both dialogue channels or use a boundary fade"}
		}
		fadeOut := gap.FadeFrames
		if cut == 0 {
			fadeOut = 0
		}
		if gap.FadeFrames < 0 || fadeOut > cut-previousCut-fadeIn ||
			cut < sourceFrames && gap.FadeFrames > sourceFrames-cut {
			return DialogueTimeline{}, &MixProblem{gap.Name, "boundary fades must fit in the adjacent dialogue without overlap"}
		}
		addSource(cut, fadeOut)
		end := position + gap.Frames
		timeline.Gaps = append(timeline.Gaps, DialogueGapSpan{gap.Name, cut, position, end})
		addSilence(end, gap.Name)
		extent += gap.Frames
		fadeIn = gap.FadeFrames
	}
	addSource(sourceFrames, 0)
	timeline.base = mixBase{audio: source, frames: extent, spans: spans}
	return timeline, nil
}

func (d DialogueTimeline) Frames() int64 { return d.base.frames }

// DryAudio includes dialogue boundary fades and gaps on the chapter clock.
func (d DialogueTimeline) DryAudio(reserve func(int64) error, check func() error) (Audio, error) {
	if len(d.fades) == 0 && len(d.base.spans) == 1 && d.Frames() == d.base.audio.Frames() {
		return Audio{pcm: d.base.audio.pcm, spans: d.base.spans}, nil
	}
	dry, _, err := d.Mix(nil, nil, 0, reserve, check)
	return dry, err
}

// ActiveSpeech measures the audible dry dialogue on chapter-aligned windows.
func (d DialogueTimeline) ActiveSpeech(reserve func(int64) error, check func() error) ([]SpeechActivitySpan, error) {
	spans := []SpeechActivitySpan{}
	fades, base := d.fades, d.base
	var pcm [speechWindow * StereoFrameBytes]byte
	const threshold = quietThreshold * pcmFullScale
	for start := int64(0); start < d.Frames(); start += speechWindow {
		if err := check(); err != nil {
			return nil, err
		}
		end := min(start+speechWindow, d.Frames())
		var leftEnergy, rightEnergy float64
		base.copyBlock(pcm[:(end-start)*StereoFrameBytes], start, end)
		for frame := start; frame < end; frame++ {
			offset := (frame - start) * StereoFrameBytes
			gain := envelopeGainAt(frame, &fades)
			left := float64(pcm16(pcm[offset:])) * gain
			right := float64(pcm16(pcm[offset+2:])) * gain
			leftEnergy += left * left
			rightEnergy += right * right
		}
		if max(leftEnergy, rightEnergy) < threshold*threshold*float64(end-start) {
			continue
		}
		if n := len(spans); n > 0 && start-spans[n-1].EndFrame < speechBreak {
			spans[n-1].EndFrame = end
			continue
		}
		if err := reserve(32); err != nil {
			return nil, err
		}
		spans = append(spans, SpeechActivitySpan{start, end})
	}
	return spans, nil
}

type duckingEnvelope struct {
	spans       []SpeechActivitySpan
	previousEnd int64
	target      float64
}

func (d *duckingEnvelope) gainAt(frame int64) float64 {
	for len(d.spans) > 0 && frame >= d.spans[0].EndFrame {
		d.previousEnd, d.spans = d.spans[0].EndFrame, d.spans[1:]
	}
	var amount float64
	if d.previousEnd > 0 && frame < d.previousEnd+duckRelease {
		amount = 1 - float64(frame-d.previousEnd)/duckRelease
	}
	if len(d.spans) != 0 {
		onset := d.spans[0].StartFrame
		if frame >= onset {
			return d.target
		}
		attackStart := max(0, onset-duckAttack)
		if frame > attackStart {
			// When ramps meet in a short break, keep the stronger attenuation.
			amount = max(amount, float64(frame-attackStart)/float64(onset-attackStart))
		}
	}
	return 1 - amount + d.target*amount
}

func (d DialogueTimeline) Mix(layers []PositionedTreatment, speech []SpeechActivitySpan, tailFrames int64, reserve func(int64) error, check func() error) (Audio, MixLevels, error) {
	return mixPlacements(d.base, layers, d.fades, speech, tailFrames, reserve, check)
}
