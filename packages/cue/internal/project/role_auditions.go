package project

const roleAuditionsPrefix = "role-auditions:"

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
	return v.tx.legacyRoleAuditions(voice)
}

func (tx *catalogTx) legacyRoleAuditions(voice string) ([]RoleAudition, error) {
	rows, err := tx.Query(`SELECT job_ref, line, spoken_line, direction, state, take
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

func (r *ChangeRun) VoiceAuditions(voice string, base bool) ([]RoleAudition, error) {
	if _, err := r.Voice(voice, base, true); err != nil {
		return nil, err
	}
	if err := r.observe(roleAuditionsPrefix + voice); err != nil {
		return nil, err
	}
	auditions, err := r.base.tx.orderedRoleAuditions(voice, "", r.startedAt.UnixMilli())
	if err != nil || base {
		return auditions, err
	}
	for _, order := range r.orders {
		for _, part := range order.Parts {
			text := part.request.audition.roleText()
			if text != nil && text.Voice == voice {
				auditions = append(auditions, roleAuditionForPart(part, *text))
			}
		}
	}
	return auditions, nil
}

func (tx *catalogTx) roleAuditionsVersion(voice, ownRun string, now int64) (string, error) {
	auditions, err := tx.orderedRoleAuditions(voice, ownRun, now)
	return fingerprint(auditions), err
}

func (tx *catalogTx) orderedRoleAuditions(voice, ownRun string, now int64) ([]RoleAudition, error) {
	auditions, err := tx.legacyRoleAuditions(voice)
	if err != nil {
		return nil, err
	}
	exists, err := tx.hasTable("recording_order_parts")
	if err != nil || !exists {
		return auditions, err
	}
	rows, err := tx.Query(`SELECT p.id, p.request_digest, p.summary, p.inputs, COALESCE(p.attempt_ref, '')
		FROM recording_order_parts p JOIN recording_orders o ON p.order_id = o.id
		WHERE o.project_id = ? AND o.run_id != ? AND json_extract(CAST(p.inputs AS TEXT), '$.Audition.Voice') = ?
		AND json_type(CAST(p.inputs AS TEXT), '$.Audition.Role') = 'object' ORDER BY o.position, p.position`,
		tx.projectID, ownRun, voice)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		part, err := scanOrderPart(rows)
		if err != nil {
			return nil, err
		}
		if part.attemptRef != "" {
			attempt, err := tx.spendAttempt(part.attemptRef)
			if err != nil {
				return nil, err
			}
			if err := tx.applyOrderAttempt(&part, attempt, now); err != nil {
				return nil, err
			}
		}
		auditions = append(auditions, roleAuditionForPart(part, *part.request.audition.roleText()))
	}
	return auditions, rows.Err()
}

func roleAuditionForPart(part OrderPart, text RoleAuditionText) RoleAudition {
	state := part.State
	if state == "reused" {
		state = "recorded"
	}
	return RoleAudition{RoleAuditionText: text, Job: part.ID, State: state, Take: part.Take}
}
