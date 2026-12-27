package project

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	VoicePrefix = "voice:"
	voiceSchema = `CREATE TABLE IF NOT EXISTS voices (
		position INTEGER PRIMARY KEY,
		id TEXT NOT NULL,
		revision TEXT NOT NULL REFERENCES content_revisions(revision),
		name TEXT NOT NULL,
		direction TEXT NOT NULL,
		character TEXT NOT NULL,
		fish_id TEXT NOT NULL,
		UNIQUE (id, revision)
	) STRICT`
)

var (
	ErrVoiceID      = errors.New("invalid voice ID")
	ErrVoiceMissing = errors.New("voice is not in the catalog")
	ErrVoiceFile    = errors.New("cannot read voice card file")
	ErrInvalidVoice = errors.New("invalid voice card")
	ErrVoiceBase    = errors.New("updating a voice card requires --base")
	ErrStaleVoice   = errors.New("voice card base does not match the current project revision")
)

type VoiceSummary struct {
	Ref           string `json:"ref"`
	VoiceRevision string `json:"voice_revision"`
	Name          string `json:"name"`
}

type Voice struct {
	VoiceSummary
	Direction string `json:"direction"`
	Character string `json:"character,omitempty"`
	FishID    string `json:"fish_id,omitempty"`
}

func (p *Project) ImportVoice(path, id, base string) (Identity, VoiceSummary, error) {
	if !catalogID.MatchString(id) {
		return Identity{}, VoiceSummary{}, fmt.Errorf("%w %q", ErrVoiceID, id)
	}
	voice, err := readVoiceCard(path)
	if err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	voice.Ref = VoicePrefix + id

	tx, err := p.beginCatalog(catalogWrite)
	if err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	if tx == nil {
		// Reject a stale base before creating the catalog in an empty project.
		if err := checkVoiceBase(base, p.initial.Revision); err != nil {
			return Identity{}, VoiceSummary{}, err
		}
		tx, err = p.beginCatalog(catalogCreate)
		if err != nil {
			return Identity{}, VoiceSummary{}, err
		}
	}
	defer tx.close()
	identity, err := tx.identity(p.initial)
	if err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	if err := checkVoiceBase(base, identity.Revision); err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	stored, err := tx.voice(id)
	switch {
	case err == nil:
		if base == "" {
			return Identity{}, VoiceSummary{}, ErrVoiceBase
		}
		voice.VoiceRevision = stored.VoiceRevision
		if voice == stored {
			return identity, stored.VoiceSummary, nil
		}
	case !errors.Is(err, sql.ErrNoRows):
		return Identity{}, VoiceSummary{}, err
	}

	if err := tx.ensureSchema(); err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	if err := tx.recordRevision(&identity, nil); err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	voice.VoiceRevision = identity.Revision
	if err := tx.saveVoice(id, voice); err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, VoiceSummary{}, err
	}
	return identity, voice.VoiceSummary, nil
}

func (c *catalogTx) saveVoice(id string, voice Voice) error {
	if !c.hasVoices {
		if _, err := c.Exec(voiceSchema); err != nil {
			return err
		}
		c.hasVoices = true
	}
	_, err := c.Exec(`INSERT INTO voices (id, revision, name, direction, character, fish_id)
		VALUES (?, ?, ?, ?, ?, ?)`, id, voice.VoiceRevision, voice.Name, voice.Direction, voice.Character, voice.FishID)
	return err
}

func checkVoiceBase(base, current string) error {
	if base != "" && base != current {
		return fmt.Errorf("%w %s", ErrStaleVoice, current)
	}
	return nil
}

func (p *Project) ShowVoice(ref string) (Identity, VoiceDetails, error) {
	id, ok := strings.CutPrefix(ref, VoicePrefix)
	if !ok || !catalogID.MatchString(id) {
		return Identity{}, VoiceDetails{}, fmt.Errorf("%w in reference %q", ErrVoiceID, ref)
	}
	tx, err := p.beginCatalog(catalogRead)
	if err != nil {
		return Identity{}, VoiceDetails{}, err
	}
	if tx != nil {
		defer tx.close()
	}
	voice, err := tx.requireVoice(id)
	if err != nil {
		return Identity{}, VoiceDetails{}, err
	}
	details := VoiceDetails{Voice: voice}
	details.GenerationReference, err = tx.activeGenerationReference(id)
	if err != nil {
		return Identity{}, VoiceDetails{}, err
	}
	details.GenerationWithdrawals, err = tx.generationWithdrawals(id)
	if err != nil {
		return Identity{}, VoiceDetails{}, err
	}
	identity, err := tx.identity(p.initial)
	return identity, details, err
}

