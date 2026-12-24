package project

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const programCacheDir = "program-dry-cache"

// Bump this version when dry chapter processing or encoding changes.
const programDryRendererVersion = 1

var ErrProgramCache = errors.New("cannot access the program dry cache")

type ProgramCacheOptions struct {
	Bypass          bool
	RendererVersion string
}

type ProgramCacheRange struct {
	Scene string `json:"scene,omitempty"`
	ReviewSpan
}

type ProgramCacheOwnership struct {
	Scope        string `json:"scope"`
	OwnerProject string `json:"owner_project"`
}

type ProgramCacheStats struct {
	ProgramCacheOwnership
	ReusedRanges           []ProgramCacheRange `json:"reused_ranges"`
	RecomputedRanges       []ProgramCacheRange `json:"recomputed_ranges"`
	DryHits                int                 `json:"dry_hits"`
	DryMisses              int                 `json:"dry_misses"`
	VerifiedBytes          int64               `json:"verified_bytes"`
	DrySourceDecodedFrames int64               `json:"dry_source_decoded_frames"`
}

func (s *ProgramCacheStats) Add(other ProgramCacheStats) {
	if s.Scope == "" || other.Scope == "local" {
		s.ProgramCacheOwnership = other.ProgramCacheOwnership
	}
	s.DryHits += other.DryHits
	s.DryMisses += other.DryMisses
	s.VerifiedBytes += other.VerifiedBytes
	s.DrySourceDecodedFrames += other.DrySourceDecodedFrames
	if s.ReusedRanges == nil {
		s.ReusedRanges = []ProgramCacheRange{}
	}
	if s.RecomputedRanges == nil {
		s.RecomputedRanges = []ProgramCacheRange{}
	}
	s.ReusedRanges = append(s.ReusedRanges, other.ReusedRanges...)
	s.RecomputedRanges = append(s.RecomputedRanges, other.RecomputedRanges...)
}

type programCache struct {
	readOnly    bool
	dryRoot     *os.Root
	chapterRoot *os.Root
	version     string
	stats       ProgramCacheStats
}

func (p *Project) programCache(settings ProgramCacheOptions) *programCache {
	cache := &programCache{version: settings.RendererVersion, stats: ProgramCacheStats{
		ProgramCacheOwnership: p.localCacheOwnership(),
		ReusedRanges:          []ProgramCacheRange{}, RecomputedRanges: []ProgramCacheRange{},
	}}
	if !settings.Bypass {
		// Cache access failures leave the normal source path available.
		cache.chapterRoot, _ = p.openProgramCache(true)
		cache.dryRoot = cache.chapterRoot
		if root, ownership, ok := p.openFamilyDryCache(true); ok {
			cache.dryRoot = root
			cache.stats.ProgramCacheOwnership = ownership
		}
	}
	return cache
}

func (c *programCache) close() {
	if c.dryRoot != nil && c.dryRoot != c.chapterRoot {
		c.dryRoot.Close()
	}
	if c.chapterRoot != nil {
		c.chapterRoot.Close()
	}
}

func (p *Project) localCacheOwnership() ProgramCacheOwnership {
	return ProgramCacheOwnership{Scope: "local", OwnerProject: p.ID()}
}

func (p *Project) openFamilyDryCache(create bool) (*os.Root, ProgramCacheOwnership, bool) {
	owner, err := p.saveFamily(true)
	if err != nil || owner == p {
		return nil, p.localCacheOwnership(), false
	}
	defer owner.Close()
	root, err := owner.openProgramCache(create)
	if err != nil {
		return nil, p.localCacheOwnership(), false
	}
	return root, ProgramCacheOwnership{Scope: "family", OwnerProject: owner.ID()}, true
}

