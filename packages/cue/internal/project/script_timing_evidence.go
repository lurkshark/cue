package project

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

const (
	marksPrefix       = "take-marks:"
	transcriptsPrefix = "take-transcripts:"
)

func (r *ChangeRun) observeEvidenceAudio(take Take) {
	asset := assetForTake(take)
	if r.audioStages[asset.name()] == "" {
		r.observeAudio(asset)
	}
}

func (c *catalogTx) takeMarks(ref string) ([]TakeMark, error) {
	marks := []TakeMark{}
	if !c.hasTakeMarks {
		return marks, nil
	}
	rows, err := c.Query(`SELECT name, digest, start_ms, end_ms FROM take_marks WHERE take_id = ? ORDER BY name`,
		strings.TrimPrefix(ref, TakePrefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		mark := TakeMark{Take: ref}
		if err := rows.Scan(&mark.Name, &mark.Digest, &mark.StartMS, &mark.EndMS); err != nil {
			return nil, err
		}
		marks = append(marks, mark)
	}
	return marks, rows.Err()
}

func (r *ChangeRun) Marks(take Take, base bool) ([]TakeMark, error) {
	if err := r.observe(marksPrefix + take.Ref); err != nil {
		return nil, err
	}
	marks, err := r.base.tx.takeMarks(take.Ref)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]TakeMark, len(marks))
	for _, mark := range marks {
		if mark.Digest == take.Digest {
			byName[mark.Name] = mark
		}
	}
	if !base {
		maps.Copy(byName, r.work.edits.takeMarks[take.Ref])
	}
	marks = marks[:0]
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		marks = append(marks, byName[name])
	}
	return marks, nil
}

func (r *ChangeRun) SetMark(take Take, name string, start, end int64) (TakeMark, error) {
	mark := TakeMark{Take: take.Ref, Name: name, Digest: take.Digest, StartMS: start, EndMS: end}
	if !catalogID.MatchString(name) || start < 0 || end < start || end > take.DurationMS ||
		media.FrameAtMS(start, take.SampleRate) >= take.Frames ||
		start < end && !playableTranscriptRange(take, TranscriptRange{start, end}) {
		return TakeMark{}, sceneProblem(ErrInvalidMark, name, "supply a bare name and ordered whole-millisecond bounds in the original take")
	}
	if err := r.observe(marksPrefix + take.Ref); err != nil {
		return TakeMark{}, err
	}
	prior, err := r.base.tx.takeMark(take, name)
	if err != nil {
		return TakeMark{}, err
	}
	if prior != nil && *prior == mark {
		delete(r.work.edits.takeMarks[take.Ref], name)
		return mark, nil
	}
	if r.work.edits.takeMarks == nil {
		r.work.edits.takeMarks = make(map[string]map[string]TakeMark)
	}
	if r.work.edits.takeMarks[take.Ref] == nil {
		r.work.edits.takeMarks[take.Ref] = make(map[string]TakeMark)
	}
	r.work.edits.takeMarks[take.Ref][name] = mark
	if scene, ok := strings.CutPrefix(take.Scene, ScenePrefix); ok {
		r.work.rememberCueID(scene, name)
	}
	r.observeEvidenceAudio(take)
	return mark, nil
}

type stagedTranscript struct {
	Take string `json:"take"`
	ID   string `json:"id"`
	Body string `json:"body"`
}

type storedTranscript struct {
	stagedTranscript
	revision string
	script   string
}

type ScriptTranscript struct {
	Take        string                       `json:"take"`
	Words       []TranscriptSegment          `json:"words"`
	Matches     []ScriptTranscriptMatch      `json:"matches"`
	Differences []ScriptTranscriptDifference `json:"differences"`
}

type ScriptTranscriptMatch struct {
	Scene string `json:"scene"`
	TranscriptMatch
}

type ScriptTranscriptDifference struct {
	TranscriptDifference
	TranscriptRange
	Timing string `json:"timing"`
}

