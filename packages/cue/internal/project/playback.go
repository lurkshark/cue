package project

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/mix"
)

var (
	ErrPlaybackUnavailable = errors.New("audio ID is unknown, expired or its exact source is unavailable")
	ErrPlaybackRange       = errors.New("requested page or range is outside the audio")
	ErrPlaybackFile        = errors.New("cannot open playback audio")
)

const FilePlaybackStage = "file"

var audioIDPattern = regexp.MustCompile(`^a_[A-Z2-7]{26}$`)

func IsAudioID(ref string) bool {
	return strings.HasPrefix(ref, "a_") && !strings.ContainsAny(ref, `/\.`)
}

type PlaybackRange struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
	ReviewSpan
}

func playbackRange(start, end, rate int64) PlaybackRange {
	return PlaybackRange{media.FloorMS(start, rate), media.DurationMS(end, rate), ReviewSpan{start, end}}
}

type PlaybackSource struct {
	Ref        string `json:"ref,omitempty"`
	Path       string `json:"path,omitempty"`
	Scene      string `json:"scene,omitempty"`
	Digest     string `json:"digest"`
	Stage      string `json:"stage"`
	Revision   string `json:"revision,omitempty"`
	Frames     int64  `json:"frames"`
	SampleRate int64  `json:"sample_rate"`
}

type PlaybackSegment struct {
	Contributors []PlaybackSegment `json:"contributors,omitempty"`
	Label        string            `json:"label"`
	ReelRange    PlaybackRange     `json:"reel_range"`
	SourceRange  PlaybackRange     `json:"source_range"`
	Source       PlaybackSource    `json:"source"`
	GainDB       *float64          `json:"gain_db,omitempty"`
}

type PlaybackEntry struct {
	ID       string            `json:"id"`
	URL      string            `json:"url,omitempty"`
	Label    string            `json:"label"`
	Stage    string            `json:"stage"`
	Range    PlaybackRange     `json:"range"`
	Source   PlaybackSource    `json:"source"`
	Mix      string            `json:"mix"`
	Segments []PlaybackSegment `json:"segments,omitempty"`
	MoreArgs []string          `json:"more_args,omitempty"`
}

type PlaybackPage struct {
	MoreArgs []string `json:"-"`
	Identity
	Audio  PlaybackEntry `json:"audio"`
	Page   int64         `json:"page"`
	Pages  int64         `json:"pages"`
	CueIDs []string      `json:"cue_ids,omitempty"`
}

type PlaybackOptions struct {
	StartMS, EndMS *int64
	Page           int64
	Stereo         bool
	Scene, Stem    string
}

type playbackCue struct {
	ID    string
	Frame int64
}

type playbackHandle struct {
	WorkingOffset int64
	AllSegments   []PlaybackSegment
	Cues          []playbackCue
	PlaybackEntry
	Created       time.Time
	Storage       string           // Project media name for a retained take or sound.
	SceneMix      *scriptMixRecord `json:",omitempty"` // Refreshed recipe without a retained mix ID.
	Snapshot      string           // Exact script-rendered working WAV, retained with the handle.
	PageSnapshot  bool             `json:",omitempty"` // Only this page and its conversion context are stored.
	PhysicalStart int64
	PhysicalEnd   int64
	Conversion    media.ListenInterval
	Stereo        bool
	Page, Pages   int64
	CueIDs        []string
}

type PreparedPlayback struct {
	handle           playbackHandle
	snapshot         []byte
	candidate, issue string
}

func validSnapshot(name string) bool {
	return strings.HasPrefix(name, "script-") && strings.HasSuffix(name, ".wav") &&
		validMediaDigest(strings.TrimSuffix(strings.TrimPrefix(name, "script-"), ".wav"))
}

func newAudioID() string { return "a_" + rand.Text() }

func sourceForTake(take Take) PlaybackSource {
	return PlaybackSource{
		Ref: take.Ref, Scene: take.Scene, Digest: take.Digest, Stage: RawReviewStage,
		Revision: take.Revision(), Frames: take.Frames, SampleRate: take.SampleRate,
	}
}