func (c *catalogTx) requireVoice(id string) (Voice, error) {
	if !catalogID.MatchString(id) {
		return Voice{}, fmt.Errorf("%w %q", ErrVoiceID, id)
	}
	voice, err := c.voice(id)
	if errors.Is(err, sql.ErrNoRows) {
		return Voice{}, fmt.Errorf("%w: %s%s", ErrVoiceMissing, VoicePrefix, id)
	}
	return voice, err
}

func (c *catalogTx) voice(id string) (Voice, error) {
	if c == nil || !c.hasVoices {
		return Voice{}, sql.ErrNoRows
	}
	voice := Voice{VoiceSummary: VoiceSummary{Ref: VoicePrefix + id}}
	err := c.QueryRow(`SELECT revision, name, direction, character, fish_id FROM voices
		WHERE id = ? ORDER BY position DESC LIMIT 1`, id).
		Scan(&voice.VoiceRevision, &voice.Name, &voice.Direction, &voice.Character, &voice.FishID)
	return voice, err
}

func (c *catalogTx) voices() ([]VoiceSummary, error) {
	voices := []VoiceSummary{}
	if !c.hasVoices {
		return voices, nil
	}
	rows, err := c.Query(`SELECT v.id, v.revision, v.name
		FROM (SELECT MIN(position) AS first_position, MAX(position) AS current_position FROM voices GROUP BY id) AS card
		JOIN voices AS v ON v.position = card.current_position
		ORDER BY card.first_position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var summary VoiceSummary
		if err := rows.Scan(&id, &summary.VoiceRevision, &summary.Name); err != nil {
			return nil, err
		}
		summary.Ref = VoicePrefix + id
		voices = append(voices, summary)
	}
	return voices, rows.Err()
}

func readVoiceCard(path string) (Voice, error) {
	body, err := readRegularFile(path)
	if err != nil {
		return Voice{}, fmt.Errorf("%w %q: %w", ErrVoiceFile, path, err)
	}
	if !utf8.Valid(body) {
		return Voice{}, fmt.Errorf("%w: the file must be UTF-8", ErrInvalidVoice)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return Voice{}, fmt.Errorf("%w: expected a JSON object", ErrInvalidVoice)
	}
	var voice Voice
	fields := map[string]*string{
		"name": &voice.Name, "direction": &voice.Direction,
		"character": &voice.Character, "fish_id": &voice.FishID,
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return Voice{}, fmt.Errorf("%w: %w", ErrInvalidVoice, err)
		}
		field, _ := key.(string)
		dest, ok := fields[field]
		if !ok {
			return Voice{}, fmt.Errorf("%w: unknown field %q", ErrInvalidVoice, field)
		}
		if dest == nil {
			return Voice{}, fmt.Errorf("%w: duplicate field %q", ErrInvalidVoice, field)
		}
		var value *string
		if err := dec.Decode(&value); err != nil || value == nil {
			return Voice{}, fmt.Errorf("%w: %q must be a string", ErrInvalidVoice, field)
		}
		*dest = *value
		fields[field] = nil
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return Voice{}, fmt.Errorf("%w: expected the end of the JSON object", ErrInvalidVoice)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Voice{}, fmt.Errorf("%w: expected a single JSON object", ErrInvalidVoice)
	}
	if err := voice.validate(); err != nil {
		return Voice{}, err
	}
	return voice, nil
}

func (v Voice) validate() error {
	if strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Direction) == "" {
		return fmt.Errorf("%w: name and direction must be nonblank", ErrInvalidVoice)
	}
	if !utf8.ValidString(v.Name) || !utf8.ValidString(v.Direction) || !utf8.ValidString(v.Character) || !utf8.ValidString(v.FishID) {
		return fmt.Errorf("%w: voice fields must be UTF-8", ErrInvalidVoice)
	}
	return nil
}
