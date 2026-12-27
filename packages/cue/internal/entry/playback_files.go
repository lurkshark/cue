package entry

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const playbackLifetime = time.Hour

var playbackName = regexp.MustCompile(`^cue-[0-9a-f]{64}\.wav$`)

// Keep the response size calculation based on encoded audio. Only the final
// page is written, so file playback and inline playback have identical cuts.
func (h audioHandles) savePlayback(wav []byte) (string, *commandError) {
	tmp := h.getenv("TMPDIR")
	if tmp == "" {
		tmp = os.TempDir()
	}
	dirs := []string{cueCacheDir(h.getenv, "playback-files-v1"), filepath.Join(tmp, fmt.Sprintf("cue-playback-files-%d", os.Getuid()))}
	name := fmt.Sprintf("cue-%x.wav", sha256.Sum256(wav))
	now := h.now()
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) || os.MkdirAll(dir, 0700) != nil {
			continue
		}
		if storePlayback(dir, name, wav, now) == nil {
			if h.attach != nil {
				h.attach(wav)
			}
			path := filepath.ToSlash(filepath.Join(dir, name))
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			return (&url.URL{Scheme: "file", Path: path}).String(), nil
		}
	}
	return "", &commandError{Code: "PLAYBACK_STORE_FAILED", Message: "Cue could not save the playback WAV.", Hint: "Set XDG_CACHE_HOME to an absolute writable directory and retry."}
}

func storePlayback(dir, name string, wav []byte, now time.Time) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || !ownedPlaybackDir(info) {
		return os.ErrPermission
	}
	// Serialize expiration with publication. A concurrent reader sees either
	// complete version, even when a previously cached file needs repair.
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := lockPlaybackDir(d); err != nil {
		return err
	}
	// Keep a second link as proof of ownership. A user export into this
	// directory must survive cleanup even if its name resembles a cache key.
	path := filepath.Join(dir, name)
	if existing, err := os.Lstat(path); err == nil {
		if !managedPlayback(path, existing) {
			return os.ErrExist
		}
		if existing.ModTime().After(now) {
			now = existing.ModTime()
		}
	}
	file, err := os.CreateTemp(dir, ".playing-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(wav)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := os.Chtimes(file.Name(), now, now); err != nil {
		return err
	}
	lease := file.Name() + ".lease"
	if err := os.Link(file.Name(), lease); err != nil {
		return err
	}
	defer os.Remove(lease)
	if err := os.Rename(lease, path+".lease"); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	entries, _ := d.ReadDir(-1)
	for _, entry := range entries {
		if entry.Name() == name || !playbackName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		old := filepath.Join(dir, entry.Name())
		if err == nil && info.ModTime().Before(now.Add(-playbackLifetime)) && managedPlayback(old, info) {
			if os.Remove(old) == nil {
				os.Remove(old + ".lease")
			}
		}
	}
	return nil
}

func managedPlayback(path string, info os.FileInfo) bool {
	link, err := os.Lstat(path + ".lease")
	return err == nil && info.Mode().IsRegular() && os.SameFile(info, link)
}