func sourceForSound(sound Sound) PlaybackSource {
	return PlaybackSource{Ref: sound.Ref, Digest: sound.Digest, Stage: SoundStage, Frames: sound.Frames, SampleRate: sound.SampleRate}
}

func loosePlaybackSource(ref string) (PlaybackSource, error) {
	path, err := absoluteAudioPath(ref)
	if err != nil {
		return PlaybackSource{}, err
	}
	facts, _, err := mix.Open(mix.Source{Name: path, Open: func() (mix.SourceReader, int64, error) {
		file, err := media.OpenAudio(path)
		if err != nil {
			return nil, 0, err
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, 0, err
		}
		return file, info.Size(), nil
	}}, mix.OpenOptions{})
	if err != nil {
		return PlaybackSource{}, fmt.Errorf("%w: %w", ErrPlaybackFile, err)
	}
	return FilePlaybackSource(path, facts), nil
}

func (p *Project) listenSource(ref string, options PlaybackOptions) (Identity, playbackHandle, []Cue, error) {
	h := playbackHandle{PlaybackEntry: PlaybackEntry{Label: ref}}
	if p == nil {
		source, err := loosePlaybackSource(ref)
		return Identity{}, playbackHandle{PlaybackEntry: PlaybackEntry{Label: ref, Source: source, Stage: source.Stage}}, nil, err
	}
	var id Identity
	var cues []Cue
	err := p.ReadInspection(func(v *Inspection) error {
		id = v.Identity
		switch {
		case strings.HasPrefix(ref, DeliveryPrefix):
			saved, err := v.tx.deliveryRender(ref)
			if err != nil {
				return err
			}
			h.Source, h.Storage, err = p.retainedRenderPlayback(v.tx, saved.Ref, "", "")
			h.Source.Ref, h.Source.Stage = ref, DeliveryReviewStage
			return err
		case strings.HasPrefix(ref, RenderPrefix):
			var err error
			h.Source, h.Storage, err = p.retainedRenderPlayback(v.tx, ref, options.Scene, options.Stem)
			return err
		case strings.HasPrefix(ref, PlacementMixPrefix):
			record, err := v.tx.scriptMixRecord("ref", ref)
			if err != nil {
				return err
			}
			if record.Ref == "" {
				return ErrPlaybackUnavailable
			}
			audio, err := record.open(p.openEditSource)
			if err != nil {
				return err
			}
			h.Source = audio.Playback
			return nil
		case strings.HasPrefix(ref, SoundPrefix):
			sound, err := v.tx.scriptSound(ref)
			if err != nil {
				return err
			}
			h.Source, h.Storage = sourceForSound(sound), sound.wavName()
		case strings.HasPrefix(ref, ScenePrefix), strings.HasPrefix(ref, EditPrefix), strings.HasPrefix(ref, TakePrefix):
			takeRef := ref
			if !strings.HasPrefix(ref, TakePrefix) {
				editKey := strings.TrimPrefix(strings.TrimPrefix(ref, ScenePrefix), EditPrefix)
				sceneID, job := splitScriptEditKey(editKey)
				scene, err := v.Scene(sceneID)
				if err != nil {
					return err
				}
				cues = scene.Cues
				if strings.HasPrefix(ref, ScenePrefix) {
					record, err := programRun(v).currentMixRecord(sceneID, true)
					if err != nil {
						return err
					}
					if record.Ref != "" || !record.Settings.empty() {
						if len(record.Dry) == 0 {
							return sceneProblem(ErrTakeMissing, scene.Ref, "select a performance take for the scene")
						}
						h.Source = record.source()
						if record.Ref == "" {
							h.SceneMix = &record
							h.Source = record.snapshotSource(v.Revision)
						}
						cues = nil
						return nil
					}
				}
				takeRef, err = v.tx.scriptTakeSelection(sceneID, job)
				if err != nil {
					return err
				}
				if takeRef == "" {
					return sceneProblem(ErrTakeMissing, ref, "select a performance take for the scene")
				}
				record, err := v.tx.scriptEdit(editKey, "")
				if err != nil {
					return err
				}
				if record.Frames > 0 && record.Take == takeRef {
					h.Source = record.source()
					cues = nil
					return nil
				}
			}
			take, err := v.tx.requireTake(takeRef)
			if err != nil {
				return err
			}
			h.Source, h.Storage = sourceForTake(take), assetForTake(take).name()
		}
		return nil
	})
	if err == nil && h.Source.Stage == "" {
		h.Source, err = loosePlaybackSource(ref)
	}
	h.Stage = h.Source.Stage
	return id, h, cues, err
}

