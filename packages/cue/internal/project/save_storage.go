package project

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

const storageMembersSchema = `
CREATE TABLE IF NOT EXISTS storage_members (
	name TEXT PRIMARY KEY,
	digest TEXT NOT NULL,
	bytes INTEGER NOT NULL CHECK (bytes >= 0)
) STRICT;`

type storedAudio struct {
	name, digest string
	bytes        int64
}

type savedStorage struct {
	Parent, Local []storedAudio
}

func (s *savedStorage) addPublished(ctx context.Context, child *Project, names []string) error {
	for _, name := range names {
		digest, size, err := readStorageDigest(child.metadata, name, ctx.Err)
		if err != nil {
			return err
		}
		s.Local = append(s.Local, storedAudio{name, digest, size})
	}
	return nil
}

func (s *savedStorage) retain(ctx context.Context, parent, child *Project) error {
	family, err := parent.storageFamily()
	if err != nil {
		return err
	}
	if family != parent {
		defer family.Close()
	}
	if err := family.metadata.Mkdir(storageDirectory, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	store, err := openStorageDirectory(family.metadata, storageDirectory)
	if err != nil {
		return err
	}
	defer store.Close()
	retained := make(map[string]int64)
	for _, audio := range s.Local {
		if size, ok := retained[audio.digest]; ok && size == audio.bytes {
			continue
		}
		if err := retainStorageObject(ctx, store, child, audio); err != nil {
			return sceneProblem(ErrStorageObject, storageObjectPath(audio.digest), err.Error())
		}
		retained[audio.digest] = audio.bytes
	}
	if err := child.recordStorageMembers(ctx, s.Local); err != nil {
		return err
	}
	return parent.recordStorageMembers(ctx, s.Parent)
}

func retainStorageObject(ctx context.Context, store *os.Root, child *Project, audio storedAudio) error {
	verify := func() error {
		digest, size, err := readStorageDigest(store, audio.digest, ctx.Err)
		if err == nil && (digest != audio.digest || size != audio.bytes) {
			err = errors.New("recovery bytes differ from the recorded digest or size")
		}
		return err
	}
	if err := verify(); !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	input, err := child.openStoredMedia(audio.name)
	if err != nil {
		return err
	}
	defer input.Close()
	stage := "stage-" + rand.Text()
	size, err := stageStorageMedia(ctx, store, stage, input, audio.digest)
	if err != nil {
		return err
	}
	defer store.Remove(stage)
	if size != audio.bytes {
		return errors.New("recovery bytes differ from the recorded size")
	}
	// Only the first save publishes the object. A concurrent save must
	// verify the winner before recording membership.
	if err := store.Link(stage, audio.digest); errors.Is(err, fs.ErrExist) {
		return verify()
	} else if err != nil {
		return err
	}
	return syncMediaDirectory(store)
}

// A clone gives each path its own inode while supported filesystems can share
// the audio blocks. The streamed fallback preserves the same verification.
func stageStorageMedia(ctx context.Context, root *os.Root, name string, source *os.File, digest string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var size int64
	check := func(input *os.File, out io.Writer) error {
		actual, n, err := storageDigest(input, out, ctx.Err)
		size = n
		if err == nil && actual != digest {
			err = errors.New("retained bytes differ from the recorded digest")
		}
		return err
	}
	cloned, err := cloneStorageMedia(root, name, source)
	if err != nil {
		return 0, err
	}
	if !cloned {
		err := stageMediaFile(root, name, func(out *os.File) error { return check(source, out) })
		return size, err
	}
	file, err := openStoredFile(root, name)
	if err != nil {
		return 0, errors.Join(err, root.Remove(name))
	}
	err = check(file, nil)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return 0, errors.Join(err, root.Remove(name))
	}
	return size, nil
}

func (p *Project) recordStorageMembers(ctx context.Context, audio []storedAudio) error {
	if len(audio) == 0 {
		return nil
	}
	tx, err := p.beginCatalogContext(ctx, catalogWrite)
	if err != nil {
		return err
	}
	if tx == nil {
		return errors.New("catalog disappeared while recording storage membership")
	}
	defer tx.close()
	if _, err := tx.Exec(storageMembersSchema); err != nil {
		return err
	}
	for _, member := range audio {
		if _, err := tx.Exec(`INSERT INTO storage_members (name, digest, bytes) VALUES (?, ?, ?)
			ON CONFLICT(name) DO NOTHING`, member.name, member.digest, member.bytes); err != nil {
			return err
		}
		var digest string
		var size int64
		if err := tx.QueryRow(`SELECT digest, bytes FROM storage_members WHERE name = ?`, member.name).Scan(&digest, &size); err != nil {
			return err
		}
		if digest != member.digest || size != member.bytes {
			return fmt.Errorf("storage member %q conflicts with recorded audio", member.name)
		}
	}
	return tx.Commit()
}

func copyStorageBytes(input *os.File, out io.Writer, audio storedAudio, check func() error) error {
	digest, size, err := storageDigest(input, out, check)
	if err == nil && (digest != audio.digest || size != audio.bytes) {
		return errors.New("audio bytes differ from the recorded digest or size")
	}
	return err
}
