package playback

// CutWarnings measures the audio near hard cuts using the caller's decode budget.
func (v Value) CutWarnings(options ReadOptions) ([]CutWarning, error) {
	if !v.valid() {
		return nil, invalidValue("value")
	}
	const searchFrames = workingRate / 100
	const sideFrames = 8
	const quietPeak = 104 // About -50 dBFS.
	var warnings []CutWarning
	joins, err := v.collectJoins(joinScan{options: options, limited: true})
	if err != nil {
		return nil, err
	}
	// Joins are retained while each neighborhood is measured.
	for _, join := range joins {
		if join.Start != join.End {
			continue
		}
		cut := join.Start
		start := max(0, cut-searchFrames-sideFrames)
		end := cut + min(v.frames-cut, searchFrames+sideFrames)
		var frames [2 * (searchFrames + sideFrames)]Frame
		session := newReadSession(options)
		session.extra = int64(cap(joins))*16 + int64(cap(warnings))*32
		err := session.plan(v, frameRange{start, end})
		if err == nil {
			err = session.prepare(1)
		}
		if err == nil {
			err = v.openPreview(session, frameRange{start, end}).readFrames(frames[:end-start])
		}
		session.close()
		if err != nil {
			return nil, err
		}
		peakAt := func(frame int64) int {
			first := max(start, frame-sideFrames) - start
			last := frame + min(end-frame, sideFrames) - start
			var peak int
			for _, sample := range frames[first:last] {
				left, right := int(sample[0]), int(sample[1])
				peak = max(peak, left, -left, right, -right)
			}
			return peak
		}
		peak := peakAt(cut)
		if peak <= quietPeak {
			continue
		}
		warning := CutWarning{Frame: cut}
		for delta := int64(1); delta <= searchFrames && peak > quietPeak; delta++ {
			if delta < cut {
				if candidate := cut - delta; peakAt(candidate) < peak {
					peak = peakAt(candidate)
					warning.SuggestedFrame = &candidate
				}
			}
			if delta < v.frames-cut {
				if candidate := cut + delta; peakAt(candidate) < peak {
					peak = peakAt(candidate)
					warning.SuggestedFrame = &candidate
				}
			}
		}
		warnings = append(warnings, warning)
	}
	return warnings, options.check()
}
