package project

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

type alignmentWord struct {
	key        string
	group      int // Script cue or transcript segment index.
	first, end int // Byte offsets in the original text.
	span       TranscriptRange
}

func transcriptWords(text string, group int) []alignmentWord {
	var words []alignmentWord
	var key strings.Builder
	first, end := -1, 0
	flush := func() {
		if first >= 0 {
			words = append(words, alignmentWord{key: key.String(), group: group, first: first, end: end})
			key.Reset()
			first = -1
		}
	}
	for i, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r) || first >= 0 && unicode.IsMark(r):
			if first < 0 {
				first = i
			}
			key.WriteRune(foldTranscriptRune(r))
			end = i + utf8.RuneLen(r)
		case r == '\'' || r == '’':
			// A typographic apostrophe has no effect on the word's spelling.
		default:
			flush()
		}
	}
	flush()
	return words
}

func foldTranscriptRune(r rune) rune {
	first := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		first = min(first, next)
	}
	return first
}

type wordPair struct {
	script, heard *alignmentWord
}

// alignWords minimizes ordered word edits and favors exact matches on ties.
// Divide the traceback at the script midpoint using two rows of scores, so a
// long passage does not require a full matrix of script by transcript words.
func alignWords(pairs *[]wordPair, script, heard []alignmentWord, editCost int64) {
	switch {
	case len(script) == 0:
		for i := range heard {
			*pairs = append(*pairs, wordPair{heard: &heard[i]})
		}
	case len(heard) == 0:
		for i := range script {
			*pairs = append(*pairs, wordPair{script: &script[i]})
		}
	case len(script) == 1:
		index := firstMatchingWord(heard, script[0].key)
		alignWords(pairs, nil, heard[:index], editCost)
		*pairs = append(*pairs, wordPair{&script[0], &heard[index]})
		alignWords(pairs, nil, heard[index+1:], editCost)
	case len(heard) == 1:
		index := firstMatchingWord(script, heard[0].key)
		alignWords(pairs, script[:index], nil, editCost)
		*pairs = append(*pairs, wordPair{&script[index], &heard[0]})
		alignWords(pairs, script[index+1:], nil, editCost)
	default:
		middle := len(script) / 2
		cut := alignmentCut(script[:middle], script[middle:], heard, editCost)
		alignWords(pairs, script[:middle], heard[:cut], editCost)
		alignWords(pairs, script[middle:], heard[cut:], editCost)
	}
}

func firstMatchingWord(words []alignmentWord, key string) int {
	for i, word := range words {
		if word.key == key {
			return i
		}
	}
	return 0 // With no exact match, substitute at the earliest position.
}

func alignmentCut(before, after, heard []alignmentWord, editCost int64) int {
	left := alignmentScores(before, heard, editCost, false)
	right := alignmentScores(after, heard, editCost, true)
	best, cut := left[0]+right[len(heard)], 0
	for i := 1; i <= len(heard); i++ {
		score := left[i] + right[len(heard)-i]
		if score < best || score == best && left[i] < left[cut] {
			best, cut = score, i
		}
	}
	return cut
}

func alignmentScores(script, heard []alignmentWord, editCost int64, reverse bool) []int64 {
	row := make([]int64, len(heard)+1)
	for j := range row {
		row[j] = int64(j) * editCost
	}
	for i := range script {
		word := script[i]
		if reverse {
			word = script[len(script)-1-i]
		}
		diagonal := row[0]
		row[0] = int64(i+1) * editCost
		for j := range heard {
			other := heard[j]
			if reverse {
				other = heard[len(heard)-1-j]
			}
			cost := editCost
			if word.key == other.key {
				cost = -1 // One edit costs more than all exact match bonuses combined.
			}
			row[j+1], diagonal = min(diagonal+cost, row[j]+editCost, row[j+1]+editCost), row[j+1]
		}
	}
	return row
}

func (a *Alignment) matchWords(take Take) {
	pairs, script, heard := a.alignedWords()
	a.estimateCueTimes(take, pairs)
	a.recordDifferences(take, pairs, script, heard)
}

func (a Alignment) alignedWords() (pairs []wordPair, script, heard []alignmentWord) {
	for i, match := range a.Matches {
		script = append(script, transcriptWords(match.ScriptText, i)...)
	}
	for i, segment := range a.Segments {
		words := transcriptWords(segment.Text, i)
		for j := range words {
			duration, count := segment.EndMS-segment.StartMS, int64(len(words))
			start, end := int64(j), int64(j+1)
			words[j].span = TranscriptRange{
				segment.StartMS + duration*start/count,
				segment.StartMS + (duration*end+count-1)/count,
			}
		}
		heard = append(heard, words...)
	}
	// A common prefix can be fixed before solving the remaining edit path.
	common := 0
	for common < min(len(script), len(heard)) && script[common].key == heard[common].key {
		pairs = append(pairs, wordPair{&script[common], &heard[common]})
		common++
	}
	alignWords(&pairs, script[common:], heard[common:], int64(min(len(script), len(heard)))+1)
	return pairs, script, heard
}

