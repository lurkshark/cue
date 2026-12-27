package project

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

func (p *Project) PrepareReviewAudio(source ReviewSource, span ReviewSpan) (wav []byte, mix string, err error) {
	if !validMediaDigest(source.Digest) || source.SampleRate <= 0 ||
		span.StartFrame < 0 || span.EndFrame <= span.StartFrame || span.EndFrame > source.Frames ||
		span.EndFrame-span.StartFrame > reviewPageSeconds*source.SampleRate {
		return nil, "", ErrReviewPage
	}
	// The version identifies the compact format and conversion settings.
	name := fmt.Sprintf("review-v2-%s-%d-%d-%d", source.Digest, source.SampleRate, span.StartFrame, span.EndFrame)
	if wav, mix := p.readReviewAudio(name); wav != nil {
		if err := p.verifyReviewSource(source); err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrReviewSource, err)
		}
		return wav, mix, nil
	}

	file, err := p.OpenReviewSource(source)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReviewSource, err)
	}
	defer file.Close()
	window, err := media.ReadWindowFrom(file, source.Ref, func(int64) (int64, int64) {
		return span.StartFrame, span.EndFrame
	})
	if err != nil || window.Digest != source.Digest || window.SampleRate != source.SampleRate || window.Frames != source.Frames {
		return nil, "", ErrReviewSource
	}
	frames := span.EndFrame - span.StartFrame
	mix = window.MixMethod(frames)
	wav, err = window.WAV(frames, media.CompactRate, 1, mix)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReviewCache, err)
	}
	if err := p.saveReviewAudio(name, wav, mix); err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrReviewCache, err)
	}
	return wav, mix, nil
}

func (p *Project) readReviewAudio(name string) ([]byte, string) {
	file, err := p.openStoredMedia(name)
	if err != nil {
		return nil, ""
	}
	defer file.Close()
	const maxSize = reviewPageSeconds*media.CompactRate*2 + 128
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(data) <= sha256.Size || len(data) > maxSize {
		return nil, ""
	}
	checksum, payload := data[:sha256.Size], data[sha256.Size:]
	if !bytes.Equal(checksum, reviewAudioChecksum(name, payload)) {
		return nil, ""
	}
	mix, wav, ok := bytes.Cut(payload, []byte("\n"))
	if !ok || len(wav) == 0 {
		return nil, ""
	}
	return wav, string(mix)
}

func (p *Project) saveReviewAudio(name string, wav []byte, mix string) error {
	stage := "review-stage-" + rand.Text()
	payload := append([]byte(mix+"\n"), wav...)
	checksum := reviewAudioChecksum(name, payload)
	if err := p.stageMedia(stage, func(file *os.File) error {
		// A disposable artifact must be replaceable during recovery.
		if err := file.Chmod(0o600); err != nil {
			return err
		}
		if _, err := file.Write(checksum); err != nil {
			return err
		}
		_, err := file.Write(payload)
		return err
	}); err != nil {
		return err
	}
	defer p.metadata.Remove(stage)
	return p.metadata.Rename(stage, name)
}

func reviewAudioChecksum(name string, payload []byte) []byte {
	digest := sha256.New()
	io.WriteString(digest, name)
	digest.Write(payload)
	return digest.Sum(nil)
}
