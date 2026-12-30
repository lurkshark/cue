package project

const roleAuditionSchema = `
CREATE TABLE IF NOT EXISTS role_auditions (
	position INTEGER PRIMARY KEY,
	job_ref TEXT NOT NULL UNIQUE,
	voice_id TEXT NOT NULL,
	line TEXT NOT NULL,
	spoken_line TEXT NOT NULL,
	direction TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('pending', 'failed', 'playable')),
	take TEXT NOT NULL DEFAULT '',
	archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
	CHECK ((state = 'playable') = (take <> ''))
) STRICT;
CREATE INDEX IF NOT EXISTS role_auditions_by_voice ON role_auditions(voice_id);`

type RoleAudition struct {
	RoleAuditionText
	Job   string `json:"job"`
	State string `json:"state"`
	Take  string `json:"take,omitempty"`
}

func (tx *catalogTx) recordRoleAudition(quote RecordingQuote, job, state, take string) error {
	text := quote.summary.RoleAuditionText
	if text == nil {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO role_auditions (job_ref, voice_id, line, spoken_line, direction, state, take)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, job, text.Voice, text.Line, text.SpokenLine, text.Direction, state, take)
	return err
}

func (tx *catalogTx) updateRoleAudition(job, state, take string) error {
	_, err := tx.Exec(`UPDATE role_auditions SET state = ?, take = ? WHERE job_ref = ? AND archived = 0`, state, take, job)
	return err
}

func (v *Inspection) RoleAuditions(voice string) ([]RoleAudition, error) {
	if _, err := v.Voice(voice); err != nil {
		return nil, err
	}
	rows, err := v.tx.Query(`SELECT job_ref, line, spoken_line, direction, state, take
		FROM role_auditions WHERE voice_id = ? ORDER BY position`, voice)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	auditions := []RoleAudition{}
	for rows.Next() {
		audition := RoleAudition{RoleAuditionText: RoleAuditionText{Voice: voice}}
		if err := rows.Scan(&audition.Job, &audition.Line, &audition.SpokenLine, &audition.Direction, &audition.State, &audition.Take); err != nil {
			return nil, err
		}
		auditions = append(auditions, audition)
	}
	return auditions, rows.Err()
}
