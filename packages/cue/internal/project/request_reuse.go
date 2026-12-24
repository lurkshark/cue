package project

import "encoding/json"

const (
	requestMatched    = "matched"
	requestMissing    = "missing"
	requestStale      = "stale"
	requestInvalid    = "invalid"
	requestUnassessed = "unassessed"
)

type RequestReuse struct {
	RequestDigest string `json:"request_digest,omitempty"`
	RequestStatus string `json:"request_status,omitempty"`
	RequestTake   string `json:"request_take,omitempty"`
}

type PlannedRecording struct {
	Job string `json:"job"`
	RequestReuse
}

func (v *Inspection) PlanRecordings(id string) ([]PlannedRecording, error) {
	requests, err := v.CompileScene(id, CompileOptions{})
	if err != nil {
		return nil, err
	}
	selections, err := v.tx.rawSelections()
	if err != nil {
		return nil, err
	}
	integrity := make(map[string]string)
	jobs := make([]PlannedRecording, 0, len(requests))
	for _, request := range requests {
		reuse, err := v.requestReuse(id, selections[id][request.Job], request, integrity)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, PlannedRecording{Job: request.Job, RequestReuse: reuse})
	}
	return jobs, nil
}

func (v *Inspection) requestReuse(sceneID, selected string, request CompiledRequest, integrity map[string]string) (RequestReuse, error) {
	return v.inspectRequestReuse(sceneID, selected, request, integrity, false, CompileOptions{})
}

func (v *Inspection) inspectRequestReuse(sceneID, selected string, request CompiledRequest, integrity map[string]string, matchesOnly bool, options CompileOptions) (RequestReuse, error) {
	result := RequestReuse{RequestDigest: request.RequestDigest, RequestStatus: requestMissing}
	if selected != "" {
		result.RequestStatus = requestUnassessed
	}
	if !v.tx.hasRecordingReceipts {
		return result, nil
	}

	rows, err := v.tx.Query(`WITH candidates AS (
		SELECT position FROM recording_receipts WHERE request_digest = ?
		UNION
		SELECT r.position FROM recording_takes t JOIN recording_receipts r ON r.take_id = t.id
		WHERE NOT ? AND t.scene_id = ? AND t.job = ?
	)
	SELECT t.id, t.job, t.digest, t.format, r.request_digest, r.provider, r.audio_sha256, r.inputs
	FROM candidates c JOIN recording_receipts r ON r.position = c.position
	JOIN recording_takes t ON t.id = r.take_id
	ORDER BY (r.request_digest = ?) DESC, (t.id = ?) DESC, r.position`,
		request.RequestDigest, matchesOnly, sceneID, request.Job, request.RequestDigest, selected)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	var invalidMatch, invalidLocal, stale bool
	for rows.Next() {
		var take Take
		var id, body string
		var receipt RecordingReceipt
		if err := rows.Scan(&id, &take.Job, &take.Digest, &take.Format,
			&receipt.RequestDigest, &receipt.Provider, &receipt.AudioSHA256, &body); err != nil {
			return result, err
		}
		take.Ref = TakePrefix + id
		matching := receipt.RequestDigest == request.RequestDigest
		var inputs compiledRequestInputs
		valid := json.Unmarshal([]byte(body), &inputs) == nil && inputs.verifies(receipt, take)
		if valid {
			status, err := v.project.inspectOriginalOnce(take, integrity, options)
			if err != nil {
				return result, err
			}
			valid = status == RecordingUsable
		}
		switch {
		case matching && valid:
			result.RequestStatus, result.RequestTake = requestMatched, take.Ref
			return result, nil
		case matching:
			invalidMatch = true
		case valid:
			stale = true
		default:
			invalidLocal = true
		}
	}
	switch {
	case invalidMatch:
		result.RequestStatus = requestInvalid
	case stale:
		result.RequestStatus = requestStale
	case invalidLocal:
		result.RequestStatus = requestInvalid
	}
	return result, rows.Err()
}

// Multiple jobs can refer to the same immutable original in one inspection.
func (p *Project) originalIntegrity(take Take, inspected map[string]string) string {
	status, _ := p.inspectOriginalOnce(take, inspected, CompileOptions{})
	return status
}

func (p *Project) inspectOriginalOnce(take Take, inspected map[string]string, options CompileOptions) (string, error) {
	key := take.originalName()
	if status, ok := inspected[key]; ok {
		return status, nil
	}
	status, err := p.inspectOriginal(take, options)
	if err != nil {
		return "", err
	}
	inspected[key] = status
	return status, nil
}
