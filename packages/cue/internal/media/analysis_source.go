package media

import (
	"bufio"
	"fmt"
	"io"
	"os"
)

// AnalysisSource describes a seekable original before measuring any samples.
// The caller owns the file and keeps it open for the duration of analysis.
type AnalysisSource struct {
	audioInfo
	file      *os.File
	size      int64
	wavOffset int64 // Zero for MP3, where PCM is produced by the decoder.
}

func InspectAnalysisSource(file *os.File, label string) (AnalysisSource, error) {
	stat, err := file.Stat()
	if err != nil {
		return AnalysisSource{}, err
	}
	source := AnalysisSource{file: file, size: stat.Size()}
	var signature [4]byte
	n, err := file.ReadAt(signature[:], 0)
	if err != nil && err != io.EOF {
		return AnalysisSource{}, err
	}
	switch {
	case string(signature[:n]) == "RIFF":
		source.audioInfo, err = source.inspectWAV()
	case isMP3(signature[:n], label):
		source.audioInfo, err = inspectMP3Frames(source.mp3Input())
	default:
		err = ErrUnsupported
	}
	if err != nil {
		return AnalysisSource{}, err
	}
	source.DurationMS = DurationMS(source.Frames, source.SampleRate)
	return source, nil
}

func (s *AnalysisSource) inspectWAV() (audioInfo, error) {
	input := io.NewSectionReader(s.file, 0, s.size)
	return readWAVChunks(input, func(chunk *io.LimitedReader, _ int64, channels int) (int64, error) {
		s.wavOffset, _ = input.Seek(0, io.SeekCurrent)
		if chunk.N > s.size-s.wavOffset {
			return 0, ErrTruncatedPCM
		}
		frameSize := int64(2 * channels)
		if chunk.N%frameSize != 0 {
			return 0, ErrPartialFrame
		}
		return chunk.N / frameSize, nil
	}, func(size int64) error {
		end, err := input.Seek(size, io.SeekCurrent)
		if end > s.size {
			return io.ErrUnexpectedEOF
		}
		return err
	})
}

func (s AnalysisSource) mp3Input() *bufio.Reader {
	return bufio.NewReader(io.NewSectionReader(s.file, 0, s.size))
}

func inspectMP3Frames(input *bufio.Reader) (audioInfo, error) {
	if err := skipID3v2(input); err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	stream := &mp3Frames{input: input}
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return audioInfo{}, fmt.Errorf("%w: MP3: %v", ErrDecode, err)
	}
	if stream.expectedFrames == 0 {
		return audioInfo{}, fmt.Errorf("%w: MP3 has no audio frames", ErrDecode)
	}
	frames := stream.expectedFrames
	if stream.trim.total() < frames {
		frames -= stream.trim.total()
	}
	return audioInfo{SampleRate: int64(stream.sampleRate), Channels: stream.channels, Frames: frames}, nil
}

func (s AnalysisSource) Analyze(start, end, endMS int64) (SignalAnalysis, error) {
	return s.analyze(start, end, endMS, true)
}

func (s AnalysisSource) Attacks(startMS, endMS int64) ([]AnalysisAttack, error) {
	start, end, valid := s.WindowAtMS(startMS, endMS)
	if !valid {
		return nil, nil
	}
	analysis, err := s.analyze(start, end, endMS, false)
	return analysis.AttackCandidates, err
}

func (s AnalysisSource) analyze(start, end, endMS int64, measureTones bool) (SignalAnalysis, error) {
	analysis := newSignalAnalyzer(s.SampleRate, s.Channels, start, end, endMS)
	if s.wavOffset != 0 {
		frameSize := int64(2 * s.Channels)
		// This section contains just the selected frames. RIFF inspection skipped
		// the data payload and established EOF from chunk sizes and file length.
		pcm := io.NewSectionReader(s.file, s.wavOffset+start*frameSize, (end-start)*frameSize)
		if err := analysis.measure(pcm, s.Channels, measureTones); err != nil {
			return SignalAnalysis{}, wavReadError(err)
		}
	} else {
		// The MP3 bit reservoir and synthesis filters depend on prior frames.
		// Decode through the selected end, discarding the lead-in without buffering it.
		_, err := decodeMP3(s.mp3Input(), func(pcm io.Reader, rate int64, channels, pcmChannels int) (int64, error) {
			if rate != s.SampleRate || channels != s.Channels {
				return 0, fmt.Errorf("MP3 format changed during analysis")
			}
			if _, err := io.CopyN(io.Discard, pcm, start*int64(2*pcmChannels)); err != nil {
				return 0, err
			}
			if err := analysis.measure(pcm, pcmChannels, measureTones); err != nil {
				return 0, err
			}
			return end, nil
		}, end == s.Frames)
		if err != nil {
			return SignalAnalysis{}, err
		}
	}
	return analysis.result, nil
}