func (a *Alignment) estimateCueTimes(take Take, pairs []wordPair) {
	segments := make([]map[int]TranscriptRange, len(a.Segments))
	for _, pair := range pairs {
		if pair.script == nil || pair.heard == nil {
			continue
		}
		segment, cue := pair.heard.group, pair.script.group
		span := pair.heard.span
		if segments[segment] == nil {
			segments[segment] = make(map[int]TranscriptRange)
		}
		if earlier, ok := segments[segment][cue]; ok {
			span.StartMS = earlier.StartMS
		}
		segments[segment][cue] = span
	}
	for i, spans := range segments {
		var voice string
		multipleVoices := false
		for cue := range spans {
			speaker := a.Matches[cue].Voice
			if voice != "" && voice != speaker {
				multipleVoices = true
			}
			voice = speaker
		}
		for cue, span := range spans {
			match := &a.Matches[cue]
			if !playableTranscriptRange(take, span) {
				span = TranscriptRange{a.Segments[i].StartMS, a.Segments[i].EndMS}
			}
			match.speechMS += span.EndMS - span.StartMS
			if multipleVoices {
				match.sharedMS += span.EndMS - span.StartMS
			}
			if match.TranscriptRange == nil {
				match.Timing, match.TranscriptRange = TimingEstimated, &span
			} else {
				match.EndMS = span.EndMS
			}
		}
	}
}

func playableTranscriptRange(take Take, span TranscriptRange) bool {
	return media.FrameAtMS(span.StartMS, take.SampleRate) < min(take.Frames, media.FrameAtMS(span.EndMS, take.SampleRate))
}

func (a *Alignment) recordDifferences(take Take, pairs []wordPair, script, heard []alignmentWord) {
	scriptPos, heardPos := 0, 0
	for i := 0; i < len(pairs); i++ {
		pair := pairs[i]
		var difference TranscriptDifference
		var cue int
		span := TranscriptRange{}
		switch {
		case pair.script == nil:
			difference.Kind = "addition"
			segment := a.Segments[pair.heard.group]
			end := pair.heard.end
			span = pair.heard.span
			for i+1 < len(pairs) && pairs[i+1].script == nil && pairs[i+1].heard.group == pair.heard.group {
				i++
				end, span.EndMS = pairs[i].heard.end, pairs[i].heard.span.EndMS
				heardPos++
			}
			difference.TranscriptText = segment.Text[pair.heard.first:end]
			a.UnmatchedText = append(a.UnmatchedText, difference.TranscriptText)
			if len(a.Matches) == 0 {
				heardPos++
				continue
			}
			if len(script) > 0 {
				cue = a.cueForAddition(script, scriptPos, span)
			}
		case pair.heard == nil:
			difference.Kind = "omission"
			cue = pair.script.group
			span = a.omissionWindow(heard, heardPos)
		default:
			cue, span = pair.script.group, pair.heard.span
			if pair.script.key != pair.heard.key {
				difference.Kind = "substitution"
				difference.TranscriptText = a.Segments[pair.heard.group].Text[pair.heard.first:pair.heard.end]
			}
		}
		if pair.script != nil {
			scriptPos++
		}
		if pair.heard != nil {
			heardPos++
		}
		if difference.Kind == "" {
			continue
		}
		match := a.Matches[cue]
		difference.Cue, difference.Voice = match.Cue, match.Voice
		if pair.script != nil {
			difference.ScriptText = match.ScriptText[pair.script.first:pair.script.end]
		}
		difference.Evidence = span
		if span.StartMS == span.EndMS {
			// An omitted word has no spoken duration. Show the nearest
			// measurable interval around the interpolated insertion point.
			difference.Evidence = TranscriptRange{max(0, span.StartMS-1), min(take.DurationMS, span.EndMS+1)}
		}
		// Include nearby audio for context and leave the window adjustable via listen.
		const contextMS = 350
		difference.Window = TranscriptRange{max(0, span.StartMS-contextMS),
			span.EndMS + min(contextMS, take.DurationMS-span.EndMS)}
		if !playableTranscriptRange(take, difference.Window) {
			difference.Window = TranscriptRange{0, min(take.DurationMS, contextMS)}
		}
		a.Differences = append(a.Differences, difference)
	}
}

func (a Alignment) cueForAddition(script []alignmentWord, position int, span TranscriptRange) int {
	before := script[max(0, position-1)].group
	after := script[min(position, len(script)-1)].group
	distance := func(cue int) int64 {
		match := a.Matches[cue]
		if match.TranscriptRange == nil {
			return 1<<63 - 1
		}
		return max(0, match.StartMS-span.EndMS, span.StartMS-match.EndMS)
	}
	if distance(after) < distance(before) {
		return after
	}
	return before
}

func (a Alignment) omissionWindow(heard []alignmentWord, position int) TranscriptRange {
	switch {
	case len(heard) == 0 && len(a.Segments) > 0:
		return TranscriptRange{a.Segments[0].StartMS, a.Segments[0].StartMS}
	case len(heard) == 0:
		return TranscriptRange{}
	case position == 0:
		return TranscriptRange{heard[0].span.StartMS, heard[0].span.StartMS}
	case position == len(heard):
		end := heard[position-1].span.EndMS
		return TranscriptRange{end, end}
	default:
		previous, next := heard[position-1].span.EndMS, heard[position].span.StartMS
		middle := previous + (next-previous)/2
		return TranscriptRange{middle, middle}
	}
}