func framePage(start, end, rate, page int64, stereo bool) (from, to, pages int64, err error) {
	length := end - start
	capacity := 20 * rate
	if stereo {
		capacity = 3500 * rate / 1000
	}
	stride := capacity - 2*rate
	if length <= 0 || stride <= 0 || page < 1 {
		return 0, 0, 0, ErrPlaybackRange
	}
	pages = 1
	if length > capacity {
		pages += 1 + (length-capacity-1)/stride
	}
	if page > pages {
		return 0, 0, 0, ErrPlaybackRange
	}
	from = start + (page-1)*stride
	return from, from + min(end-from, capacity), pages, nil
}

func choosePlaybackPage(h *playbackHandle, options PlaybackOptions, cues []Cue) error {
	if options.Page == 0 {
		options.Page = 1
	}
	rate := h.Source.SampleRate
	start, end := int64(0), h.Source.Frames
	duration := media.DurationMS(end, rate)
	if options.StartMS != nil {
		if ms := *options.StartMS; ms < 0 || ms >= duration {
			return ErrPlaybackRange
		} else {
			start = media.FrameAtMS(ms, rate)
		}
	}
	if options.EndMS != nil {
		if ms := *options.EndMS; ms <= 0 || ms > duration {
			return ErrPlaybackRange
		} else {
			end = min(end, media.FrameAtMS(ms, rate))
		}
	}
	from, to, pages, err := framePage(start, end, rate, options.Page, options.Stereo)
	if err != nil {
		return err
	}
	h.PhysicalStart, h.PhysicalEnd = from, to
	h.Conversion = media.ListenInterval{Start: start, End: end}
	h.Range = playbackRange(from, to, rate)
	if from == start && options.StartMS != nil {
		h.Range.StartMS = *options.StartMS
	}
	if to == end && options.EndMS != nil {
		h.Range.EndMS = *options.EndMS
	}
	h.Page, h.Pages, h.Stereo = options.Page, pages, options.Stereo
	for _, cue := range cues {
		if cue.StartMS != nil {
			frame := media.FrameAtMS(*cue.StartMS, rate)
			h.Cues = append(h.Cues, playbackCue{cue.ID, frame})
		}
	}
	h.selectCues()
	return nil
}

func (h *playbackHandle) selectCues() {
	h.CueIDs = nil
	for _, cue := range h.Cues {
		if cue.Frame >= h.PhysicalStart && cue.Frame < h.PhysicalEnd {
			h.CueIDs = append(h.CueIDs, cue.ID)
		}
	}
}

func (h *playbackHandle) repage(options PlaybackOptions) (bool, error) {
	stereo := h.Stereo || options.Stereo
	rate := h.Source.SampleRate
	if h.Snapshot != "" {
		rate = mix.WorkingRate
	}
	if options.Page == 0 && options.StartMS == nil && options.EndMS == nil &&
		(!stereo || h.PhysicalEnd-h.PhysicalStart <= rate*3500/1000) {
		h.Stereo = stereo
		return false, nil
	}
	start, end := h.PhysicalStart, h.PhysicalEnd
	if h.Snapshot != "" && options.Page != 0 && options.StartMS == nil && options.EndMS == nil && stereo == h.Stereo {
		start, end = h.Conversion.Start, h.Conversion.End
	}
	if options.StartMS != nil || options.EndMS != nil {
		for _, boundary := range []struct {
			ms  *int64
			dst *int64
		}{{options.StartMS, &start}, {options.EndMS, &end}} {
			if boundary.ms == nil {
				continue
			}
			if *boundary.ms < h.Range.StartMS || *boundary.ms > h.Range.EndMS {
				return false, ErrPlaybackRange
			}
			frame := media.FrameAtMS(*boundary.ms, rate) - h.WorkingOffset
			*boundary.dst = min(h.PhysicalEnd, max(h.PhysicalStart, frame))
		}
	}
	page := max(1, options.Page)
	from, to, pages, err := framePage(start, end, rate, page, stereo)
	if err != nil {
		return false, err
	}
	h.PhysicalStart, h.PhysicalEnd, h.Page, h.Pages, h.Stereo = from, to, page, pages, stereo
	if h.Snapshot == "" {
		h.Range = playbackRange(from, to, rate)
	} else {
		h.Range = workingPlaybackRange(h.Source, h.WorkingOffset+from, h.WorkingOffset+to)
		h.Segments = clipPlaybackSegments(h.AllSegments, from, to)
	}
	h.selectCues()
	return true, nil
}

