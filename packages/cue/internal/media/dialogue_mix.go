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

// DialogueTimeline keeps the split dialogue and its linear boundary fades
// together. Fades are applied during summation at full precision.
type DialogueTimeline struct {
	audio Audio
	fades []GainEnvelope
	Gaps  []DialogueGapSpan
}

func CompileDialogue(source Audio, leadFrames int64, gaps []DialogueGap, reserve func(int64) error) (DialogueTimeline, error) {
	var timeline DialogueTimeline
	sourceFrames := source.Frames()
	if leadFrames < 0 || leadFrames > MaxStereoWAVFrames-sourceFrames {
		return timeline, &MixProblem{Reason: "lead-in and dialogue must fit within the WAV size limit"}
	}
	var spans []AudioSpan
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
		if (gap.Insert || gap.FadeFrames == 0 && cut > 0 && cut < sourceFrames) && source.boundaryPeak(cut) > quietCutPeak {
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
	if err := reserve(extent * StereoFrameBytes); err != nil {
		return DialogueTimeline{}, err
	}
	timeline.audio = Audio{pcm: make([]byte, extent*StereoFrameBytes), spans: spans}
	for _, span := range spans {
		if span.SourceDigest != "" {
			copy(timeline.audio.pcm[span.ResultStart*StereoFrameBytes:span.ResultEnd*StereoFrameBytes],
				source.pcm[span.SourceStart*StereoFrameBytes:span.SourceEnd*StereoFrameBytes])
		}
	}
	return timeline, nil
}

func (d DialogueTimeline) Frames() int64 { return d.audio.Frames() }

func (d DialogueTimeline) Mix(layers []PositionedTreatment, tailFrames int64, reserve func(int64) error, check func() error) (Audio, MixLevels, error) {
	return mixPlacements(d.audio, layers, d.fades, tailFrames, reserve, check)
}
