package project

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	AlignmentPrefix  = "alignment:"
	TimingEstimated  = "estimated"
	TimingExplicit   = "explicit"
	transcriptSchema = `
CREATE TABLE IF NOT EXISTS transcript_alignments (
	position INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	take_id TEXT NOT NULL REFERENCES recording_takes(id),
	scene_revision TEXT NOT NULL REFERENCES content_revisions(revision),
	body TEXT NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS transcript_alignments_latest ON transcript_alignments (take_id, scene_revision, position DESC);`
)

var (
	ErrTranscriptFile    = errors.New("cannot read transcript file")
	ErrInvalidTranscript = errors.New("invalid transcript")
	ErrTranscriptDigest  = errors.New("transcript digest does not identify the selected take")
	ErrTranscriptRange   = errors.New("transcript segment is out of order, overlaps an earlier segment, or falls outside the take")
	ErrAlignmentMissing  = errors.New("alignment is not in the catalog")
)

type TranscriptSegment struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

type transcriptInput struct {
	AudioSHA256 string              `json:"audio_sha256"`
	Segments    []TranscriptSegment `json:"segments"`
	Cues        *[]Cue              `json:"script_cues,omitempty"`
}

type Alignment struct {
	Ref           string                 `json:"ref"`
	Take          string                 `json:"take"`
	Scene         string                 `json:"-"`
	AudioSHA256   string                 `json:"audio_sha256"`
	Segments      []TranscriptSegment    `json:"segments"`
	Matches       []TranscriptMatch      `json:"matches"`
	UnmatchedText []string               `json:"unmatched_text"`
	Differences   []TranscriptDifference `json:"-"`
}

type TranscriptRange struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

type TranscriptMatch struct {
	Cue        string `json:"cue"`
	Voice      string `json:"voice"`
	ScriptText string `json:"script_text"`
	Timing     string `json:"timing"`
	*TranscriptRange
	speechMS, sharedMS int64
}

type TranscriptDifference struct {
	Kind           string          `json:"kind"`
	Cue            string          `json:"cue"`
	Voice          string          `json:"voice"`
	ScriptText     string          `json:"script_text"`
	TranscriptText string          `json:"transcript_text"`
	Window         TranscriptRange `json:"-"`
	Evidence       TranscriptRange `json:"-"`
}

func readTranscript(path string) (transcriptInput, error) {
	body, err := readRegularFile(path)
	if err != nil {
		return transcriptInput{}, sceneProblem(ErrTranscriptFile, path, err.Error())
	}
	input, err := decodeTranscript(body)
	if err != nil {
		return transcriptInput{}, sceneProblem(ErrInvalidTranscript, path, err.Error())
	}
	return input, nil
}

func decodeTranscript(body []byte) (transcriptInput, error) {
	var input transcriptInput
	if !utf8.Valid(body) {
		return input, errors.New("use UTF-8 JSON")
	}
	var segments []json.RawMessage
	if err := requiredJSONFields(body, map[string]any{"audio_sha256": &input.AudioSHA256, "segments": &segments}); err != nil {
		return input, err
	}
	input.Segments = make([]TranscriptSegment, len(segments))
	for i := range segments {
		segment := &input.Segments[i]
		if err := requiredJSONFields(segments[i], map[string]any{"start_ms": &segment.StartMS, "end_ms": &segment.EndMS, "text": &segment.Text}); err != nil {
			return input, fmt.Errorf("segment %d: %w", i+1, err)
		}
	}
	return input, nil
}

// Require each field exactly once so a later key cannot replace a time or digest.
func requiredJSONFields(body []byte, fields map[string]any) error {
	return decodeJSONFields(body, fields, nil)
}

