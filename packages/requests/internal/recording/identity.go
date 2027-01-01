package recording

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func (r Request) withIdentity(job string, route Route) Request {
	r.Job, r.Provider, r.Model, r.Supplier = job, route.Provider, route.Model, route.Supplier
	type attachment struct{ Slot, Digest string }
	attachments := make([]attachment, 0, len(r.References))
	for _, ref := range r.References {
		attachments = append(attachments, attachment{ref.Slot, ref.Digest})
	}
	// Frame model inputs unambiguously, even when a prompt contains separators.
	encoded, err := json.Marshal([]any{route.Adapter, r.Provider, r.Model, r.Supplier, r.Prompt, r.Turns, attachments})
	if err != nil {
		panic(err) // All components are strings or slices of string-only records.
	}
	r.Digest = sha256Hex(encoded)
	return r
}

func sha256Hex(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func seedSlot(number int) string { return fmt.Sprintf("@Audio%d", number) }

func (r *Request) addReference(voice Voice, subject, slot string) {
	if voice.Generation != nil {
		clip := *voice.Generation
		if len(clip.WAV) > 0 {
			clip.WAV = slices.Clone(clip.WAV)
			clip.Digest = sha256Hex(clip.WAV)
		}
		if validDigest(clip.Digest) && (len(clip.WAV) > 0 || clip.Duration > 0) {
			r.References = append(r.References, Reference{Slot: slot, Voice: voice.ID, Clip: clip})
			return
		}
	}
	r.Blockers = append(r.Blockers, Blocker{
		Code: MissingGenerationClip, Subject: subject,
		Message: "Supply a permitted generation WAV or its verified digest and duration for " + subject + ".",
	})
}

func validDigest(digest string) bool {
	if len(digest) != 2*sha256.Size || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}
