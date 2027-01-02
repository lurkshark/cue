package project

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/lurkshark/cue/packages/store"
)

var ErrPlaybackStore = errors.New("cannot save private playback audio")

const playbackRetention = time.Hour
const playbackHandleLifetime = 7 * 24 * time.Hour

type PlaybackStore struct {
	paths []string
	now   time.Time
}

func NewPlaybackStore(getenv func(string) string, now time.Time) PlaybackStore {
	owner, _ := user.Current()
	cache := getenv("XDG_CACHE_HOME")
	if cache == "" && owner != nil {
		switch runtime.GOOS {
		case "darwin", "ios":
			cache = filepath.Join(owner.HomeDir, "Library", "Caches")
		case "windows":
			cache = getenv("LOCALAPPDATA")
			if cache == "" {
				cache = filepath.Join(owner.HomeDir, "AppData", "Local")
			}
		default:
			cache = filepath.Join(owner.HomeDir, ".cache")
		}
	}
	temp := getenv("TMPDIR")
	if temp == "" {
		if runtime.GOOS == "windows" {
			temp = os.TempDir()
		} else {
			temp = "/tmp"
		}
	}
	var paths []string
	if filepath.IsAbs(cache) {
		paths = append(paths, filepath.Join(cache, "cue-playback-v1"))
	}
	if owner != nil && filepath.IsAbs(temp) {
		key := sha256.Sum256([]byte(owner.Uid + "\x00" + cache))
		paths = append(paths, filepath.Join(temp, fmt.Sprintf("cue-playback-v1-%x", key[:12])))
	}
	return PlaybackStore{paths, now}
}

func privatePlaybackRoot(path string) (*os.Root, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, errors.New("playback directory must be private")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, errors.New("playback directory changed while opening")
	}
	return root, nil
}

func (s PlaybackStore) use(action func(*os.Root) error) error {
	var failures error
	for _, path := range s.paths {
		dir, err := privatePlaybackRoot(path)
		if err == nil {
			err = action(dir)
			dir.Close()
		}
		if err == nil {
			return nil
		}
		failures = errors.Join(failures, err)
	}
	if failures == nil {
		return ErrPlaybackStore
	}
	return fmt.Errorf("%w: %w", ErrPlaybackStore, failures)
}