func decodeJSONFields(body []byte, fields, optional map[string]any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return errors.New("expected a JSON object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name, _ := key.(string)
		dest, ok := fields[name]
		if !ok {
			dest, ok = optional[name]
		}
		if !ok {
			return fmt.Errorf("unexpected or repeated field %q", name)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
		if string(value) == "null" || json.Unmarshal(value, dest) != nil {
			return fmt.Errorf("invalid value for %q", name)
		}
		delete(fields, name)
		delete(optional, name)
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return errors.New("expected the end of the JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("supply one complete JSON object")
	}
	if len(fields) != 0 {
		return fmt.Errorf("missing required fields %s", strings.Join(slices.Sorted(maps.Keys(fields)), ", "))
	}
	return nil
}

func validateTranscriptSegments(take Take, segments []TranscriptSegment) error {
	var previousEnd int64
	for i, segment := range segments {
		if segment.StartMS < previousEnd || segment.EndMS <= segment.StartMS || segment.EndMS > take.DurationMS ||
			!playableTranscriptRange(take, TranscriptRange{segment.StartMS, segment.EndMS}) {
			return sceneProblem(ErrTranscriptRange, take.Ref, fmt.Sprintf("check segment %d", i+1))
		}
		previousEnd = segment.EndMS
	}
	return nil
}

func (p *Project) ImportTranscript(path, takeID string) (Identity, string, error) {
	input, err := readTranscript(path)
	if err != nil {
		return Identity{}, "", err
	}
	_, take, err := p.ShowTake(TakePrefix + takeID)
	if err != nil {
		return Identity{}, "", err
	}
	if take.Job != performanceJob {
		return Identity{}, "", sceneProblem(ErrRecordingJob, take.Ref, "import dialogue transcripts for performance takes")
	}
	if input.AudioSHA256 != take.Digest {
		return Identity{}, "", sceneProblem(ErrTranscriptDigest, take.Ref, "use the original audio_sha256")
	}
	if err := validateTranscriptSegments(take, input.Segments); err != nil {
		return Identity{}, "", err
	}
	if err := p.verifyOriginal(take); err != nil {
		return Identity{}, "", sceneProblem(ErrReviewSource, take.Ref, err.Error())
	}
	body, err := json.Marshal(input)
	if err != nil {
		return Identity{}, "", err
	}

	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, "", err
	}
	if tx == nil {
		return Identity{}, "", ErrTakeMissing
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, "", err
	}
	scene, err := tx.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
	if err != nil {
		return Identity{}, "", err
	}
	storedID, storedBody, err := tx.currentTranscript(take)
	if err != nil {
		return Identity{}, "", err
	}
	if storedID != "" && storedBody == string(body) {
		return identity, AlignmentPrefix + storedID, nil
	}
	if !tx.hasAlignments {
		if _, err := tx.Exec(transcriptSchema); err != nil {
			return Identity{}, "", err
		}
	}

	id := rand.Text()
	if _, err := tx.Exec(`INSERT INTO transcript_alignments (id, take_id, scene_revision, body) VALUES (?, ?, ?, ?)`,
		id, takeID, scene.revision, string(body)); err != nil {
		return Identity{}, "", err
	}
	return identity, AlignmentPrefix + id, tx.Commit()
}

func (c *catalogTx) currentTranscript(take Take) (id, body string, err error) {
	if !c.hasAlignments {
		return "", "", nil
	}
	scene, err := c.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
	if err != nil {
		return "", "", err
	}
	return c.transcriptAt(take, scene.revision)
}

func (c *catalogTx) transcriptAt(take Take, revision string) (id, body string, err error) {
	if !c.hasAlignments {
		return "", "", nil
	}
	err = c.QueryRow(`SELECT id, body FROM transcript_alignments WHERE take_id = ? AND scene_revision = ?
		ORDER BY position DESC LIMIT 1`, strings.TrimPrefix(take.Ref, TakePrefix), revision).Scan(&id, &body)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, body, err
}

func (p *Project) ShowAlignment(ref string) (Identity, Alignment, error) {
	id := strings.TrimPrefix(ref, AlignmentPrefix)
	missing := sceneProblem(ErrAlignmentMissing, ref, "use the reference for an imported transcript")
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, Alignment{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	if tx == nil || !tx.hasAlignments {
		return Identity{}, Alignment{}, missing
	}
	var takeID, body string
	var stored storedScene
	err = tx.QueryRow(`SELECT a.take_id, a.body, d.script FROM transcript_alignments AS a
		JOIN recording_takes AS t ON t.id = a.take_id
		JOIN scene_documents AS d ON d.scene_id = t.scene_id AND d.revision = a.scene_revision
		WHERE a.id = ?`, id).Scan(&takeID, &body, &stored.script)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, Alignment{}, missing
	}
	if err != nil {
		return Identity{}, Alignment{}, err
	}
	take, err := tx.take(takeID)
	if err != nil {
		return Identity{}, Alignment{}, err
	}
	scene, err := stored.document()
	if err != nil {
		return Identity{}, Alignment{}, err
	}
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, Alignment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, Alignment{}, err
	}
	alignment, err := buildAlignment(take, scene, id, body)
	return identity, alignment, err
}

type TranscriptReview struct {
	Identity
	Alignment
	PronunciationChecks []PronunciationCheck
}

func (p *Project) ReviewTranscript(ref string) (TranscriptReview, error) {
	var review TranscriptReview
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return review, err
	}
	if tx != nil {
		defer tx.close()
	}
	take, err := tx.requireTake(ref)
	if err != nil {
		return review, err
	}
	var scene Scene
	var id, body string
	if take.Job == performanceJob {
		stored, err := tx.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
		if err != nil {
			return review, err
		}
		scene, err = stored.document()
		if err != nil {
			return review, err
		}
		id, body, err = tx.transcriptAt(take, stored.revision)
		if err != nil {
			return review, err
		}
	}
	review.Identity, err = tx.identity(p.initial)
	if err != nil {
		return review, err
	}
	if scene.Ref != "" {
		view := Inspection{Identity: review.Identity, tx: tx, project: p}
		review.PronunciationChecks, err = view.PronunciationChecks(scene.Ref)
		if err != nil {
			return review, err
		}
	}
	if err := tx.Commit(); err != nil {
		return review, err
	}
	review.Alignment, err = buildAlignment(take, scene, id, body)
	return review, err
}

func buildAlignment(take Take, scene Scene, id, body string) (Alignment, error) {
	alignment, err := loadAlignment(take, scene, id, body)
	if err == nil && id != "" {
		alignment.matchWords(take)
	}
	return alignment, err
}

func loadAlignment(take Take, scene Scene, id, body string) (Alignment, error) {
	alignment := Alignment{Take: take.Ref, Scene: take.Scene, AudioSHA256: take.Digest, Matches: []TranscriptMatch{},
		UnmatchedText: []string{}, Differences: []TranscriptDifference{}}
	var input transcriptInput
	if id != "" {
		if err := json.Unmarshal([]byte(body), &input); err != nil {
			return Alignment{}, err
		}
		if input.AudioSHA256 != take.Digest {
			return Alignment{}, sceneProblem(ErrTranscriptDigest, take.Ref, "the stored transcript has a different audio identity")
		}
		alignment.Ref, alignment.Segments = AlignmentPrefix+id, input.Segments
	}
	for _, cue := range scene.Cues {
		if cue.Kind == "dialogue" {
			alignment.Matches = append(alignment.Matches, TranscriptMatch{
				Cue: cue.ID, Voice: cue.Voice, ScriptText: cue.Text, Timing: "untimed",
			})
		}
	}
	return alignment, nil
}
