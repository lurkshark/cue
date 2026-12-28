package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/lurkshark/cue/packages/store"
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
		digest, size, err := store.Measure(child.metadata, name, ctx.Err)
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
	shared, err := store.OpenDirectory(family.metadata, storageDirectory)
	if err != nil {
		return err
	}
	defer shared.Close()
	retained := make(map[string]int64)
	for _, audio := range s.Local {
		if size, ok := retained[audio.digest]; ok && size == audio.bytes {
			continue
		}
		if err := retainStorageObject(ctx, shared, child, audio); err != nil {
			return sceneProblem(ErrStorageObject, storageObjectPath(audio.digest), err.Error())
		}
		retained[audio.digest] = audio.bytes
	}
	if err := child.recordStorageMembers(ctx, s.Local); err != nil {
		return err
	}
	return parent.recordStorageMembers(ctx, s.Parent)
}

func retainStorageObject(ctx context.Context, shared *os.Root, child *Project, audio storedAudio) error {
	verify := func() error {
		digest, size, err := store.Measure(shared, audio.digest, ctx.Err)
		if err == nil && (digest != audio.digest || size != audio.bytes) {
			err = errors.New("recovery bytes differ from the recorded digest or size")
		}
		return err
	}
	if err := verify(); !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	size, err := store.Copy(ctx, child.metadata, audio.name, shared, audio.digest, audio.digest)
	if errors.Is(err, fs.ErrNotExist) {
		// Another save may have published the object since the first check.
		if verifyErr := verify(); !errors.Is(verifyErr, fs.ErrNotExist) {
			return verifyErr
		}
	}
	if err != nil {
		return err
	}
	if size != audio.bytes {
		return errors.New("recovery bytes differ from the recorded size")
	}
	return nil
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
