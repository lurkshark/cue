package project

import (
	"math/big"
	"strings"
)

const (
	numberedCuePrefix    = "cue-"
	sceneCueNumberPrefix = "scene-cue-number:"
)

// Compare decimal suffixes without imposing a machine-sized limit on explicit IDs.
func maxCueNumber(current, id string) string {
	digits, ok := strings.CutPrefix(id, numberedCuePrefix)
	if !ok {
		return current
	}
	digits = strings.TrimLeft(digits, "0")
	if len(digits) < len(current) || len(digits) == len(current) && digits <= current {
		return current
	}
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return current
		}
	}
	return digits
}

func (w *WorkingCopy) rememberCueID(scene, id string) {
	current := w.edits.sceneCueNumbers[scene]
	if number := maxCueNumber(current, id); number != current {
		if w.edits.sceneCueNumbers == nil {
			w.edits.sceneCueNumbers = make(map[string]string)
		}
		w.edits.sceneCueNumbers[scene] = number
	}
}

func (r *ChangeRun) screenplayCueNumber(work *WorkingCopy, scene string, cues []screenplayCue) (*big.Int, error) {
	ref := sceneCueNumberPrefix + scene
	if err := r.observe(ref); err != nil {
		return nil, err
	}
	number := r.reads[ref]
	if staged := work.edits.sceneCueNumbers[scene]; staged != "" {
		number = maxCueNumber(number, numberedCuePrefix+staged)
	}
	for _, cue := range cues {
		number = maxCueNumber(number, cue.ID)
	}
	last := new(big.Int)
	if number != "" {
		last.SetString(number, 10)
	}
	return last, nil
}

func (c *catalogTx) sceneCueNumber(scene string) (string, error) {
	if c == nil || !c.hasSceneBook {
		return "", nil
	}
	// Scene documents are append-only. The watermark also preserves IDs that
	// were staged and then removed before their scene document was committed.
	queries := []string{
		`SELECT cue.value ->> '$.id' AS id FROM scene_documents AS d, json_each(d.script, '$.cues') AS cue WHERE d.scene_id = ?1`,
		`SELECT 'cue-' || (script ->> '$.cue_id_watermark') FROM scene_documents WHERE scene_id = ?1`,
	}
	if c.hasRecordings {
		queries = append(queries, `SELECT job FROM recording_takes WHERE scene_id = ?1`)
	}
	if c.hasTakeMarks {
		queries = append(queries, `SELECT m.name FROM take_marks AS m JOIN recording_takes AS t ON m.take_id = t.id WHERE t.scene_id = ?1`)
	}
	if c.hasPlacementMixes {
		queries = append(queries, `SELECT p.value ->> '$.source_anchor.name' FROM scene_placement_mixes AS m,
			json_each(CASE WHEN json_type(m.placements) = 'array' THEN m.placements ELSE m.placements -> '$.Placements' END) AS p
			WHERE m.scene_id = ?1`)
	}
	if exists, err := c.hasScriptMixes(); err != nil {
		return "", err
	} else if exists {
		queries = append(queries, `SELECT p.value ->> '$.source_anchor.name' FROM script_scene_mixes AS m,
			json_each(CAST(m.body AS TEXT), '$.Settings.Placements') AS p WHERE m.scene_id = ?1`,
			`SELECT p.value ->> '$.Layer.UntilLine.name' FROM script_scene_mixes AS m,
			json_each(CAST(m.body AS TEXT), '$.Settings.Placements') AS p WHERE m.scene_id = ?1`)
	}
	rows, err := c.Query(`SELECT id FROM (`+strings.Join(queries, " UNION ALL ")+
		`) AS used WHERE id GLOB 'cue-[0-9]*'`, scene)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var highest string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		highest = maxCueNumber(highest, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return c.takeScriptCueNumber(scene, highest)
}

func (c *catalogTx) takeScriptCueNumber(scene, highest string) (string, error) {
	if exists, err := c.hasTable("script_take_texts"); err != nil || !exists {
		return highest, err
	}
	rows, err := c.Query(`SELECT s.body FROM script_take_texts AS s JOIN recording_takes AS t ON t.id = s.id
		WHERE t.scene_id = ? AND instr(s.body, '#cue-') > 0`, scene)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return "", err
		}
		parts, _, err := parseScreenplay(body, false, c.ctx.Err)
		if err != nil {
			return "", err
		}
		for _, cue := range parts[0].cues {
			highest = maxCueNumber(highest, cue.ID)
		}
	}
	return highest, rows.Err()
}
