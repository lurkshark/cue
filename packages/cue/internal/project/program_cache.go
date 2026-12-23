package project

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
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

type ProgramCacheStats struct {
	DryHits                int   `json:"dry_hits"`
	DryMisses              int   `json:"dry_misses"`
	VerifiedBytes          int64 `json:"verified_bytes"`
	DrySourceDecodedFrames int64 `json:"dry_source_decoded_frames"`
}

type programCache struct {
	root    *os.Root
	version string
	stats   ProgramCacheStats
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
	Key       string `json:"key"`
	WAVDigest string `json:"wav_digest"`
	Frames    int64  `json:"frames"`
}

func readDryCacheRecord(root *os.Root, key string) (dryCacheRecord, error) {
	file, err := openStoredFile(root, key+".json")
	if err != nil {
		return dryCacheRecord{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1025))
	if err != nil {
		return dryCacheRecord{}, err
	}
	var record dryCacheRecord
	if len(data) > 1024 || json.Unmarshal(data, &record) != nil || record.Key != key ||
		!validMediaDigest(record.WAVDigest) || record.Frames <= 0 || record.Frames > media.MaxStereoWAVFrames {
		return dryCacheRecord{}, errors.New("invalid dry chapter cache record")
	}
	return record, nil
}

func (r dryCacheRecord) bytes() int64 { return r.Frames * media.StereoFrameBytes }

func (r dryCacheRecord) openPCM(root *os.Root) (*os.File, error) {
	file, err := openStoredFile(root, r.Key+".pcm")
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || info.Size() != r.bytes() {
		file.Close()
		return nil, errors.New("dry chapter PCM has the wrong size")
	}
	return file, nil
}

func (r dryCacheRecord) verifyPCM(file *os.File) bool {
	hash := sha256.New()
	err := media.WriteStereoWAV(hash, r.Frames, file)
	return err == nil && fmt.Sprintf("%x", hash.Sum(nil)) == r.WAVDigest
}

func (c *programCache) lookup(key string, pcmFrames int64, check func() error) (media.Audio, string) {
	record, err := readDryCacheRecord(c.root, key)
	if err != nil || pcmFrames != 0 && record.Frames != pcmFrames {
		return media.Audio{}, ""
	}
	file, err := record.openPCM(c.root)
	if err != nil {
		return media.Audio{}, ""
	}
	defer file.Close()
	var audio media.Audio
	if pcmFrames != 0 {
		audio, err = media.ReadStereoPCM(file, pcmFrames, func(int64) error { return nil }, check)
		if err != nil {
			return media.Audio{}, ""
		}
		actual, err := audio.WAVDigest(check)
		if err != nil || actual != record.WAVDigest {
			return media.Audio{}, ""
		}
	} else if !record.verifyPCM(file) {
		return media.Audio{}, ""
	}
	c.stats.DryHits++
	c.stats.VerifiedBytes += record.bytes()
	return audio, record.WAVDigest
}

func (c *programCache) store(key, digest string, audio media.Audio) {
	record := dryCacheRecord{Key: key, WAVDigest: digest, Frames: audio.Frames()}
	// The record supplies the expected digest even if the PCM is lost or a
	// writer stops before publishing it. Each file is replaced atomically.
	if err := c.replace(key+".json", func(f *os.File) error {
		return json.NewEncoder(f).Encode(record)
	}); err == nil {
		_ = c.replace(key+".pcm", func(f *os.File) error { return audio.WritePCM(f) })
	}
}

func (c *programCache) replace(name string, write func(*os.File) error) error {
	if err := checkCacheFile(c.root, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	stage := "stage-" + rand.Text()
	file, err := c.root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer c.root.Remove(stage)
	if err := errors.Join(write(file), file.Close()); err != nil {
		return err
	}
	return c.root.Rename(stage, name)
}

// A zero pcmFrames requests the verified digest alone. Integrated chapters
// also need their PCM for assembly, while layered chapters use a saved mix.
func (c *programCache) dryAudio(inputs any, decodedFrames, pcmFrames int64, check func() error,
	build func() (media.Audio, error)) (audio media.Audio, digest string, hit bool, err error) {
	var key string
	if c != nil && c.root != nil {
		key = fingerprint(programDryRendererVersion, []byte(c.version), inputs)
		if audio, digest = c.lookup(key, pcmFrames, check); digest != "" {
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
		if err == nil && key != "" {
			c.store(key, digest, audio)
		}
	}
	return audio, digest, false, err
}

type ProgramCacheEntry struct {
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes,omitempty"`
	Integrity string `json:"integrity,omitempty"`
}

type ProgramCacheReport struct {
	Identity
	Entries       []ProgramCacheEntry `json:"entries"`
	VerifiedBytes int64               `json:"verified_bytes"`
}

func (p *Project) ProgramCacheReport(verify, clear bool) (ProgramCacheReport, error) {
	report := ProgramCacheReport{Entries: []ProgramCacheEntry{}}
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
	keys := make(map[string]struct{})
	for _, file := range files {
		if key := cacheFileKey(file.Name()); key != "" {
			keys[key] = struct{}{}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		entry := inspectDryCacheEntry(root, key, verify)
		if entry.Integrity == "verified" {
			report.VerifiedBytes += entry.Bytes
		}
		report.Entries = append(report.Entries, entry)
	}
	return report, nil
}

func inspectDryCacheEntry(root *os.Root, key string, verify bool) ProgramCacheEntry {
	entry := ProgramCacheEntry{Path: filepath.Join(metadataDir, programCacheDir, key+".pcm")}
	record, err := readDryCacheRecord(root, key)
	if err == nil {
		entry.Bytes = record.bytes()
	}
	if !verify {
		return entry
	}
	entry.Integrity = "corrupt"
	if err != nil {
		return entry
	}
	file, err := record.openPCM(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		entry.Integrity = "missing"
	case err == nil:
		defer file.Close()
		if record.verifyPCM(file) {
			entry.Integrity = "verified"
		}
	}
	return entry
}

func cacheFileKey(name string) string {
	key, ext, _ := strings.Cut(name, ".")
	if (ext == "json" || ext == "pcm") && validMediaDigest(key) {
		return key
	}
	return ""
}

func clearProgramCache(root *os.Root, files []fs.DirEntry) error {
	for _, file := range files {
		name := file.Name()
		temp, staged := strings.CutPrefix(name, "stage-")
		staged = staged && len(temp) == 26 && strings.Trim(temp, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
		if cacheFileKey(name) == "" && !staged {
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
