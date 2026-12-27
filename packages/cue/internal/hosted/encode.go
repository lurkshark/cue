package hosted

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
)

// Report holds the JSON captured at the report call, or the value of eval.
// Projected distinguishes a report table from a script-created dictionary.
type Report struct {
	JSON      json.RawMessage
	Projected bool
}

type reportEncoder struct {
	buf      bytes.Buffer
	deadline time.Time
	maxBytes int
}

func (e *execution) encodeInput(value starlark.Value) ([]byte, error) {
	encoder := reportEncoder{deadline: e.deadline, maxBytes: e.remaining}
	if err := encoder.value(value, 0); err != nil {
		return nil, err
	}
	if err := e.debitCapture(int64(encoder.buf.Len())); err != nil {
		return nil, err
	}
	return encoder.buf.Bytes(), nil
}

func (e *reportEncoder) appendJSON(text string) error {
	if len(text) > e.maxBytes-e.buf.Len() {
		return LimitError("snapshot bytes")
	}
	e.buf.WriteString(text)
	return nil
}

func (e *reportEncoder) value(value starlark.Value, depth int) error {
	if err := CheckDeadline(e.deadline); err != nil {
		return err
	}
	// Bound recursive and cyclic values before descending further.
	if depth > ResultNesting {
		return LimitError("result nesting")
	}
	switch value := value.(type) {
	case starlark.NoneType:
		return e.appendJSON("null")
	case starlark.Bool:
		return e.appendJSON(strconv.FormatBool(bool(value)))
	case starlark.Int:
		// Four binary digits per byte is a lower bound on the space needed
		// for a decimal integer. Avoid formatting values that cannot fit.
		if value.BigInt().BitLen()/4 > e.maxBytes-e.buf.Len() {
			return LimitError("snapshot bytes")
		}
		return e.appendJSON(value.String())
	case starlark.Float:
		raw := value.String()
		if !json.Valid([]byte(raw)) {
			return errors.New("cannot encode a non-finite float")
		}
		return e.appendJSON(raw)
	case starlark.String:
		if len(value) > e.maxBytes-e.buf.Len() {
			return LimitError("snapshot bytes")
		}
		raw, _ := json.Marshal(string(value))
		return e.appendJSON(string(raw))
	case *object:
		if value.family == "Audio" {
			return e.audio(value.data.(media.Audio))
		}
		raw, err := value.MarshalJSON()
		if err != nil {
			return err
		}
		return e.appendJSON(string(raw))
	case *starlark.Dict:
		if err := e.appendJSON("{"); err != nil {
			return err
		}
		i := 0
		for key, item := range value.Entries() {
			if _, ok := key.(starlark.String); !ok {
				return fmt.Errorf("cannot encode dict with %s key, want string", key.Type())
			}
			if err := e.separator(i); err != nil {
				return err
			}
			if err := e.value(key, depth+1); err != nil {
				return err
			}
			if err := e.appendJSON(":"); err != nil {
				return err
			}
			if err := e.value(item, depth+1); err != nil {
				return err
			}
			i++
		}
		return e.appendJSON("}")
	case starlark.Iterable:
		if err := e.appendJSON("["); err != nil {
			return err
		}
		iter := value.Iterate()
		defer iter.Done()
		var item starlark.Value
		for i := 0; iter.Next(&item); i++ {
			if err := e.separator(i); err != nil {
				return err
			}
			if err := e.value(item, depth+1); err != nil {
				return err
			}
		}
		return e.appendJSON("]")
	default:
		return fmt.Errorf("cannot encode %s as JSON", value.Type())
	}
}

func (e *reportEncoder) audio(value media.Audio) error {
	metadata := value.Metadata()
	var raw []byte
	var err error
	if spans := value.Spans(); spans != nil {
		// Bound the map while encoding it so a large composition cannot
		// allocate an unbounded intermediate report.
		mapped := reportEncoder{deadline: e.deadline, maxBytes: e.maxBytes - e.buf.Len()}
		if err := mapped.appendJSON("["); err != nil {
			return err
		}
		i := 0
		for span := range spans {
			if err := CheckDeadline(e.deadline); err != nil {
				return err
			}
			if err := mapped.separator(i); err != nil {
				return err
			}
			spanJSON, err := span.MarshalJSON()
			if err != nil {
				return err
			}
			if err := mapped.appendJSON(string(spanJSON)); err != nil {
				return err
			}
			i++
		}
		if err := mapped.appendJSON("]"); err != nil {
			return err
		}
		type timeMap struct {
			media.AudioTimeMap
			Spans json.RawMessage `json:"spans"`
		}
		raw, err = json.Marshal(struct {
			media.AudioMetadata
			TimeMap timeMap `json:"time_map"`
		}{metadata, timeMap{metadata.TimeMap, mapped.buf.Bytes()}})
	} else {
		raw, err = json.Marshal(metadata)
	}
	if err != nil {
		return err
	}
	return e.appendJSON(string(raw))
}

func (e *reportEncoder) separator(i int) error {
	if i > 0 {
		return e.appendJSON(",")
	}
	return nil
}

func (e *reportEncoder) project(value, fields starlark.Value) error {
	var columns starlark.Indexable
	switch fields := fields.(type) {
	case *starlark.List:
		columns = fields
	case starlark.Tuple:
		columns = fields
	default:
		return errors.New("report fields must be a list or tuple of strings")
	}
	records, ok := value.(starlark.Iterable)
	if !ok {
		return errors.New("report with fields requires a collection of objects or dictionaries")
	}
	if err := e.appendJSON(`{"fields":[`); err != nil {
		return err
	}
	for i := 0; i < columns.Len(); i++ {
		name, ok := columns.Index(i).(starlark.String)
		if !ok || name == "" {
			return errors.New("report fields must be nonempty strings")
		}
		if err := e.separator(i); err != nil {
			return err
		}
		if err := e.value(name, 1); err != nil {
			return err
		}
	}
	if err := e.appendJSON(`],"rows":[`); err != nil {
		return err
	}
	iter := records.Iterate()
	defer iter.Done()
	var record starlark.Value
	for i := 0; iter.Next(&record); i++ {
		if err := CheckDeadline(e.deadline); err != nil {
			return err
		}
		if err := e.separator(i); err != nil {
			return err
		}
		if err := e.appendJSON("["); err != nil {
			return err
		}
		for j := 0; j < columns.Len(); j++ {
			if err := e.separator(j); err != nil {
				return err
			}
			item, err := reportField(record, columns.Index(j).(starlark.String))
			if err != nil {
				return err
			}
			if err := e.value(item, 2); err != nil {
				return err
			}
		}
		if err := e.appendJSON("]"); err != nil {
			return err
		}
	}
	return e.appendJSON("]}")
}

func reportField(record starlark.Value, name starlark.String) (starlark.Value, error) {
	var item starlark.Value
	var err error
	switch record := record.(type) {
	case starlark.Mapping:
		item, _, err = record.Get(name)
	case starlark.HasAttrs:
		item, err = record.Attr(string(name))
	}
	if err == nil && item == nil {
		err = fmt.Errorf("report: %s has no field %s", record.Type(), name)
	}
	return item, err
}