type playbackReader interface {
	io.Reader
	io.ReaderAt
	io.Seeker
}

type borrowedPlaybackReader struct{ io.ReaderAt }

func (borrowedPlaybackReader) Close() error { return nil }

func (p *Project) playbackWAV(ctx context.Context, h playbackHandle, snapshot []byte) ([]byte, string, error) {
	var input playbackReader
	expected := h.Source.Digest
	switch {
	case h.Snapshot != "":
		if !validSnapshot(h.Snapshot) {
			return nil, "", ErrPlaybackUnavailable
		}
		expected = strings.TrimSuffix(strings.TrimPrefix(h.Snapshot, "script-"), ".wav")
		input = bytes.NewReader(snapshot)
	case h.Stage == EditReviewStage && h.Source.Revision != "":
		return p.playbackEdit(h)
	case h.Stage == MixReviewStage || h.SceneMix != nil:
		return p.playbackScriptMix(h)
	case h.Storage != "":
		file, err := p.openStoredMedia(h.Storage)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
		}
		defer file.Close()
		input = file
	default:
		file, err := media.OpenAudio(h.Source.Path)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
		}
		defer file.Close()
		input = file
	}
	rate, channels := media.CompactRate, 1
	if h.Stereo {
		rate, channels = media.StereoRate, 2
	}
	var signature [4]byte
	if _, err := input.ReadAt(signature[:], 0); err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	if string(signature[:]) != "RIFF" {
		return indexedMP3Playback(input, h, expected, rate, channels)
	}
	window, mixMethod, err := media.ReadListenWindow(programCheckedReader{input, ctx.Err}, h.Source.Path, rate, func(int64) (media.ListenInterval, int64, int64) {
		return h.Conversion, h.PhysicalStart, h.PhysicalEnd
	})
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	if window.Digest != expected || h.Conversion.End > window.Frames || h.PhysicalEnd > window.Frames {
		return nil, "", ErrPlaybackUnavailable
	}
	first := h.Conversion.OutputFrame(h.PhysicalStart, window.SampleRate, rate)
	last := h.Conversion.OutputFrame(h.PhysicalEnd, window.SampleRate, rate)
	wav, err := window.WAVOutputRange(h.Conversion.End-h.Conversion.Start, first, last, rate, channels, mixMethod)
	if h.Stereo {
		mixMethod = "stereo"
	}
	return wav, mixMethod, err
}

func indexedMP3Playback(input playbackReader, h playbackHandle, digest string, rate, channels int) ([]byte, string, error) {
	size, err := input.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	label := h.Source.Path
	if label == "" {
		label = h.Source.Ref
	}
	facts, value, err := mix.Open(mix.Source{Name: label, Open: func() (mix.SourceReader, int64, error) {
		return borrowedPlaybackReader{input}, size, nil
	}}, mix.OpenOptions{})
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	if facts.Format != "mp3" || facts.Digest != digest || facts.SampleRate != h.Source.SampleRate ||
		facts.Frames != h.Source.Frames || h.Conversion.End > facts.Frames || h.PhysicalEnd > facts.Frames {
		return nil, "", ErrPlaybackUnavailable
	}
	wav, method, err := media.IndexedListeningWAV(value, facts, h.Conversion, h.PhysicalStart, h.PhysicalEnd, rate, channels)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	return wav, method, nil
}

