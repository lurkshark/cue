package project

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

var ErrProgramInputs = errors.New("the program has unusable inputs")

type ProgramProblem struct {
	Scene   string `json:"scene,omitempty"`
	Ref     string `json:"ref"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type ProgramInspection struct {
	Identity
	ProgramManifest
	Cache    ProgramCacheStats `json:"cache"`
	Problems []ProgramProblem  `json:"problems"`
}

func (r *ChangeRun) SetProgramDelivery(profile MasterProfile, issue string) error {
	settings, err := profile.validated()
	if err != nil {
		return err
	}
	settings.explicitGain, settings.explicitPeak = false, false
	return r.changeProgram(issue, func(_ ScriptProgram, plan *scriptProgramPlan) error {
		plan.Delivery = nil
		if settings != (MasterProfile{}) {
			plan.Delivery = &settings
		}
		return nil
	})
}

func (p ScriptProgram) deliveryProfile() MasterProfile {
	if p.Plan.Delivery != nil {
		return *p.Plan.Delivery
	}
	return MasterProfile{}
}

func (p ScriptProgram) deliveryFingerprint() string {
	drafts := make([]bool, len(p.Scenes))
	for i, scene := range p.Scenes {
		drafts[i] = scene.Draft
	}
	return fingerprint(p.source().Digest, p.deliveryProfile(), drafts)
}

func (p ScriptProgram) deliveryManifest(revision string) ProgramManifest {
	m := ProgramManifest{
		InputRevision: revision, Format: "wav", SampleRate: mix.WorkingRate, Channels: 2,
		Frames: p.Frames, DurationMS: media.DurationMS(p.Frames, mix.WorkingRate),
		Chapters: []ProgramChapter{}, Transitions: []ProgramOverlap{}, Placements: []ProgramPlacement{},
	}
	for i, s := range p.Scenes {
		chapter := ProgramChapter{
			Scene: ScenePrefix + s.ID, SceneRevision: s.Revision,
			StartFrame: s.StartFrame, EndFrame: s.EndFrame,
			DryDigest: s.Mix.DryPin, RenderedDigest: s.timingPin(),
			Takes: deliveryTakes(s.Mix),
		}
		for _, item := range s.Mix.Settings.Placements {
			if item.HasTiming {
				treatment := item.Treatment.ReelSettings()
				chapter.Placements = append(chapter.Placements, ProgramPlacement{item.PlacementInfo, &treatment})
			}
		}
		m.Chapters = append(m.Chapters, chapter)
		if n := p.overlap(i); n > 0 {
			m.Transitions = append(m.Transitions, ProgramOverlap{
				From: ScenePrefix + p.Scenes[i-1].ID, To: chapter.Scene, StartFrame: s.StartFrame, EndFrame: s.StartFrame + n,
			})
		}
	}
	for _, item := range p.Placements {
		if item.HasTiming {
			assets := item.Input.appendAssets(nil)
			treatment := (media.Treatment{GainDB: item.GainDB, Pan: item.Pan, FadeInMS: item.FadeInMS, FadeOutMS: item.FadeOutMS}).ReelSettings()
			info := PlacementInfo{ID: item.ID, SoundID: strings.TrimPrefix(item.Sound, SoundPrefix),
				StartFrame: item.StartFrame, DirectEndFrame: item.DirectEndFrame, EndFrame: item.EndFrame,
				GainDB: item.GainDB, Pan: item.Pan, ReplaceMS: item.ReplaceMS}
			for _, asset := range assets {
				if asset.Ref == item.Sound {
					info.DryDigest = asset.Digest
					break
				}
			}
			m.Placements = append(m.Placements, ProgramPlacement{info, &treatment})
			for i := range m.Chapters {
				chapter := &m.Chapters[i]
				if chapter.StartFrame < item.EndFrame && item.StartFrame < chapter.EndFrame {
					chapter.Takes = appendDeliveryTakes(chapter.Takes, assets)
				}
			}
		}
	}
	return m
}

func deliveryTakes(record scriptMixRecord) []string {
	return appendDeliveryTakes(nil, record.deliveryAssets())
}

func appendDeliveryTakes(takes []string, assets []audioAsset) []string {
	for _, asset := range assets {
		if strings.HasPrefix(asset.Ref, TakePrefix) && !slices.Contains(takes, asset.Ref) {
			takes = append(takes, asset.Ref)
		}
	}
	return takes
}

func (record scriptMixRecord) deliveryAssets() []audioAsset {
	assets := record.Dry.appendAssets(nil)
	for _, item := range record.Settings.Placements {
		switch {
		case !item.HasTiming:
		case record.Layered:
			assets = item.Layer.Input.appendAssets(assets)
		default:
			assets = append(assets, mixSoundAsset(item))
		}
	}
	return assets
}

func (recipe savedRecipe) appendAssets(assets []audioAsset) []audioAsset {
	for _, node := range recipe {
		if node.Asset != nil {
			assets = append(assets, *node.Asset)
		}
	}
	return assets
}

type programSource struct {
	audio ScriptAudio
	err   error
}

func (p *Project) deliveryInputProblems(program ScriptProgram) ([]ProgramProblem, func(audioAsset) (ScriptAudio, error)) {
	sources := make(map[string]programSource)
	open := func(asset audioAsset) (ScriptAudio, error) {
		entry, found := sources[asset.name()]
		if !found {
			entry.audio, entry.err = p.openEditSource(asset)
			sources[asset.name()] = entry
		}
		if entry.err == nil && entry.audio.Recipe != nil {
			recipe := *entry.audio.Recipe
			recipe.Asset = asset
			entry.audio.Recipe = &recipe
		}
		return entry.audio, entry.err
	}
	problems := []ProgramProblem{}
	checkAssets := func(scene string, assets []audioAsset) {
		for _, asset := range assets {
			if _, err := open(asset); err != nil {
				status := "damaged"
				if _, statErr := p.metadata.Lstat(asset.name()); errors.Is(statErr, fs.ErrNotExist) {
					status = "missing"
				}
				message := fmt.Sprintf("The retained audio is %s. Restore the exact bytes or choose another source.", status)
				issue := ProgramProblem{Scene: scene, Ref: asset.Ref, Status: status, Message: message}
				if !slices.Contains(problems, issue) {
					problems = append(problems, issue)
				}
			}
		}
	}
	for _, s := range program.Scenes {
		ref := ScenePrefix + s.ID
		if len(s.Mix.Dry) == 0 || s.Draft {
			problems = append(problems, ProgramProblem{Scene: ref, Ref: ref, Status: "missing", Message: "Finish the scene and select a usable performance recording."})
		}
		for _, err := range s.Mix.Settings.deliveryTimingProblems(ref) {
			problems = append(problems, err)
		}
		checkAssets(ref, s.Mix.deliveryAssets())
	}
	for _, placement := range program.Placements {
		if !placement.HasTiming || placement.UnresolvedReason != "" {
			problems = append(problems, ProgramProblem{Ref: placement.ID, Status: "unresolved", Message: placement.UnresolvedReason})
		}
		if placement.HasTiming {
			checkAssets("", placement.Input.appendAssets(nil))
		}
	}
	return problems, open
}

func (s SceneMixSettings) deliveryTimingProblems(scene string) []ProgramProblem {
	var problems []ProgramProblem
	for _, gap := range s.Gaps {
		if gap.UnresolvedReason != "" {
			problems = append(problems, ProgramProblem{Scene: scene, Ref: gap.ID, Status: "unresolved", Message: gap.UnresolvedReason})
		}
	}
	placements, envelopes := s.timingErrors(strings.TrimPrefix(scene, ScenePrefix))
	for _, item := range placements {
		problems = append(problems, ProgramProblem{Scene: scene, Ref: item.Placement, Status: "unresolved", Message: item.Reason})
	}
	for _, item := range envelopes {
		problems = append(problems, ProgramProblem{Scene: scene, Ref: item.Envelope, Status: "unresolved", Message: item.Reason})
	}
	return problems
}

type DeliveryProgress func(part string, fraction float64, completed bool)

func (p DeliveryProgress) report(part string, fraction float64, completed bool) {
	if p != nil {
		p(part, fraction, completed)
	}
}

func (v *DeliverySnapshot) InspectDelivery(ctx context.Context, keep bool, progress DeliveryProgress) (ProgramInspection, ProgramRender, error) {
	report := ProgramInspection{Identity: v.Identity, Cache: newDeliveryWork()}
	program, err := programRun(v.Inspection).Program(true)
	if err != nil {
		return report, ProgramRender{}, err
	}
	return v.runDelivery(ctx, program, report, keep, false, progress)
}

func (v *DeliverySnapshot) runDelivery(ctx context.Context, program ScriptProgram, report ProgramInspection, keep, cold bool, progress DeliveryProgress) (ProgramInspection, ProgramRender, error) {
	p := v.project
	report.ProgramManifest = program.deliveryManifest(report.Revision)
	progress.report("verify program inputs", 0, false)
	problems, open := p.deliveryInputProblems(program)
	report.Problems = problems
	if len(problems) > 0 {
		if first := problems[0]; first.Status == "unresolved" {
			return report, ProgramRender{}, sceneProblem(ErrMixTiming, first.Ref, first.Message)
		}
		return report, ProgramRender{}, ErrProgramInputs
	}
	if program.Frames == 0 {
		return report, ProgramRender{}, ErrProgramEmpty
	}
	cache := p.deliveryCache(cold)
	defer cache.close()
	spool, masterKey, err := assembleDelivery(ctx, program, open, cache, cold, &report.Cache, progress)
	if err != nil {
		return report, ProgramRender{}, err
	}
	defer spool.close()
	report.ProgramManifest.MasterMeasurements = spool.manifest.MasterMeasurements
	report.ProgramManifest.Peak = spool.manifest.Peak
	spool.identity, spool.manifest = report.Identity, report.ProgramManifest
	spool.arrangement, spool.inputs = &program, program.deliveryFingerprint()
	spool.check = ctx.Err
	if profile := program.deliveryProfile(); profile.LoudnessLUFS != nil {
		progress.report("master program", 0.79, true)
		if err := spool.masterDelivery(ctx, cache, masterKey, profile); err != nil {
			return report, ProgramRender{}, err
		}
	}
	progress.report("measure program", 0.88, true)
	if err := spool.measureDelivery(ctx, cache, masterKey); err != nil {
		return report, ProgramRender{}, err
	}
	report.ProgramManifest = spool.manifest
	if keep {
		progress.report("retain program", 0.94, true)
		_, result, _, err := p.retainProgram(spool, nil)
		return report, result, err
	}
	return report, ProgramRender{}, nil
}

func (r *ChangeRun) MasterScriptProgram(p ScriptProgram, base bool, options mix.ReadOptions) (ScriptAudio, error) {
	if p.Frames == 0 {
		return ScriptAudio{}, ErrProgramEmpty
	}
	for _, scene := range p.Scenes {
		if scene.Draft || len(scene.Mix.Dry) == 0 {
			return ScriptAudio{}, sceneProblem(ErrTakeMissing, ScenePrefix+scene.ID, "finish the scene and select a recording before mastering")
		}
		if err := scene.Mix.Settings.checkTiming(scene.ID); err != nil {
			return ScriptAudio{}, err
		}
	}
	for _, placement := range p.Placements {
		if placement.UnresolvedReason != "" {
			return ScriptAudio{}, sceneProblem(ErrUnresolvedProgramOverride, placement.ID, placement.UnresolvedReason)
		}
	}
	value, err := p.programValue(r.mixAudioOpener(options.Context, base), []ReviewSpan{{0, p.Frames}}, options)
	if err != nil {
		return ScriptAudio{}, err
	}
	reader, _, err := deliveryPCM(options.Context, value, p.deliveryProfile(), options)
	if err != nil {
		return ScriptAudio{}, err
	}
	var wav bytes.Buffer
	wav.Grow(media.WAVSize(p.Frames, 2))
	if err := media.WriteStereoWAV(&wav, p.Frames, reader); err != nil {
		return ScriptAudio{}, err
	}
	if err := reader.ceilingError("program"); err != nil {
		return ScriptAudio{}, err
	}
	wavBytes := wav.Bytes()
	source := mix.Source{Name: "program", Open: func() (mix.SourceReader, int64, error) {
		return borrowedPlaybackReader{bytes.NewReader(wavBytes)}, int64(len(wavBytes)), nil
	}}
	facts, value, err := mix.Open(source, mix.OpenOptions{Context: options.Context})
	if err != nil {
		return ScriptAudio{}, err
	}
	playback := p.source()
	playback.Stage, playback.Digest = previewPlaybackStage, facts.Digest
	return ScriptAudio{Value: value, Origin: AudioOrigin{Kind: "edit"}, Playback: playback, ProgramMaster: true, scriptProgram: &p}, nil
}

func deliveryPCM(ctx context.Context, value mix.Value, profile MasterProfile, options mix.ReadOptions) (*programPCMReader, MasterMeasurements, error) {
	settings := MasterMeasurements{MasterProfile: profile}
	if options.Context == nil {
		options.Context = ctx
	}
	reader := &programPCMReader{ctx: ctx, value: value, options: options}
	var err error
	if profile.LoudnessLUFS != nil {
		mastered, _, err := mix.Master(value, *profile.LoudnessLUFS, *profile.TruePeakDBTP, mix.WorkOptions{ReadOptions: options})
		var unreachable *mix.UnreachableLoudnessError
		switch {
		case errors.As(err, &unreachable):
			return nil, settings, sceneProblem(ErrLoudnessUnreachable, "program", err.Error())
		case errors.Is(err, mix.ErrUnmeasurable):
			return nil, settings, sceneProblem(ErrLoudnessUnreachable, "program", "the program is too short or quiet to measure integrated loudness")
		case errors.Is(err, mix.ErrMixOverload):
			if _, measureErr := io.Copy(io.Discard, reader); measureErr != nil {
				return nil, settings, measureErr
			}
			if over := reader.ceilingError("program"); over != nil {
				return nil, settings, over
			}
			return nil, settings, err
		case err != nil:
			return nil, settings, err
		}
		reader.value = mastered
		return reader, settings, nil
	}
	reader.gainDB, reader.ceilingDB = profile.GainDB, profile.PeakLimitDBFS
	if profile.GainDB != 0 {
		reader.value, err = value.Gain(profile.GainDB)
	}
	return reader, settings, err
}

type programPCMReader struct {
	ctx           context.Context
	value         mix.Value
	options       mix.ReadOptions
	gainDB        float64
	ceilingDB     float64
	at            int64
	peak, pcmPeak float64
	firstOverload *int64
	samples       []mix.Frame
	pcm           []byte
	pending       bytes.Reader
	progress      func(int64)
}

func (r *programPCMReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.pending.Len() == 0 {
		if r.at == r.value.Frames() {
			return 0, io.EOF
		}
		if r.samples == nil {
			r.samples = make([]mix.Frame, min(sceneReadBlock, r.value.Frames()))
			r.pcm = make([]byte, len(r.samples)*media.StereoFrameBytes)
		}
		frames := r.samples[:min(int64(len(r.samples)), r.value.Frames()-r.at)]
		levels, err := mix.ReadMix(r.value, r.at, frames, r.options, func(sample mix.ClippedSample) {
			if r.firstOverload == nil {
				r.firstOverload = new(sample.Frame)
			}
		})
		if err != nil {
			return 0, err
		}
		r.peak = max(r.peak, levels.Peak)
		for i, frame := range frames {
			for channel, sample := range frame {
				r.pcmPeak = max(r.pcmPeak, magnitude(int(sample))/32768)
				binary.LittleEndian.PutUint16(r.pcm[4*i+2*channel:], uint16(sample))
			}
		}
		r.at += int64(len(frames))
		if r.progress != nil {
			r.progress(r.at)
		}
		r.pending.Reset(r.pcm[:len(frames)*media.StereoFrameBytes])
	}
	return r.pending.Read(dst)
}

func (r *programPCMReader) prePeak() float64 {
	if r.peak == 0 {
		return 0
	}
	return math.Pow(10, (20*math.Log10(r.peak)-r.gainDB)/20)
}

func (r *programPCMReader) ceilingError(subject string) error {
	level := 20 * math.Log10(max(r.peak, r.pcmPeak))
	if level <= r.ceilingDB {
		return nil
	}
	kind := ErrMasterPeakLimit
	if r.ceilingDB == 0 {
		kind = mix.ErrMixOverload
	}
	if math.IsInf(level, 1) {
		return sceneProblem(kind, subject, "the applied gain overloads the program. Use 0 dB or lower and check again")
	}
	fit := math.Floor((r.gainDB+r.ceilingDB-level)*1000) / 1000
	position := ""
	if r.firstOverload != nil {
		position = fmt.Sprintf(" at frame %d (%.3f ms)", *r.firstOverload, float64(*r.firstOverload)/mixFramesPerMS)
	}
	return sceneProblem(kind, subject, fmt.Sprintf("the peak is %.3f dBFS%s. Use %.3f dB total gain to fit the %g dBFS ceiling", level, position, fit, r.ceilingDB))
}
