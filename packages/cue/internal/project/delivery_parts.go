package project

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

type deliveryPart struct {
	ReviewSpan
	scene, key string
}

type deliveryChapterInput struct {
	Pin                 string
	Start, End, In, Out int64
}

func (s ScriptProgramScene) deliveryPartPin() string {
	record := s.Mix
	if !record.Layered && len(record.Dry) == 1 && record.Dry[0].Asset != nil &&
		len(record.Settings.Gaps)+len(record.Settings.Placements)+len(record.Settings.Envelopes) == 0 {
		asset := *record.Dry[0].Asset
		return fingerprint(asset.name(), asset.Digest, record.Frames)
	}
	return fingerprint(record)
}

func (s ScriptProgramScene) hasDeliveryDucking() bool {
	return s.Mix.Layered && slices.ContainsFunc(s.Mix.Settings.Placements, func(item ScenePlacement) bool {
		return item.HasTiming && item.Layer.DuckDB != 0
	})
}

type deliveryProgramAudio struct {
	baseWindows   []ReviewSpan
	speechWindows []ReviewSpan
	speech        map[ReviewSpan][]mix.FrameInterval
	chapters      map[string]mix.Value
}

func (p ScriptProgram) deliveryAudio() deliveryProgramAudio {
	var ducked, suppressed []ReviewSpan
	for _, placement := range p.Placements {
		if placement.HasTiming && placement.DuckDB != 0 {
			ducked = append(ducked, ReviewSpan{placement.StartFrame, placement.EndFrame})
		}
		if span := placement.suppression(p.chapterEnd()); span != nil {
			suppressed = append(suppressed, ReviewSpan{span.Start, span.End})
		}
	}
	return deliveryProgramAudio{
		baseWindows:   subtractIssueSpans([]ReviewSpan{{0, p.Frames}}, mergeEditSpans(suppressed)),
		speechWindows: speechRegions(ducked, p.chapterEnd()),
		speech:        make(map[ReviewSpan][]mix.FrameInterval),
		chapters:      make(map[string]mix.Value),
	}
}

func (d *deliveryProgramAudio) speechFor(p ScriptProgram, open func(audioAsset) (ScriptAudio, error), ducked []ReviewSpan, options mix.ReadOptions) ([]mix.FrameInterval, error) {
	var speech []mix.FrameInterval
	for _, region := range d.speechWindows {
		if len(intersectIssueSpans(ducked, []ReviewSpan{region})) == 0 {
			continue
		}
		found, ok := d.speech[region]
		if !ok {
			dialogue, err := p.programChapters(open, []ReviewSpan{region}, options, true, nil)
			if err != nil {
				return nil, err
			}
			found, err = measureSpeechRegions(dialogue, []ReviewSpan{region}, options)
			if err != nil {
				return nil, err
			}
			d.speech[region] = found
		}
		speech = append(speech, found...)
	}
	return speech, nil
}

func (d *deliveryProgramAudio) duckedChapter(scene ScriptProgramScene, open func(audioAsset) (ScriptAudio, error), options mix.ReadOptions) (mix.Value, error) {
	if value, ok := d.chapters[scene.ID]; ok {
		return value, nil
	}
	local := intersectIssueSpans(d.baseWindows, []ReviewSpan{{scene.StartFrame, scene.EndFrame}})
	for i := range local {
		local[i].StartFrame -= scene.StartFrame
		local[i].EndFrame -= scene.StartFrame
	}
	value, err := scene.Mix.valueForProgram(open, local, options)
	if err == nil {
		d.chapters[scene.ID] = value
	}
	return value, err
}