func (p *Project) Listen(ctx context.Context, store PlaybackStore, ref string, options PlaybackOptions, captureAudio func(string, []byte)) (PlaybackPage, error) {
	var id Identity
	var h playbackHandle
	var snapshot []byte
	var err error
	isID := IsAudioID(ref)
	save := !isID
	if isID {
		if !audioIDPattern.MatchString(ref) {
			return PlaybackPage{}, ErrPlaybackUnavailable
		}
		id, h, snapshot, err = p.loadPlayback(store, ref)
		if err == nil {
			save, err = h.repage(options)
		}
	} else if ref == "program" {
		id, h, snapshot, err = p.prepareCurrentProgramPage(ctx, options)
	} else {
		var cues []Cue
		id, h, cues, err = p.listenSource(ref, options)
		if err == nil {
			err = choosePlaybackPage(&h, options, cues)
		}
	}
	if err != nil {
		return PlaybackPage{}, err
	}
	if save {
		h.ID, h.Created = newAudioID(), store.now
	}
	wav, method, err := p.playbackWAV(ctx, h, snapshot)
	if err != nil {
		return PlaybackPage{}, err
	}
	h.URL, err = store.publish(ctx, wav)
	if err != nil {
		return PlaybackPage{}, err
	}
	h.Mix = method
	if save {
		if err := p.savePlayback(ctx, store, PreparedPlayback{handle: h, snapshot: snapshot}); err != nil {
			return PlaybackPage{}, err
		}
	}
	page := PlaybackPage{Identity: id, Audio: h.PlaybackEntry, Page: h.Page, Pages: h.Pages, CueIDs: h.CueIDs}
	if isID && h.Page < h.Pages && !h.PageSnapshot && (save || h.Snapshot != "") {
		page.MoreArgs = playbackPageArgs(ref, h.Page+1, options)
	}
	if captureAudio != nil {
		captureAudio(h.ID, wav)
	}
	return page, nil
}

const playbackSchema = `
CREATE TABLE IF NOT EXISTS listening_audio (
	id TEXT PRIMARY KEY,
	body TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS listening_audio_keeps (
	audio_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	ref TEXT NOT NULL,
	PRIMARY KEY (audio_id, kind, ref)
) STRICT;`

func (p *Project) savePlayback(ctx context.Context, store PlaybackStore, audio PreparedPlayback) error {
	if p == nil {
		return store.saveLoose(audio.handle, audio.snapshot)
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	defer tx.close()
	if _, err := tx.Exec(playbackSchema); err != nil {
		return err
	}
	if err := p.savePlaybackSnapshot(audio); err != nil {
		return err
	}
	if err := tx.savePlayback(audio); err != nil {
		return err
	}
	return tx.Commit()
}

func (c *catalogTx) savePlayback(audio PreparedPlayback) error {
	h := audio.handle
	h.URL = ""
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = c.Exec("INSERT INTO listening_audio (id, body) VALUES (?, ?)", h.ID, string(body))
	return err
}

func (p *Project) loadPlayback(store PlaybackStore, ref string) (Identity, playbackHandle, []byte, error) {
	if p == nil {
		h, snapshot, err := store.loadLoose(ref)
		return Identity{}, h, snapshot, err
	}
	var h playbackHandle
	var snapshot []byte
	var id Identity
	err := p.ReadInspection(func(v *Inspection) error {
		id = v.Identity
		var exists bool
		if err := v.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name = 'listening_audio')").Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrPlaybackUnavailable
		}
		var raw []byte
		var kept bool
		err := v.tx.QueryRow(`SELECT body, EXISTS(SELECT 1 FROM listening_audio_keeps WHERE audio_id = ?)
			FROM listening_audio WHERE id = ?`, ref, ref).Scan(&raw, &kept)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrPlaybackUnavailable
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &h); err != nil {
			return err
		}
		if !kept && store.expired(h.Created) {
			return ErrPlaybackUnavailable
		}
		return nil
	})
	if err == nil && h.Snapshot != "" {
		snapshot, err = p.loadPlaybackSnapshot(h.Snapshot)
	}
	return id, h, snapshot, err
}
