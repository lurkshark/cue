package playback

import (
	"encoding/binary"
	"io"
)

const listeningRate = 16000

func WriteWAV(output io.Writer, value Value, options ReadOptions) error {
	if !value.valid() {
		return invalidValue("value")
	}
	header, err := makeWAVHeader(value.frames, workingRate, 2)
	if err != nil {
		return err
	}
	selected := frameRange{0, value.frames}
	session, err := value.prepareRead(selected, options, 1)
	if err != nil {
		return err
	}
	defer session.close()
	reader := value.openPreview(session, selected)
	return writePCM(output, header, reader, value.frames, 2, options)
}

func WriteListeningWAV(output io.Writer, value Value, options ReadOptions) (ListeningChannel, error) {
	if !value.valid() {
		return "", invalidValue("value")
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
	selected := frameRange{0, value.frames}
	// Select one channel for the entire clip before emitting any samples.
	// Reserve both passes before the first decode.
	session, err := value.prepareRead(selected, options, 2)
	if err != nil {
		return "", err
	}
	defer session.close()
	first := value.openPreview(session, selected)
	channel, err := listeningChannel(first, value.frames)
	if err != nil {
		return "", err
	}
	var reader frameReader = value.openPreview(session, selected)
	if length > 0 {
		reader = newConverter(reader, clock, listeningRate, frameRange{0, length}, 1, channel, options)
	}
	if err := writePCM(output, header, reader, length, 1, options); err != nil {
		return "", err
	}
	return channel, nil
}

func listeningChannel(reader frameReader, frames int64) (ListeningChannel, error) {
	var peaks peakMeter
	var block [blockFrames]Frame
	for frames > 0 {
		count := min(int64(len(block)), frames)
		if err := reader.readFrames(block[:count]); err != nil {
			return "", err
		}
		peaks.add(block[:count])
		frames -= count
	}
	if peaks.sum <= 1 && max(peaks.left, peaks.right) > 0 {
		if peaks.left >= peaks.right {
			return ListeningLeft, nil
		}
		return ListeningRight, nil
	}
	return ListeningAverage, nil
}

func writePCM(output io.Writer, header [wavHeaderBytes]byte, reader frameReader, frames int64, channels int, options ReadOptions) error {
	if err := options.check(); err != nil {
		return err
	}
	err := writeBytes(output, header[:])
	if canceled := options.check(); canceled != nil {
		return canceled
	}
	if err != nil {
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
		err := writeBytes(output, pcm[:count*int64(width)])
		if canceled := options.check(); canceled != nil {
			return canceled
		}
		if err != nil {
			return err
		}
		frames -= count
	}
	return nil
}