func (p ScriptProgram) deliveryParts(profile MasterProfile, speechWindows []ReviewSpan) []deliveryPart {
	boundaries := []int64{0, p.Frames}
	pins := make([]string, len(p.Scenes))
	for i, scene := range p.Scenes {
		pins[i] = scene.deliveryPartPin()
		boundaries = append(boundaries, scene.StartFrame, scene.EndFrame)
	}
	var suppressed []ReviewSpan
	for _, placement := range p.Placements {
		boundaries = append(boundaries, placement.StartFrame, placement.EndFrame)
		if span := placement.suppression(p.chapterEnd()); span != nil {
			boundaries = append(boundaries, span.End)
			suppressed = append(suppressed, ReviewSpan{span.Start, span.End})
		}
	}
	slices.Sort(boundaries)
	boundaries = slices.Compact(boundaries)
	parts := make([]deliveryPart, 0, len(boundaries)-1)
	for i, start := range boundaries[:len(boundaries)-1] {
		end := boundaries[i+1]
		var chapters []deliveryChapterInput
		var placements []ProgramPlacementView
		var speechInputs []deliveryChapterInput
		var speechSpans []ReviewSpan
		label := "program gap"
		for j, scene := range p.Scenes {
			if scene.StartFrame < end && scene.EndFrame > start {
				chapters = append(chapters, deliveryChapterInput{pins[j], scene.StartFrame - start,
					scene.EndFrame - start, p.overlap(j), p.overlap(j + 1)})
				label = ScenePrefix + scene.ID
				if scene.hasDeliveryDucking() {
					// Program replacements affect the source windows handed
					// to the scene's speech detector.
					for _, hole := range intersectIssueSpans(suppressed, []ReviewSpan{{scene.StartFrame, scene.EndFrame}}) {
						speechSpans = append(speechSpans, ReviewSpan{hole.StartFrame - start, hole.EndFrame - start})
					}
				}
			}
		}
		for _, placement := range p.Placements {
			effectEnd := placement.EndFrame
			if span := placement.suppression(p.chapterEnd()); span != nil {
				effectEnd = max(effectEnd, span.End)
			}
			if placement.StartFrame >= end || effectEnd <= start {
				continue
			}
			relative := placement
			relative.StartFrame -= start
			relative.EndFrame -= start
			relative.DirectEndFrame -= start
			placements = append(placements, relative)
			if placement.DuckDB != 0 {
				// A neighboring ducked placement can extend the same
				// speech-analysis window. Bind the whole joined window.
				for _, region := range speechWindows {
					if region.StartFrame >= placement.EndFrame || region.EndFrame <= placement.StartFrame {
						continue
					}
					speechSpans = append(speechSpans, ReviewSpan{region.StartFrame - start, region.EndFrame - start})
					for j, scene := range p.Scenes {
						if scene.StartFrame < region.EndFrame && scene.EndFrame > region.StartFrame {
							speechInputs = append(speechInputs, deliveryChapterInput{pins[j], scene.StartFrame - start,
								scene.EndFrame - start, p.overlap(j), p.overlap(j + 1)})
						}
					}
				}
			}
		}
		key := deliveryKey("program PCM", end-start, chapters, placements, speechSpans, speechInputs, profile)
		parts = append(parts, deliveryPart{ReviewSpan{start, end}, label, key})
	}
	return parts
}

type deliveryPartLevels struct {
	Peak, PCMPeak float64
	FirstOverload *int64
}

type deliveryPCMSection struct {
	start, end int64
	source     io.ReaderAt
}

type deliveryPCMParts struct {
	sections []deliveryPCMSection
}

func (p deliveryPCMParts) ReadAt(dst []byte, at int64) (int, error) {
	total := 0
	for len(dst) != 0 {
		i, _ := slices.BinarySearchFunc(p.sections, at, func(s deliveryPCMSection, offset int64) int {
			if s.end <= offset {
				return -1
			}
			if s.start > offset {
				return 1
			}
			return 0
		})
		if i == len(p.sections) || at < p.sections[i].start {
			return total, io.EOF
		}
		s := p.sections[i]
		n, err := s.source.ReadAt(dst[:min(int64(len(dst)), s.end-at)], at-s.start)
		total += n
		if err != nil {
			return total, err
		}
		dst = dst[n:]
		at += int64(n)
	}
	return total, nil
}

type renderedDeliveryPart struct {
	pcm    io.ReaderAt
	levels deliveryPartLevels
}

// The temporary data is unlinked immediately where the filesystem permits it.
// On other systems it is removed when the descriptor is closed.
func temporaryDeliveryPCM() (*os.File, error) {
	f, err := os.CreateTemp("", "cue-delivery-*.pcm")
	if err == nil {
		_ = os.Remove(f.Name())
	}
	return f, err
}

