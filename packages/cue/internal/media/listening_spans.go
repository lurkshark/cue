package media

const endingBridgeMS = 150

// ListeningSpans reuses the signal analyzer's source clock and detection thresholds.
func (s AnalysisSource) ListeningSpans(mode string) ([]AnalysisSpan, error) {
	analysis, err := s.analyze(0, s.Frames, s.DurationMS, mode == "tones")
	if err != nil {
		return nil, err
	}
	var spans []AnalysisSpan
	switch mode {
	case "tones":
		for _, tone := range analysis.Tones {
			spans = append(spans, tone.AnalysisSpan)
		}
	case "attacks":
		for _, attack := range analysis.AttackCandidates {
			spans = append(spans, AnalysisSpan{attack.TimeMS, min(s.DurationMS, attack.TimeMS+envelopeMS)})
		}
	case "events":
		spans = activitySpans(analysis.QuietSpans, s.DurationMS, 30)
	case "endings":
		const minSpeechMS, endingMS = 80, 450
		islands := activitySpans(analysis.QuietSpans, s.DurationMS, endingBridgeMS)
		for i, island := range islands {
			// Keep the last island even when a clipped final syllable is brief.
			if island.EndMS-island.StartMS >= minSpeechMS || i == len(islands)-1 {
				spans = append(spans, AnalysisSpan{max(island.StartMS, island.EndMS-endingMS), island.EndMS})
			}
		}
	}
	return spans, nil
}

// QuietEnding gives the last audible event's source frame interval when it is
// followed by measurable quiet. A zero end frame means no such event was found.
type QuietEnding struct {
	EventStart int64
	EventEnd   int64
}

type endingMeter struct {
	hop, bridge             int64
	blockFrames, frames     int64
	leftEnergy, rightEnergy int64
	lastEvent               QuietEnding
}

func (m *endingMeter) add(left, right int32) {
	m.leftEnergy += int64(left * left)
	m.rightEnergy += int64(right * right)
	m.blockFrames++
	if m.blockFrames == m.hop {
		m.finishBlock()
	}
}

func (m *endingMeter) finishBlock() {
	const quietEnergy = quietThreshold * quietThreshold * pcmFullScale * pcmFullScale
	if float64(max(m.leftEnergy, m.rightEnergy)) >= quietEnergy*float64(m.blockFrames) {
		if m.lastEvent.EventEnd == 0 || m.frames-m.lastEvent.EventEnd > m.bridge {
			m.lastEvent.EventStart = m.frames
		}
		m.lastEvent.EventEnd = m.frames + m.blockFrames
	}
	m.frames += m.blockFrames
	m.blockFrames, m.leftEnergy, m.rightEnergy = 0, 0, 0
}

func (m *endingMeter) terminalQuiet() QuietEnding {
	if m.blockFrames > 0 {
		m.finishBlock()
	}
	// A partial envelope alone can be a zero crossing in sound cut off at EOF.
	if m.lastEvent.EventEnd == 0 || m.frames-m.lastEvent.EventEnd < m.hop {
		return QuietEnding{EventStart: m.lastEvent.EventStart}
	}
	return m.lastEvent
}

func activitySpans(quiet []AnalysisSpan, duration, bridgeMS int64) []AnalysisSpan {
	var spans []AnalysisSpan
	var start int64
	for _, gap := range quiet {
		if gap.StartMS > 0 && gap.EndMS < duration && gap.EndMS-gap.StartMS <= bridgeMS {
			continue
		}
		if gap.StartMS > start {
			spans = append(spans, AnalysisSpan{start, gap.StartMS})
		}
		start = gap.EndMS
	}
	if start < duration {
		spans = append(spans, AnalysisSpan{start, duration})
	}
	return spans
}
