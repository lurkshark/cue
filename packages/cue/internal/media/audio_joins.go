package media

import "iter"

// AudioJoin is an overlap or a zero-width cut in the working clock.
type AudioJoin struct {
	Start int64 `json:"start_frame"`
	End   int64 `json:"end_frame"`
}

// Joins returns the retained transitions in the immediate selection's clock.
func (a Audio) Joins() iter.Seq[AudioJoin] {
	return func(yield func(AudioJoin) bool) {
		end := a.origin + a.Frames()
		for _, join := range a.joins {
			start, stop := max(a.origin, join.Start), min(end, join.End)
			if start < stop || start == stop && start > a.origin && start < end {
				if !yield(AudioJoin{start - a.origin, stop - a.origin}) {
					return
				}
			}
		}
	}
}

// WithJoins retains the edit's transitions alongside its source map.
func (a Audio) WithJoins(joins []AudioJoin) Audio {
	a.joins = joins
	return a
}

// JoinContextWindow centers a bounded audition on a join in the output clock.
func JoinContextWindow(frames, joinStart, joinEnd int64) (start, end int64) {
	length := min(frames, mixWindowFrames)
	middle := joinStart + (joinEnd-joinStart)/2
	start = min(max(0, middle-length/2), frames-length)
	return start, start + length
}