func assembleDelivery(ctx context.Context, program ScriptProgram, open func(audioAsset) (ScriptAudio, error),
	cache *deliveryCache, cold bool, work *ProgramCacheStats, progress DeliveryProgress) (*programSpool, string, error) {
	profile := program.deliveryProfile()
	partProfile := profile
	if profile.LoudnessLUFS != nil {
		// Integrated loudness and limiter state depend on the whole signal.
		// Cache the identical PCM16 signal that mix.Master uses as its input.
		partProfile = MasterProfile{}
	}
	delivery := program.deliveryAudio()
	parts := program.deliveryParts(partProfile, delivery.speechWindows)
	keys := make([]string, 0, len(parts))
	var assembled deliveryPCMParts
	spool := &programSpool{}
	success := false
	defer func() {
		if !success {
			spool.close()
		}
	}()
	var scratch *os.File
	var scratchEnd int64
	memo := make(map[string]renderedDeliveryPart)
	options := mix.ReadOptions{BeforeDecode: func(n int64) error {
		work.DrySourceDecodedFrames += n
		return ctx.Err()
	}}
	var combined programPCMReader
	for _, part := range parts {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		keys = append(keys, part.key)
		progress.report(part.scene, 0.78*float64(part.StartFrame)/float64(program.Frames), false)
		size := (part.EndFrame - part.StartFrame) * media.StereoFrameBytes
		finished, found := memo[part.key]
		reused := found && !cold
		if !found {
			file, cached := cache.load(ctx, part.key, size, &finished.levels)
			if cached {
				spool.deliveryFiles = append(spool.deliveryFiles, file)
				finished.pcm, found, reused = file, true, true
				work.VerifiedBytes += size
			}
		}
		if !found {
			value, err := program.programValueWithDelivery(open, []ReviewSpan{part.ReviewSpan}, options, &delivery)
			if err != nil {
				return nil, "", err
			}
			if scratch == nil {
				var err error
				scratch, err = temporaryDeliveryPCM()
				if err != nil {
					return nil, "", err
				}
				spool.deliveryScratch = append(spool.deliveryScratch, scratch)
			}
			clip, err := value.Clip(part.StartFrame, part.EndFrame)
			if err != nil {
				return nil, "", err
			}
			reader, _, err := deliveryPCM(ctx, clip, partProfile, options)
			if err != nil {
				return nil, "", err
			}
			reader.progress = func(at int64) {
				progress.report(part.scene, 0.78*float64(part.StartFrame+at)/float64(program.Frames), false)
			}
			if _, err := io.Copy(scratch, reader); err != nil {
				return nil, "", err
			}
			finished = renderedDeliveryPart{pcm: io.NewSectionReader(scratch, scratchEnd, size),
				levels: deliveryPartLevels{reader.peak, reader.pcmPeak, reader.firstOverload}}
			scratchEnd += size
			cache.save(ctx, part.key, io.NewSectionReader(finished.pcm, 0, size), size, finished.levels)
		}
		// A cold run only shares bytes it computed from the originals during
		// this invocation, even when several chapters name the same signal.
		memo[part.key] = finished
		startBytes := part.StartFrame * media.StereoFrameBytes
		assembled.sections = append(assembled.sections, deliveryPCMSection{startBytes, startBytes + size, finished.pcm})
		combined.peak = max(combined.peak, finished.levels.Peak)
		combined.pcmPeak = max(combined.pcmPeak, finished.levels.PCMPeak)
		if first := finished.levels.FirstOverload; first != nil && combined.firstOverload == nil {
			combined.firstOverload = new(part.StartFrame + *first)
		}
		work.deliveryRange("", part.ReviewSpan, reused)
		progress.report(part.scene, 0.78*float64(part.EndFrame)/float64(program.Frames), true)
	}
	spool.finished = assembled
	spool.deliveryChapterKeys = make(map[ReviewSpan]string, len(program.Scenes))
	for _, scene := range program.Scenes {
		var chapterKeys []string
		for _, part := range parts {
			if part.StartFrame >= scene.StartFrame && part.EndFrame <= scene.EndFrame {
				chapterKeys = append(chapterKeys, part.key)
			}
		}
		spool.deliveryChapterKeys[ReviewSpan{scene.StartFrame, scene.EndFrame}] = fingerprint(chapterKeys)
	}
	spool.manifest.MasterMeasurements = &MasterMeasurements{MasterProfile: profile}
	cache.save(ctx, programLevelKey(program), nil, 0, deliveryPartLevels{combined.peak, combined.pcmPeak, combined.firstOverload})
	if profile.LoudnessLUFS == nil || combined.firstOverload != nil {

		combined.gainDB, combined.ceilingDB = profile.GainDB, profile.PeakLimitDBFS
		subject := "program"
		if combined.firstOverload != nil && len(program.Placements) == 0 && len(program.deliveryManifest("").Transitions) == 0 {
			if scene := program.sceneAt(*combined.firstOverload); scene.ID != "" {
				subject = ScenePrefix + scene.ID
			}
		}
		if err := combined.ceilingError(subject); err != nil {
			return nil, "", err
		}
		spool.manifest.MasterMeasurements.PrePeak = combined.prePeak()
	}
	spool.manifest.Peak, spool.manifest.MasterMeasurements.PostPeak = combined.pcmPeak, combined.pcmPeak
	success = true
	return spool, deliveryKey("master", keys, profile), nil
}

