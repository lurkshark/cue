package scripthost

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type capturedResult struct {
	body     json.RawMessage
	sequence *resultSequence
}

type resultSequence struct {
	items  []json.RawMessage
	fields json.RawMessage
	prefix []int64 // Cumulative item bytes, counting a comma per item.
}

func captureResult(value any, limit int64, reserve func(int64) error, check func() error) (capturedResult, error) {
	value, err := resultOf(value)
	if err != nil {
		return capturedResult{}, err
	}
	items, fields, sequence := sequenceParts(value)
	if !sequence {
		body, err := encodeValue(value, limit, check)
		if err != nil {
			return capturedResult{}, err
		}
		return capturedResult{body: body}, reserve(int64(len(body)) + 32)
	}
	if err := reserve(32*int64(len(items)) + 64); err != nil {
		return capturedResult{}, err
	}
	s := &resultSequence{items: make([]json.RawMessage, len(items)), prefix: make([]int64, len(items)+1)}
	if fields != nil {
		s.fields, err = encodeValue(fields, limit, check)
		if err == nil {
			err = reserve(int64(len(s.fields)))
		}
		if err != nil {
			return capturedResult{}, err
		}
	}
	for i, item := range items {
		body, err := encodeValue(item, limit, check)
		if err != nil {
			return capturedResult{}, err
		}
		if err := reserve(int64(len(body))); err != nil {
			return capturedResult{}, err
		}
		s.items[i] = body
		s.prefix[i+1] = s.prefix[i] + int64(len(body)) + 1
	}
	return capturedResult{sequence: s}, nil
}

func sequenceParts(value any) (items, fields []any, sequence bool) {
	switch value := value.(type) {
	case []any:
		return value, nil, true
	case script.Tuple:
		return value, nil, true
	case map[string]any:
		if len(value) == 2 {
			rows, hasRows := value["rows"].([]any)
			columns, hasFields := value["fields"].([]any)
			if hasRows && hasFields {
				return rows, columns, true
			}
		}
	}
	return nil, nil, false
}

func (s *resultSequence) contentsSize(start, end int) int64 {
	if start == end {
		return 0
	}
	return s.prefix[end] - s.prefix[start] - 1
}

func (s *resultSequence) value(items []json.RawMessage) any {
	if s.fields == nil {
		return items
	}
	return map[string]any{"fields": s.fields, "rows": items}
}

func (s *resultSequence) page(items []json.RawMessage, omitted int, next string) map[string]any {
	body := map[string]any{"total": len(s.items), "omitted": omitted, "next": next}
	if s.fields == nil {
		body["items"] = items
	} else {
		body["fields"], body["rows"] = s.fields, items
	}
	return body
}

var noRows = []json.RawMessage{}

const pageIDPlaceholder = "page_00000000000000000000000000000000"

func (r capturedResult) minimumSize(limit int64, check func() error) (int64, error) {
	if r.sequence == nil {
		return int64(len(r.body)), nil
	}
	s := r.sequence
	empty, err := encodeValue(s.value(noRows), limit, check)
	if err != nil {
		return 0, err
	}
	full := int64(len(empty)) + s.contentsSize(0, len(s.items))
	if len(s.items) < 2 {
		return full, nil
	}
	page, err := encodeValue(s.page(noRows, len(s.items)-1, pageIDPlaceholder), limit, check)
	if err == ResultLimit {
		return full, nil
	}
	if err != nil {
		return 0, err
	}
	return min(full, int64(len(page))+int64(len(s.items[0]))), nil
}

func (r capturedResult) render(limit, continuationLimit int64, h *host, check func() error) (json.RawMessage, error) {
	if r.sequence == nil {
		if int64(len(r.body)) > limit {
			return nil, ResultLimit
		}
		return r.body, nil
	}
	s := r.sequence
	body, err := encodeValue(s.value(s.items), limit, check)
	if err != ResultLimit || len(s.items) == 0 {
		return body, err
	}
	id := ""
	for start := 0; start < len(s.items); {
		part, end, next, err := s.renderPage(start, limit, check)
		if err != nil {
			return nil, err
		}
		if start == 0 {
			body = part
		} else {
			if err := h.addPage(id, part); err != nil {
				return nil, err
			}
		}
		start, id, limit = end, next, continuationLimit
	}
	return body, nil
}

func (s *resultSequence) renderPage(start int, limit int64, check func() error) (json.RawMessage, int, string, error) {
	total := len(s.items)
	final, err := encodeValue(s.page(noRows, 0, ""), limit, check)
	if err != nil {
		return nil, 0, "", err
	}
	if int64(len(final))+s.contentsSize(start, total) <= limit {
		body, err := encodeValue(s.page(s.items[start:], 0, ""), limit, check)
		return body, total, "", err
	}

	var entropy [16]byte
	rand.Read(entropy[:])
	next := "page_" + hex.EncodeToString(entropy[:])
	empty, err := encodeValue(s.page(noRows, total-start-1, next), limit, check)
	if err != nil {
		return nil, 0, "", err
	}
	end := start
	for end < total && int64(len(empty))+s.contentsSize(start, end+1) <= limit {
		end++
	}
	if end == start {
		return nil, 0, "", ResultLimit
	}
	body, err := encodeValue(s.page(s.items[start:end], total-end, next), limit, check)
	return body, end, next, err
}

type pageView struct{ project.ResultPage }

func (v pageView) result() (any, error) { return v.Value, nil }

func (h *host) readPage(call *script.Call) (any, error) {
	if h.view == nil {
		return nil, ErrNoProject
	}
	id := call.Arguments["id"].(string)
	page, err := h.view.ResultPage(call.Context, id, h.pages.Created)
	if err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(int64(len(page.Value))); err != nil {
		return nil, err
	}
	return &script.Object{Type: "page", Key: id, Data: pageView{page}}, nil
}

func (h *host) addPage(id string, body json.RawMessage) error {
	if h.view == nil {
		return ResultLimit
	}
	if err := h.reserveCaptured(int64(len(body)) + 128); err != nil {
		return err
	}
	h.pages.Pages = append(h.pages.Pages, project.ResultPage{ID: id, Revision: h.id.Revision, Value: body})
	return nil
}
