package playback

import (
	"encoding/binary"
	"io"
)

const listeningRate = 16000

func WriteWAV(output io.Writer, value Value, options ReadOptions) error {
	if value.media == nil {
		return ErrInvalidRange
	}
	header, err := makeWAVHeader(value.frames, workingRate, 2)
	if err != nil {
		return err
	}
	input, err := value.media.reopen()
	if err != nil {
		return err
	}
	defer input.Close()

	selected, plan := value.plan(0, value.frames)
	if err := reserve(options.BeforeDecode, plan.cost()); err != nil {
		return err
	}
	reader, err := value.render(input, selected, plan)
	if err != nil {
		return named(value.media.source, err)
	}
	return writePCM(output, header, reader, value.frames, 2)
}

func WriteListeningWAV(output io.Writer, value Value, options ReadOptions) (ListeningChannel, error) {
	if value.media == nil {
		return "", ErrInvalidRange
	}
	clock := sampleClock{workingRate, value.frames}
	length, err := clock.lengthAt(listeningRate)
	if err != nil {
		return "", err
	}
	header, err := makeWAVHeader(length, listeningRate, 1)
	if err != nil {
		return "", err
	}
	input, err := value.media.reopen()
	if err != nil {
		return "", err
	}
	defer input.Close()

	selected, plan := value.plan(0, value.frames)
	// Select one channel for the entire clip before emitting any samples.
	// Reserve both passes before the first decode.
	if err := reserve(options.BeforeDecode, 2*plan.cost()); err != nil {
		return "", err
	}
	channel, err := value.listeningChannel(input, selected, plan)
	if err != nil {
		return "", named(value.media.source, err)
	}
	reader, err := value.render(input, selected, plan)
	if err != nil {
		return "", named(value.media.source, err)
	}
	if length > 0 {
		reader = newConverter(reader, clock, listeningRate, frameRange{0, length}, 1, channel)
	}
	if err := writePCM(output, header, reader, length, 1); err != nil {
		return "", err
	}
	return channel, nil
}

func (v Value) listeningChannel(input io.ReaderAt, selected frameRange, plan decodePlan) (ListeningChannel, error) {
	reader, err := v.render(input, selected, plan)
	if err != nil {
		return "", err
	}
	var peaks peakMeter
	var block [blockFrames]Frame
	for left := v.frames; left > 0; {
		count := min(int64(len(block)), left)
		if err := reader.readFrames(block[:count]); err != nil {
			return "", err
		}
		peaks.add(block[:count])
		left -= count
	}
	if peaks.sum <= 1 && max(peaks.left, peaks.right) > 0 {
		if peaks.left >= peaks.right {
			return ListeningLeft, nil
		}
		return ListeningRight, nil
	}
	return ListeningAverage, nil
}

func writePCM(output io.Writer, header [wavHeaderBytes]byte, reader frameReader, frames int64, channels int) error {
	if err := writeBytes(output, header[:]); err != nil {
		return err
	}
	var block [blockFrames]Frame
	var pcm [4 * blockFrames]byte
	width := 2 * channels
	for frames > 0 {
		count := min(int64(len(block)), frames)
		if err := reader.readFrames(block[:count]); err != nil {
			return err
		}
		for i, frame := range block[:count] {
			for ch := range channels {
				binary.LittleEndian.PutUint16(pcm[i*width+2*ch:], uint16(frame[ch]))
			}
		}
		if err := writeBytes(output, pcm[:count*int64(width)]); err != nil {
			return err
		}
		frames -= count
	}
	return nil
}