func (p *Project) openProgramCache(create bool) (*os.Root, error) {
	dir, err := p.metadata.Lstat(programCacheDir)
	if create && errors.Is(err, fs.ErrNotExist) {
		if err := p.metadata.Mkdir(programCacheDir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		dir, err = p.metadata.Lstat(programCacheDir)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() {
		return nil, fmt.Errorf("%s must be a directory without links", programCacheDir)
	}
	root, err := p.metadata.OpenRoot(programCacheDir)
	if err != nil {
		return nil, err
	}
	if opened, err := root.Stat("."); err != nil || !os.SameFile(dir, opened) {
		root.Close()
		return nil, fmt.Errorf("%s changed while opening it", programCacheDir)
	}
	return root, nil
}

type dryCacheRecord struct {
	Key          string             `json:"key"`
	WAVDigest    string             `json:"wav_digest"`
	Frames       int64              `json:"frames"`
	Chapter      *chapterCacheState `json:"chapter,omitempty"`
	Checksum     string             `json:"checksum,omitempty"`
	VersionedPCM bool               `json:"versioned_pcm,omitempty"`
}

func readDryCacheRecord(root *os.Root, key string) (dryCacheRecord, error) {
	file, err := openCacheFile(root, key+".json")
	if err != nil {
		return dryCacheRecord{}, err
	}
	defer file.Close()
	limit := int64(1024)
	if strings.HasPrefix(key, chapterCachePrefix) {
		limit = maxChapterCacheRecord
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return dryCacheRecord{}, err
	}
	var record dryCacheRecord
	if int64(len(data)) > limit || json.Unmarshal(data, &record) != nil || record.Key != key ||
		!validMediaDigest(record.WAVDigest) || record.Frames <= 0 || record.Frames > media.MaxStereoWAVFrames {
		return dryCacheRecord{}, errors.New("invalid dry chapter cache record")
	}
	if strings.HasPrefix(key, chapterCachePrefix) {
		checksum := record.Checksum
		record.Checksum = ""
		if record.Chapter == nil || checksum != fingerprint(record) || !record.Chapter.valid(record.Frames) {
			return dryCacheRecord{}, errors.New("invalid chapter mix cache record")
		}
	}
	return record, nil
}

func (r dryCacheRecord) bytes() int64 { return r.Frames * media.StereoFrameBytes }

func (r dryCacheRecord) pcmName() string {
	if r.VersionedPCM {
		return r.Key + "." + r.WAVDigest + ".pcm"
	}
	return r.Key + ".pcm"
}

func (r dryCacheRecord) openPCM(root *os.Root) (*os.File, error) {
	file, err := openCacheFile(root, r.pcmName())
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || info.Size() != r.bytes() {
		file.Close()
		return nil, errors.New("dry chapter PCM has the wrong size")
	}
	return file, nil
}

func openCacheFile(root *os.Root, name string) (*os.File, error) {
	// A publisher can replace the file between the no-link check and open.
	// Retry against the newly published inode.
	var err error
	for range 4 {
		var file *os.File
		file, err = openStoredFile(root, name)
		if !errors.Is(err, errStoredFileChanged) {
			return file, err
		}
	}
	return nil, err
}

func (r dryCacheRecord) verifyPCM(pcm io.Reader) bool {
	hash := sha256.New()
	err := media.WriteStereoWAV(hash, r.Frames, pcm)
	return err == nil && fmt.Sprintf("%x", hash.Sum(nil)) == r.WAVDigest
}

func (c *programCache) lookup(key string, pcmFrames int64, reserve func(int64) error, check func() error) (media.Audio, string) {
	record, err := readDryCacheRecord(c.dryRoot, key)
	if err != nil || pcmFrames != 0 && record.Frames != pcmFrames {
		return media.Audio{}, ""
	}
	file, err := record.openPCM(c.dryRoot)
	if err != nil {
		return media.Audio{}, ""
	}
	defer file.Close()
	if !record.verifyPCM(programCheckedReader{file, check}) {
		return media.Audio{}, ""
	}
	var audio media.Audio
	if pcmFrames != 0 {
		audio, err = readProgramPCM(file, 0, pcmFrames, reserve, check)
		if err != nil {
			return media.Audio{}, ""
		}
		actual, err := audio.WAVDigest(check)
		if err != nil || actual != record.WAVDigest {
			return media.Audio{}, ""
		}
	}
	c.stats.DryHits++
	c.stats.VerifiedBytes += record.bytes()
	return audio, record.WAVDigest
}

func (c *programCache) store(key, digest string, audio media.Audio) {
	storeCachePCM(c.dryRoot, dryCacheRecord{Key: key, WAVDigest: digest, Frames: audio.Frames()}, audio)
}

func storeCachePCM(root *os.Root, record dryCacheRecord, audio media.Audio) {
	body, err := json.Marshal(record)
	if err != nil || len(body) > maxChapterCacheRecord {
		return
	}
	// Only the record makes an entry visible. Dry keys identify immutable
	// inputs. Chapter records can change, so each names its own PCM version.
	if err := replaceCacheFile(root, record.pcmName(), func(f *os.File) error { return audio.WritePCM(f) }); err == nil {
		_ = replaceCacheFile(root, record.Key+".json", func(f *os.File) error {
			_, err := f.Write(body)
			return err
		})
	}
}

func replaceCacheFile(root *os.Root, name string, write func(*os.File) error) error {
	if err := checkCacheFile(root, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	stage := "stage-" + rand.Text()
	file, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(stage)
	if err := errors.Join(write(file), file.Close()); err != nil {
		return err
	}
	return root.Rename(stage, name)
}

// A zero pcmFrames requests the verified digest alone. Integrated chapters
// also need their PCM for assembly, while layered chapters use a saved mix.
func (c *programCache) dryAudio(inputs any, decodedFrames, pcmFrames int64, reserve func(int64) error, check func() error,
	build func() (media.Audio, error)) (audio media.Audio, digest string, hit bool, err error) {
	var key string
	if c != nil && c.dryRoot != nil {
		key = fingerprint(programDryRendererVersion, []byte(c.version), inputs)
		if audio, digest = c.lookup(key, pcmFrames, reserve, check); digest != "" {
			return audio, digest, true, nil
		}
	}
	audio, err = build()
	if err != nil {
		return audio, "", false, err
	}
	digest, err = audio.WAVDigest(check)
	if c != nil {
		c.stats.DryMisses++
		c.stats.DrySourceDecodedFrames += decodedFrames
		if err == nil && key != "" && !c.readOnly {
			c.store(key, digest, audio)
		}
	}
	return audio, digest, false, err
}

const (
	chapterCachePrefix       = "chapter-"
	maxChapterCacheRecord    = 1 << 20
	programChapterMixVersion = 1
)

type chapterCacheState struct {
	Dry        string
	Placements []cachedPlacement
	Envelopes  []media.GainEnvelope
}

type cachedPlacement struct {
	ID, Inputs string
	ReviewSpan
}

func placementCacheInputs(items []Placement) []cachedPlacement {
	result := make([]cachedPlacement, 0, len(items))
	for _, p := range items {
		result = append(result, cachedPlacement{p.ID, fingerprint(p), ReviewSpan{p.StartFrame, p.EndFrame}})
	}
	return result
}

func (s chapterCacheState) valid(frames int64) bool {
	for _, p := range s.Placements {
		if p.StartFrame < 0 || p.EndFrame <= p.StartFrame || p.EndFrame > frames || !validMediaDigest(p.Inputs) {
			return false
		}
	}
	for _, e := range s.Envelopes {
		if e.Start < 0 || e.End <= e.Start || e.End > frames {
			return false
		}
	}
	return validMediaDigest(s.Dry)
}

func (c *programCache) chapterKey(scene string) string {
	return chapterCachePrefix + fingerprint(programChapterMixVersion, programDryRendererVersion, []byte(c.version), scene)
}

func (c *programCache) lookupChapter(scene string, state chapterCacheState, frames int64, reserve func(int64) error, check func() error) (media.Audio, []media.AudioTimeMap, bool, error) {
	if c.chapterRoot == nil {
		return media.Audio{}, nil, false, nil
	}
	record, err := readDryCacheRecord(c.chapterRoot, c.chapterKey(scene))
	if err != nil || record.Frames != frames || record.Chapter.Dry != state.Dry {
		return media.Audio{}, nil, false, nil
	}
	dirty := chapterDirtyRanges(*record.Chapter, state)
	if len(dirty) == 1 && dirty[0] == (media.AudioTimeMap{StartFrame: 0, EndFrame: frames}) {
		return media.Audio{}, nil, false, nil
	}
	file, err := record.openPCM(c.chapterRoot)
	if err != nil {
		return media.Audio{}, nil, false, nil
	}
	defer file.Close()
	// Verify before allocating, so a damaged artifact cannot consume a
	// chapter's memory allowance before its normal cold render.
	if !record.verifyPCM(programCheckedReader{file, check}) {
		return media.Audio{}, nil, false, check()
	}
	audio, err := readProgramPCM(file, 0, frames, reserve, check)
	if err != nil {
		return media.Audio{}, nil, false, err
	}
	actual, err := audio.WAVDigest(check)
	if err != nil || actual != record.WAVDigest {
		return media.Audio{}, nil, false, err
	}
	return audio, dirty, true, nil
}

func (c *programCache) storeChapter(scene string, state chapterCacheState, audio media.Audio) {
	if c.chapterRoot == nil || c.readOnly {
		return
	}
	record := dryCacheRecord{
		Key: c.chapterKey(scene), WAVDigest: audio.Metadata().Digest, Frames: audio.Frames(), Chapter: &state, VersionedPCM: true,
	}
	record.Checksum = fingerprint(record)
	storeCachePCM(c.chapterRoot, record, audio)
}

// Treat an occurrence and its entire tail as one dependency. A dirty region
// that intersects another occurrence expands to include that occurrence from
// onset, so a regional render starts every filter and envelope on its own clock.
func chapterDirtyRanges(before, after chapterCacheState) []media.AudioTimeMap {
	type interval struct {
		ReviewSpan
		dirty bool
	}
	var intervals []interval
	old := make(map[string]cachedPlacement, len(before.Placements))
	current := make(map[string]cachedPlacement, len(after.Placements))
	for _, p := range before.Placements {
		old[p.ID] = p
	}
	for _, p := range after.Placements {
		current[p.ID] = p
	}
	// The mixer sums overlapping occurrences in declared order.
	var oldOrder, newOrder []string
	for _, p := range before.Placements {
		if _, ok := current[p.ID]; ok {
			oldOrder = append(oldOrder, p.ID)
		}
	}
	for _, p := range after.Placements {
		if _, ok := old[p.ID]; ok {
			newOrder = append(newOrder, p.ID)
		}
	}
	reordered := !slices.Equal(oldOrder, newOrder)
	for _, p := range before.Placements {
		if p != current[p.ID] {
			intervals = append(intervals, interval{p.ReviewSpan, true})
		}
	}
	for _, p := range after.Placements {
		intervals = append(intervals, interval{p.ReviewSpan, reordered || p != old[p.ID]})
	}
	for _, e := range before.Envelopes {
		if !slices.Contains(after.Envelopes, e) {
			intervals = append(intervals, interval{ReviewSpan{e.Start, e.End}, true})
		}
	}
	for _, e := range after.Envelopes {
		intervals = append(intervals, interval{ReviewSpan{e.Start, e.End}, !slices.Contains(before.Envelopes, e)})
	}
	slices.SortFunc(intervals, func(a, b interval) int { return cmp.Compare(a.StartFrame, b.StartFrame) })
	var dirty []media.AudioTimeMap
	for len(intervals) > 0 {
		group := intervals[0]
		intervals = intervals[1:]
		for len(intervals) > 0 && intervals[0].StartFrame < group.EndFrame {
			group.EndFrame = max(group.EndFrame, intervals[0].EndFrame)
			group.dirty = group.dirty || intervals[0].dirty
			intervals = intervals[1:]
		}
		if !group.dirty {
			continue
		}
		if n := len(dirty); n != 0 && dirty[n-1].EndFrame == group.StartFrame {
			dirty[n-1].EndFrame = group.EndFrame
		} else {
			dirty = append(dirty, media.AudioTimeMap{StartFrame: group.StartFrame, EndFrame: group.EndFrame})
		}
	}
	return dirty
}

func (c *programCache) trackRanges(scene string, frames int64, dirty []media.AudioTimeMap) {
	if c == nil || c.readOnly {
		return
	}
	var cursor int64
	for _, span := range dirty {
		if cursor < span.StartFrame {
			c.stats.ReusedRanges = append(c.stats.ReusedRanges, ProgramCacheRange{scene, ReviewSpan{cursor, span.StartFrame}})
		}
		c.stats.RecomputedRanges = append(c.stats.RecomputedRanges, ProgramCacheRange{scene, ReviewSpan{span.StartFrame, span.EndFrame}})
		cursor = span.EndFrame
	}
	if cursor < frames {
		c.stats.ReusedRanges = append(c.stats.ReusedRanges, ProgramCacheRange{scene, ReviewSpan{cursor, frames}})
	}
}

func (c *programCache) dryHits() int {
	if c == nil {
		return 0
	}
	return c.stats.DryHits
}

func (c *programCache) trackProgramRanges(timeline programTimeline) {
	if c == nil || c.readOnly {
		return
	}
	spans := make([]ReviewSpan, 0, len(timeline.transitions)+len(timeline.placements))
	for _, t := range timeline.transitions {
		spans = append(spans, ReviewSpan{t.StartFrame, t.EndFrame})
	}
	for _, p := range timeline.placements {
		spans = append(spans, ReviewSpan{p.StartFrame, p.EndFrame})
	}
	slices.SortFunc(spans, func(a, b ReviewSpan) int { return cmp.Compare(a.StartFrame, b.StartFrame) })
	first := len(c.stats.RecomputedRanges)
	for _, span := range spans {
		if n := len(c.stats.RecomputedRanges); n > first && span.StartFrame <= c.stats.RecomputedRanges[n-1].EndFrame {
			last := &c.stats.RecomputedRanges[n-1]
			last.EndFrame = max(last.EndFrame, span.EndFrame)
		} else {
			c.stats.RecomputedRanges = append(c.stats.RecomputedRanges, ProgramCacheRange{ReviewSpan: span})
		}
	}
}

func (c *programCache) trackChapter(scene string, frames int64, reused bool) {
	if reused {
		c.trackRanges(scene, frames, nil)
	} else if frames > 0 {
		c.trackRanges(scene, frames, []media.AudioTimeMap{{EndFrame: frames}})
	}
}

type ProgramCacheEntry struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes,omitempty"`
	Integrity string `json:"integrity,omitempty"`
}

type ProgramCacheReport struct {
	Identity
	ProgramCacheOwnership
	Entries       []ProgramCacheEntry `json:"entries"`
	VerifiedBytes int64               `json:"verified_bytes"`
}

func (p *Project) ProgramCacheReport(verify, clear bool) (ProgramCacheReport, error) {
	report := ProgramCacheReport{
		ProgramCacheOwnership: p.localCacheOwnership(),
		Entries:               []ProgramCacheEntry{},
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return report, err
	}
	if tx != nil {
		defer tx.close()
	}
	report.Identity, err = tx.identity(p.initial)
	if err != nil {
		return report, err
	}
	if !clear {
		family, ownership, ok := p.openFamilyDryCache(false)
		if family != nil {
			family.Close()
		}
		if ok {
			report.ProgramCacheOwnership = ownership
		}
	}
	root, err := p.openProgramCache(false)
	if err != nil {
		return report, fmt.Errorf("%w: %w", ErrProgramCache, err)
	}
	if root == nil {
		return report, nil
	}
	defer root.Close()
	files, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return report, fmt.Errorf("%w: %w", ErrProgramCache, err)
	}
	if clear {
		if err := clearProgramCache(root, files); err != nil {
			return report, fmt.Errorf("%w: %w", ErrProgramCache, err)
		}
		return report, nil
	}
	// Only published records enter the inventory. Unreferenced PCM may be
	// staged by another process or left over from an interrupted publisher.
	for _, file := range files {
		key, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !validCacheKey(key) {
			continue
		}
		entry, stable := inspectDryCacheEntry(root, key, verify)
		if !stable {
			continue
		}
		if entry.Integrity == "verified" {
			report.VerifiedBytes += entry.Bytes
		}
		report.Entries = append(report.Entries, entry)
	}
	return report, nil
}

func inspectDryCacheEntry(root *os.Root, key string, verify bool) (ProgramCacheEntry, bool) {
	record, err := readDryCacheRecord(root, key)
	if errors.Is(err, errStoredFileChanged) {
		return ProgramCacheEntry{}, false
	}
	entry := ProgramCacheEntry{Path: filepath.Join(metadataDir, programCacheDir, key+".pcm")}
	if err == nil {
		entry.Path = filepath.Join(metadataDir, programCacheDir, record.pcmName())
		entry.Bytes = record.bytes()
	}
	if !verify {
		return entry, true
	}
	entry.Integrity = "corrupt"
	if err != nil {
		return entry, true
	}
	file, err := record.openPCM(root)
	switch {
	case errors.Is(err, errStoredFileChanged):
		return ProgramCacheEntry{}, false
	case errors.Is(err, fs.ErrNotExist):
		entry.Integrity = "missing"
	case err == nil:
		defer file.Close()
		if record.verifyPCM(file) {
			entry.Integrity = "verified"
		}
	}
	return entry, true
}

func validCacheKey(key string) bool {
	return validMediaDigest(strings.TrimPrefix(key, chapterCachePrefix))
}

func isCacheFile(name string) bool {
	key, ext, _ := strings.Cut(name, ".")
	if !validCacheKey(key) {
		return false
	}
	if ext == "json" || ext == "pcm" {
		return true
	}
	digest, versioned := strings.CutSuffix(ext, ".pcm")
	return versioned && strings.HasPrefix(key, chapterCachePrefix) && validMediaDigest(digest)
}

func clearProgramCache(root *os.Root, files []fs.DirEntry) error {
	for _, file := range files {
		name := file.Name()
		temp, staged := strings.CutPrefix(name, "stage-")
		staged = staged && len(temp) == 26 && strings.Trim(temp, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
		if !isCacheFile(name) && !staged {
			return fmt.Errorf("refusing to clear unexpected cache path %q", name)
		}
		if err := checkCacheFile(root, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, file := range files {
		// The cache is flat. Remove never follows the final path component.
		if err := root.Remove(file.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func checkCacheFile(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to modify nonregular cache path %q", name)
	}
	linked, err := cacheFileHasHardLinks(root, name, info)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf("refusing to modify hard-linked cache path %q", name)
	}
	return nil
}