func (c *catalogTx) takeTranscripts(ref string) ([]storedTranscript, error) {
	if !c.hasAlignments {
		return nil, nil
	}
	rows, err := c.Query(`SELECT a.id, a.body, a.scene_revision, COALESCE(d.script, '')
		FROM transcript_alignments a JOIN recording_takes t ON t.id = a.take_id
		LEFT JOIN scene_documents d ON d.scene_id = t.scene_id AND d.revision = a.scene_revision
		WHERE a.take_id = ? ORDER BY a.position`, strings.TrimPrefix(ref, TakePrefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var transcripts []storedTranscript
	for rows.Next() {
		record := storedTranscript{stagedTranscript: stagedTranscript{Take: ref}}
		if err := rows.Scan(&record.ID, &record.Body, &record.revision, &record.script); err != nil {
			return nil, err
		}
		transcripts = append(transcripts, record)
	}
	return transcripts, rows.Err()
}

func (r *ChangeRun) transcripts(take Take, base bool) ([]storedTranscript, error) {
	if err := r.observe(transcriptsPrefix + take.Ref); err != nil {
		return nil, err
	}
	records, err := r.base.tx.takeTranscripts(take.Ref)
	if err != nil {
		return nil, err
	}
	if !base {
		for _, item := range r.work.edits.takeTranscripts {
			if item.Take == take.Ref {
				records = append(records, storedTranscript{stagedTranscript: item})
			}
		}
	}
	return records, nil
}

func (r *ChangeRun) SetTranscript(take Take, data []byte) error {
	if take.Job != performanceJob {
		return sceneProblem(ErrRecordingJob, take.Ref, "attach dialogue transcripts to performance takes")
	}
	input, err := parseScriptTranscript(data)
	if err != nil {
		return sceneProblem(ErrInvalidTranscript, take.Ref, err.Error())
	}
	if err := validateTranscriptSegments(take, input.Segments); err != nil {
		return err
	}
	scene, err := r.Scene(take.Scene, false, true)
	if err != nil {
		return err
	}
	input.AudioSHA256, input.Cues = take.Digest, new(append([]Cue{}, scene.dialogueCues()...))
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	prior, err := r.transcripts(take, false)
	if err != nil {
		return err
	}
	if len(prior) != 0 && prior[len(prior)-1].Body == string(body) {
		return nil
	}
	r.work.edits.takeTranscripts = append(r.work.edits.takeTranscripts, stagedTranscript{Take: take.Ref, ID: rand.Text(), Body: string(body)})
	r.observeEvidenceAudio(take)
	return nil
}

func parseScriptTranscript(body []byte) (transcriptInput, error) {
	var input transcriptInput
	var raw []json.RawMessage
	if err := requiredJSONFields(body, map[string]any{"segments": &raw}); err != nil {
		return input, err
	}
	input.Segments = make([]TranscriptSegment, len(raw))
	for i, item := range raw {
		segment := &input.Segments[i]
		if err := requiredJSONFields(item, map[string]any{"start_ms": &segment.StartMS, "end_ms": &segment.EndMS, "text": &segment.Text}); err != nil {
			return input, fmt.Errorf("segment %d: %w", i+1, err)
		}
	}
	return input, nil
}

func (record storedTranscript) alignment(take Take) (Alignment, error) {
	scene := Scene{}
	if record.script != "" {
		stored := storedScene{script: sql.NullString{String: record.script, Valid: true}}
		var err error
		scene, err = stored.document()
		if err != nil {
			return Alignment{}, err
		}
	}
	var input transcriptInput
	if err := json.Unmarshal([]byte(record.Body), &input); err != nil {
		return Alignment{}, err
	}
	if input.Cues != nil {
		scene.Cues = *input.Cues
	}
	return loadAlignment(take, scene, record.ID, record.Body)
}

func (r *ChangeRun) TakeTranscripts(take Take, base bool) ([]ScriptTranscript, error) {
	records, err := r.transcripts(take, base)
	if err != nil {
		return nil, err
	}
	result := make([]ScriptTranscript, 0, len(records))
	for _, record := range records {
		alignment, err := record.alignment(take)
		if err != nil {
			return nil, err
		}
		pairs, scripted, heard := alignment.alignedWords()
		alignment.estimateCueTimes(take, pairs)
		alignment.recordDifferences(take, pairs, scripted, heard)
		transcript := ScriptTranscript{Take: take.Ref, Words: make([]TranscriptSegment, 0, len(heard)),
			Matches:     make([]ScriptTranscriptMatch, 0, len(alignment.Matches)),
			Differences: make([]ScriptTranscriptDifference, 0, len(alignment.Differences))}
		for _, word := range heard {
			segment := alignment.Segments[word.group]
			transcript.Words = append(transcript.Words, TranscriptSegment{word.span.StartMS, word.span.EndMS, segment.Text[word.first:word.end]})
		}
		for _, match := range alignment.Matches {
			transcript.Matches = append(transcript.Matches, ScriptTranscriptMatch{Scene: take.Scene, TranscriptMatch: match})
		}
		for _, difference := range alignment.Differences {
			transcript.Differences = append(transcript.Differences, ScriptTranscriptDifference{difference, difference.Evidence, TimingEstimated})
		}
		result = append(result, transcript)
	}
	return result, nil
}

func (c *catalogTx) evidenceVersion(ref string) (string, error) {
	if take, ok := strings.CutPrefix(ref, marksPrefix); ok {
		marks, err := c.takeMarks(take)
		if err != nil {
			return "", err
		}
		body, err := json.Marshal(marks)
		return byteDigest(body), err
	}
	take := strings.TrimPrefix(ref, transcriptsPrefix)
	if !c.hasAlignments {
		return "", nil
	}
	var id string
	err := c.QueryRow(`SELECT COALESCE((SELECT id FROM transcript_alignments
		WHERE take_id = ? ORDER BY position DESC LIMIT 1), '')`, strings.TrimPrefix(take, TakePrefix)).Scan(&id)
	return id, err
}

func (e savedEdits) writeTimingEvidence(tx *catalogTx) error {
	for _, mark := range e.TakeMarks {
		if err := tx.saveTakeMark(mark); err != nil {
			return err
		}
	}
	for _, item := range e.TakeTranscripts {
		if !tx.hasAlignments {
			if _, err := tx.Exec(transcriptSchema); err != nil {
				return err
			}
			tx.hasAlignments = true
		}
		take, err := tx.requireTake(item.Take)
		if err != nil {
			return err
		}
		scene, err := tx.scene(strings.TrimPrefix(take.Scene, ScenePrefix))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO transcript_alignments (id, take_id, scene_revision, body) VALUES (?, ?, ?, ?)`,
			item.ID, strings.TrimPrefix(item.Take, TakePrefix), scene.revision, item.Body); err != nil {
			return err
		}
	}
	return nil
}
