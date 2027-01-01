package media

import (
	"encoding/binary"
	"fmt"

	"github.com/lurkshark/cue/packages/mix"
)

// IndexedListeningWAV reads the selected MP3 window on mix's working clock.
// All pages share the same resampling origin and output clock. The source
// coordinates continue to use the trimmed native MP3 clock.
func IndexedListeningWAV(value mix.Value, facts mix.Facts, interval ListenInterval, start, end int64, rate, channels int) ([]byte, string, error) {
	nativeRate := facts.SampleRate
	workRate := int64(mix.WorkingRate)
	outputStart := interval.OutputFrame(start, nativeRate, rate)
	outputEnd := interval.OutputFrame(end, nativeRate, rate)
	workLength := interval.OutputFrame(interval.End, nativeRate, mix.WorkingRate)
	// Align to the working frame containing the native origin. Rounding down
	// keeps the rounded-up range length within the indexed recording.
	workOrigin := interval.Start/nativeRate*workRate + interval.Start%nativeRate*workRate/nativeRate
	mixStart := interval.OutputFrame(start, nativeRate, mix.WorkingRate)
	mixEnd := interval.OutputFrame(end, nativeRate, mix.WorkingRate)
	workStart, workEnd := mixStart, mixEnd
	if rate != mix.WorkingRate {
		ratio := workRate / int64(rate)
		padding := resampleContext * ratio
		workStart = max(0, min(workStart, outputStart*ratio)-padding)
		workEnd = min(workLength, max(workEnd, outputEnd*ratio)+padding)
	}
	pcm := make([]mix.Frame, workEnd-workStart)
	if err := value.Read(workOrigin+workStart, pcm, mix.ReadOptions{}); err != nil {
		return nil, "", err
	}
	window := Window{
		audioInfo:   audioInfo{SampleRate: workRate, Channels: facts.Channels, Frames: workLength},
		pcmChannels: 2, pcmStart: workStart, pcm: make([]byte, 4*len(pcm)),
	}
	for index, frame := range pcm {
		binary.LittleEndian.PutUint16(window.pcm[4*index:], uint16(frame[0]))
		binary.LittleEndian.PutUint16(window.pcm[4*index+2:], uint16(frame[1]))
	}
	method := ""
	if channels == 1 {
		method = "mono"
		if facts.Channels == 2 {
			var meter stereoMix
			meter.add(window.pcm[4*(mixStart-workStart) : 4*(mixEnd-workStart)])
			method = meter.method(5)
		}
	}
	wav, err := window.WAVOutputRange(workLength, outputStart, outputEnd, rate, channels, method)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if channels == 2 {
		method = "stereo"
	}
	return wav, method, nil
}
