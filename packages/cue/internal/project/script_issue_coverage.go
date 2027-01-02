package project

const issueRepairMargin = 250 * mixFramesPerMS

func reportedIssueMixWindow(issue Issue) (ReviewSpan, bool) {
	if issue.ScriptEvidence == nil {
		return ReviewSpan{issue.StartMS * mixFramesPerMS, issue.EndMS * mixFramesPerMS}, true
	}
	if issue.Stage == MixReviewStage {
		return issue.ScriptEvidence.Window, true
	}
	return ReviewSpan{}, false
}

func (c *catalogTx) outsideRepairWindow(issue Issue, op soundChange) ([]ReviewSpan, error) {
	var windows []ReviewSpan
	if reported, ok := reportedIssueMixWindow(issue); ok {
		windows = []ReviewSpan{reported}
	} else {
		targets, err := c.issueSourceIntervals(issue)
		if err != nil {
			return nil, err
		}
		windows, err = issuePositions(op.Before, targets)
		if err != nil {
			return nil, err
		}
	}
	if len(windows) == 0 {
		return op.Spans, nil
	}
	for i := range windows {
		windows[i].StartFrame = max(0, windows[i].StartFrame-issueRepairMargin)
		windows[i].EndFrame += issueRepairMargin
	}
	windows = mergeEditSpans(windows)
	if len(subtractIssueSpans(op.Spans, windows)) == 0 {
		return nil, nil
	}

	// Listening tracks the join itself. Editorial coverage compares the
	// samples on both sides, including the first sample of a shifted tail.
	old, err := op.Before.mapSignals(true, noSignalCuts)
	if err != nil {
		return nil, err
	}
	next, err := op.After.mapSignals(true, noSignalCuts)
	if err != nil {
		return nil, err
	}
	oldFrames, newFrames := op.Before.Frames, op.After.Frames
	outside := subtractIssueSpans(changedSignalFrames(old, next, oldFrames, newFrames), windows)
	if len(outside) == 0 || oldFrames == newFrames {
		return outside, nil
	}

	// A ripple may move the tail by the change in length. Compare both
	// versions on that alignment, limiting it to audio after the repair
	// begins. Added and removed frames still count on their original clocks.
	start := windows[len(windows)-1].StartFrame
	oldKept, newKept := alignedIssueSamples(old, next, oldFrames, newFrames, start)
	oldOutside := intersectIssueSpans(outside, []ReviewSpan{{0, oldFrames}})
	newOutside := intersectIssueSpans(outside, []ReviewSpan{{0, newFrames}})
	return mergeEditSpans(append(subtractIssueSpans(oldOutside, oldKept), subtractIssueSpans(newOutside, newKept)...)), nil
}

func alignedIssueSamples(old, next []editSignalSpan, oldFrames, newFrames, start int64) ([]ReviewSpan, []ReviewSpan) {
	oldStart := start + max(0, oldFrames-newFrames)
	newStart := start + max(0, newFrames-oldFrames)
	length := min(oldFrames, newFrames) - start
	var oldKept, newKept []ReviewSpan
	for at, i, j := int64(0), 0, 0; at < length; {
		a, aEnd, _ := frameSignal(old, &i, oldStart+at, oldFrames, oldFrames)
		b, bEnd, _ := frameSignal(next, &j, newStart+at, newFrames, newFrames)
		end := min(aEnd-oldStart, bEnd-newStart)
		if a.Key == b.Key && a.At == b.At {
			oldKept = append(oldKept, ReviewSpan{oldStart + at, oldStart + end})
			newKept = append(newKept, ReviewSpan{newStart + at, newStart + end})
		}
		at = end
	}
	return mergeEditSpans(oldKept), mergeEditSpans(newKept)
}
