package media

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
		islands := activitySpans(analysis.QuietSpans, s.DurationMS, 150)
		for i, island := range islands {
			// Keep the last island even when a clipped final syllable is brief.
			if island.EndMS-island.StartMS >= minSpeechMS || i == len(islands)-1 {
				spans = append(spans, AnalysisSpan{max(island.StartMS, island.EndMS-endingMS), island.EndMS})
			}
		}
	}
	return spans, nil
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
