package project

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/store"
)

const (
	deliveryCacheDir        = "delivery-cache"
	deliveryRendererVersion = 1
	maxDeliveryIndex        = 16 << 20
)

type deliveryCache struct {
	root    *os.Root
	project *os.Root
}

func (p *Project) deliveryCache(bypass bool) *deliveryCache {
	cache := &deliveryCache{}
	if !bypass {
		cache.project = p.metadata
		cache.root, _ = store.OpenDirectory(p.metadata, deliveryCacheDir)
	}
	return cache
}

func (c *deliveryCache) close() {
	if c.root != nil {
		c.root.Close()
	}
}

func (c *deliveryCache) ensure() {
	if c.root == nil && c.project != nil {
		err := c.project.Mkdir(deliveryCacheDir, 0o700)
		if err == nil || errors.Is(err, fs.ErrExist) {
			c.root, _ = store.OpenDirectory(c.project, deliveryCacheDir)
		}
	}
}

type deliveryCacheIndex struct {
	Key    string
	Digest string
	Bytes  int64
	Data   json.RawMessage
}

func deliveryKey(kind string, inputs ...any) string {
	return fingerprint(deliveryRendererVersion, kind, inputs)
}

// One atomic replacement publishes both the samples and their index. An open
// descriptor continues to refer to the verified file if a peer replaces it.
func (c *deliveryCache) load(ctx context.Context, key string, size int64, data any) (*os.File, bool) {
	if c.root == nil {
		return nil, false
	}
	file, err := openCacheFile(c.root, key+".part")
	if err != nil {
		return nil, false
	}
	if !verifyDeliveryPart(ctx, file, key, size, data) {
		file.Close()
		return nil, false
	}
	return file, true
}

func verifyDeliveryPart(ctx context.Context, file *os.File, key string, size int64, data any) bool {
	index, ok := readDeliveryIndex(file, key)
	if !ok || index.Bytes != size {
		return false
	}
	digest, err := media.DigestChecked(io.NewSectionReader(file, 0, size), ctx.Err)
	return err == nil && digest == index.Digest && json.Unmarshal(index.Data, data) == nil
}

func readDeliveryIndex(file *os.File, key string) (deliveryCacheIndex, bool) {
	var index deliveryCacheIndex
	info, err := file.Stat()
	const trailerSize = 4 + sha256.Size
	if err != nil || info.Size() <= trailerSize {
		return index, false
	}
	var trailer [trailerSize]byte
	if _, err := file.ReadAt(trailer[:], info.Size()-trailerSize); err != nil {
		return index, false
	}
	indexSize := int64(binary.LittleEndian.Uint32(trailer[:]))
	start := info.Size() - trailerSize - indexSize
	if indexSize <= 0 || indexSize > maxDeliveryIndex || start < 0 {
		return index, false
	}
	body := make([]byte, indexSize)
	if _, err := file.ReadAt(body, start); err != nil || sha256.Sum256(body) != [sha256.Size]byte(trailer[4:]) {
		return index, false
	}
	ok := json.Unmarshal(body, &index) == nil && index.Key == key && index.Bytes == start && validMediaDigest(index.Digest)
	return index, ok
}

func writeDeliveryIndex(w io.Writer, key, digest string, size int64, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	body, err := json.Marshal(deliveryCacheIndex{key, digest, size, raw})
	if err != nil {
		return err
	}
	if len(body) > maxDeliveryIndex {
		return errors.New("delivery cache index exceeds its size limit")
	}
	var trailer [4 + sha256.Size]byte
	binary.LittleEndian.PutUint32(trailer[:], uint32(len(body)))
	checksum := sha256.Sum256(body)
	copy(trailer[4:], checksum[:])
	if _, err := w.Write(body); err != nil {
		return err
	}
	_, err = w.Write(trailer[:])
	return err
}

func (c *deliveryCache) save(ctx context.Context, key string, source io.Reader, size int64, data any) {
	if ctx.Err() != nil {
		return
	}
	c.ensure()
	if c.root == nil {
		return
	}
	_ = store.Replace(c.root, key+".part", func(file *os.File) error {
		hash := sha256.New()
		if size != 0 {
			reader := programCheckedReader{source, ctx.Err}
			if _, err := io.CopyN(io.MultiWriter(file, hash), reader, size); err != nil {
				return err
			}
		}
		return writeDeliveryIndex(file, key, fmt.Sprintf("%x", hash.Sum(nil)), size, data)
	})
}

func newDeliveryWork() ProgramCacheStats {
	return ProgramCacheStats{ReusedRanges: []ProgramCacheRange{}, RecomputedRanges: []ProgramCacheRange{}}
}

func (s *ProgramCacheStats) deliveryRange(scene string, span ReviewSpan, reused bool) {
	if span.StartFrame == span.EndFrame {
		return
	}
	entry := ProgramCacheRange{scene, span}
	if reused {
		s.ReusedRanges = append(s.ReusedRanges, entry)
		s.DryHits++
	} else {
		s.RecomputedRanges = append(s.RecomputedRanges, entry)
		s.DryMisses++
	}
}
