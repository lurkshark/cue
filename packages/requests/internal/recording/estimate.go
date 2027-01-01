package recording

import (
	"math"
	"unicode"

	"github.com/lurkshark/cue/packages/providers"
)

const (
	seedMicrosPerSecond = 2500
	dramaMicrosPerByte  = 10
	maxSeedDurationMS   = math.MaxInt64 * 1000 / seedMicrosPerSecond
)

func seedEstimate(ms int64) *Estimate {
	if ms < 0 || ms > maxSeedDurationMS {
		return nil
	}
	micros := ms/1000*seedMicrosPerSecond + (ms%1000*seedMicrosPerSecond+999)/1000
	return &Estimate{Basis: DurationBasis, DurationMS: ms, Micros: micros}
}

func dramaEstimate(turns []providers.Turn) *Estimate {
	var bytes int64
	for _, turn := range turns {
		if int64(len(turn.Text)) > math.MaxInt64/dramaMicrosPerByte-bytes {
			return nil
		}
		bytes += int64(len(turn.Text))
	}
	return &Estimate{Basis: UTF8BytesBasis, UTF8Bytes: bytes, Micros: bytes * dramaMicrosPerByte}
}

// Count words with the transcript tokenizer's letter, number, mark and
// apostrophe rules. Hyphens separate words and apostrophes do not.
func spokenDuration(text string) int64 {
	var words int64
	inWord := false
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if !inWord {
				words++
				inWord = true
			}
		case r == '\'' || r == '’' || unicode.IsMark(r):
		default:
			inWord = false
		}
	}
	return 500*words + 1000
}