func byteDigest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (s PlaybackStore) publish(ctx context.Context, wav []byte) (string, error) {
	digest := byteDigest(wav)
	name := "page-" + digest + ".wav"
	var address string
	err := s.use(func(dir *os.Root) error {
		// Serialize refresh, repair and cleanup across Cue processes.
		db, err := openPlaybackLeases(dir)
		if err != nil {
			return err
		}
		defer db.Close()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS pages (digest TEXT PRIMARY KEY, returned_at INTEGER NOT NULL) STRICT"); err != nil {
			return err
		}
		var owned bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pages WHERE digest = ?)", digest).Scan(&owned); err != nil {
			return err
		}
		info, err := dir.Lstat(name)
		if err == nil && !owned && store.Verify(dir, name, digest) != nil {
			return errors.New("playback filename is occupied")
		}
		if err != nil || info.Mode().Perm() != 0o600 || store.Verify(dir, name, digest) != nil {
			if err := writePrivate(dir, name, wav); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO pages VALUES (?, ?) ON CONFLICT (digest)
			DO UPDATE SET returned_at = max(pages.returned_at, excluded.returned_at)`, digest, s.now.UnixMilli()); err != nil {
			return err
		}
		if _, err := s.cleanPages(dir, tx, digest, true); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		address = playbackFileURL(filepath.Join(dir.Name(), name))
		return nil
	})
	return address, err
}

func playbackFileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func openPlaybackLeases(dir *os.Root) (*sql.DB, error) {
	const name = "pages.sqlite"
	file, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		if err := file.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errors.New("playback cache index must be a private regular file")
	}
	return sql.Open("sqlite", playbackFileURL(filepath.Join(dir.Name(), name))+"?mode=rw&_txlock=immediate&_pragma=busy_timeout(3000)")
}

func (s PlaybackStore) cleanPages(dir *os.Root, tx *sql.Tx, current string, removeLeases bool) (int64, error) {
	cutoff := s.now.Add(-playbackRetention).UnixMilli()
	rows, err := tx.Query("SELECT digest FROM pages WHERE returned_at < ? AND digest != ?", cutoff, current)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var expired []string
	for rows.Next() {
		var digest string
		if err := rows.Scan(&digest); err != nil {
			return 0, err
		}
		if validMediaDigest(digest) {
			expired = append(expired, digest)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var freed int64
	for _, digest := range expired {
		bytes, err := removeStorageFile(dir, "page-"+digest+".wav")
		if err != nil {
			return freed, err
		}
		freed += bytes
		if removeLeases {
			if _, err := tx.Exec("DELETE FROM pages WHERE digest = ?", digest); err != nil {
				return freed, err
			}
		}
	}
	return freed, nil
}

func writePrivate(root *os.Root, name string, body []byte) error {
	return store.Replace(root, name, func(file *os.File) error {
		_, err := file.Write(body)
		return err
	})
}

func (s PlaybackStore) saveLoose(h playbackHandle, wav []byte) error {
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return s.use(func(dir *os.Root) error {
		if h.Snapshot != "" {
			if err := writePrivate(dir, h.Snapshot, wav); err != nil {
				return err
			}
		}
		return writePrivate(dir, h.ID+".json", body)
	})
}

func (s PlaybackStore) loadLoose(id string) (playbackHandle, []byte, error) {
	var h playbackHandle
	for _, path := range s.paths {
		dir, err := privatePlaybackRoot(path)
		if err != nil {
			continue
		}
		body, err := dir.ReadFile(id + ".json")
		if err == nil {
			err = json.Unmarshal(body, &h)
		}
		var wav []byte
		if err == nil && h.Snapshot != "" {
			if !validSnapshot(h.Snapshot) {
				err = ErrPlaybackUnavailable
			} else {
				wav, err = dir.ReadFile(h.Snapshot)
			}
		}
		dir.Close()
		if err == nil && h.ID == id && !s.expired(h.Created) {
			return h, wav, nil
		}
	}
	return playbackHandle{}, nil, ErrPlaybackUnavailable
}

func (s PlaybackStore) expired(created time.Time) bool {
	return !s.now.Before(created.Add(playbackHandleLifetime))
}

func (p *Project) savePlaybackSnapshot(audio PreparedPlayback) error {
	name := audio.handle.Snapshot
	if name == "" {
		return nil
	}
	dir, err := privatePlaybackRoot(filepath.Join(p.metadata.Name(), "listening"))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPlaybackStore, err)
	}
	defer dir.Close()
	if info, err := dir.Lstat(name); err == nil && info.Mode().Perm() == 0o600 {
		digest := strings.TrimSuffix(strings.TrimPrefix(name, "script-"), ".wav")
		if store.Verify(dir, name, digest) == nil {
			return nil
		}
	}
	if err := writePrivate(dir, name, audio.snapshot); err != nil {
		return fmt.Errorf("%w: %w", ErrPlaybackStore, err)
	}
	return nil
}

func (p *Project) loadPlaybackSnapshot(name string) ([]byte, error) {
	if !validSnapshot(name) {
		return nil, ErrPlaybackUnavailable
	}
	dir, err := privatePlaybackRoot(filepath.Join(p.metadata.Name(), "listening"))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	defer dir.Close()
	file, err := store.OpenFile(dir, name)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPlaybackUnavailable, err)
	}
	defer file.Close()
	return io.ReadAll(file)
}

func playbackPageArgs(ref string, next int64, options PlaybackOptions) []string {
	args := []string{"listen", ref, "--page", strconv.FormatInt(next, 10)}
	if options.StartMS != nil {
		args = append(args, "--start", strconv.FormatInt(*options.StartMS, 10))
	}
	if options.EndMS != nil {
		args = append(args, "--end", strconv.FormatInt(*options.EndMS, 10))
	}
	if options.Stereo {
		args = append(args, "--stereo")
	}
	return args
}