func (s *programSpool) finishDeliveryLoudness(ctx context.Context, profile MasterProfile) error {
	// A synthetic WAV wraps the verified, already quantized PCM. It preserves
	// mix.Master's existing gain search, quantization and limiter behavior.
	header, err := media.StereoWAVHeader(s.manifest.Frames)
	if err != nil {
		return err
	}
	headerSize := int64(len(header))
	length := s.manifest.Frames * media.StereoFrameBytes
	input := deliveryPCMParts{[]deliveryPCMSection{
		{0, headerSize, bytes.NewReader(header[:])},
		{headerSize, headerSize + length, s.finished},
	}}
	_, value, err := mix.Open(mix.Source{Name: "assembled program", Open: func() (mix.SourceReader, int64, error) {
		return borrowedPlaybackReader{io.NewSectionReader(input, 0, headerSize+length)}, headerSize + length, nil
	}}, mix.OpenOptions{})
	if err != nil {
		return err
	}
	reader, settings, err := deliveryPCM(ctx, value, profile, mix.ReadOptions{})
	if err != nil {
		return err
	}
	f, err := temporaryDeliveryPCM()
	if err != nil {
		return err
	}
	s.deliveryScratch = append(s.deliveryScratch, f)
	if _, err := io.Copy(f, reader); err != nil {
		return err
	}
	if err := reader.ceilingError("program"); err != nil {
		return err
	}
	settings.PostPeak = reader.pcmPeak
	s.manifest.MasterMeasurements, s.manifest.Peak = &settings, reader.pcmPeak
	s.finished = f
	return nil
}

type deliveryMeasurement struct {
	Digest   string
	Loudness *ProgramLoudness
	Chapters []*ProgramLoudness
	Peaks    []float64
}

func (s *programSpool) measureDelivery(ctx context.Context, cache *deliveryCache, key string) error {
	key = deliveryKey("measurements", key, s.chapterRanges())
	var measured deliveryMeasurement
	file, ok := cache.load(ctx, key, 0, &measured)
	if ok {
		file.Close()
	}
	if !ok || !validMediaDigest(measured.Digest) || len(measured.Chapters) != len(s.manifest.Chapters) || len(measured.Peaks) != len(s.manifest.Chapters) {
		digest := sha256.New()
		if err := s.writeMeasuredMaster(digest); err != nil {
			return err
		}
		measured.Digest, measured.Loudness = fmt.Sprintf("%x", digest.Sum(nil)), s.manifest.Loudness
		measured.Chapters = make([]*ProgramLoudness, 0, len(s.manifest.Chapters))
		for _, chapter := range s.manifest.Chapters {
			measured.Chapters = append(measured.Chapters, chapter.Loudness)
			measured.Peaks = append(measured.Peaks, chapter.Peak)
		}
		cache.save(ctx, key, nil, 0, measured)
	}
	s.manifest.Digest, s.manifest.Loudness = measured.Digest, measured.Loudness
	for i := range s.manifest.Chapters {
		s.manifest.Chapters[i].Loudness = measured.Chapters[i]
		s.manifest.Chapters[i].Peak = measured.Peaks[i]
	}
	s.measured = true
	return nil
}

func (s *programSpool) chapterRanges() []ReviewSpan {
	ranges := make([]ReviewSpan, 0, len(s.manifest.Chapters))
	for _, chapter := range s.manifest.Chapters {
		ranges = append(ranges, ReviewSpan{chapter.StartFrame, chapter.EndFrame})
	}
	return ranges
}

func (s *programSpool) masterDelivery(ctx context.Context, cache *deliveryCache, key string, profile MasterProfile) error {
	s.deliveryChapterKeys = nil
	key = deliveryKey("mastered PCM", key)
	size := s.manifest.Frames * media.StereoFrameBytes
	var settings MasterMeasurements
	if file, ok := cache.load(ctx, key, size, &settings); ok {
		s.deliveryFiles = append(s.deliveryFiles, file)
		s.finished = file
		s.manifest.MasterMeasurements, s.manifest.Peak = &settings, settings.PostPeak
		return nil
	}
	if err := s.finishDeliveryLoudness(ctx, profile); err != nil {
		return err
	}
	cache.save(ctx, key, io.NewSectionReader(s.finished, 0, size), size, s.manifest.MasterMeasurements)
	return nil
}
