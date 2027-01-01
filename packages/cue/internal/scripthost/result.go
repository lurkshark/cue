package scripthost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

// Encode script values incrementally. A large repeated value can exceed the
// output budget even when the interpreter shares its storage.
func encodeValue(value any, remaining int64, check func() error) (json.RawMessage, error) {
	w := valueEncoder{remaining: remaining, check: check}
	if err := w.value(value); err != nil {
		return nil, err
	}
	return w.Bytes(), nil
}

type valueEncoder struct {
	bytes.Buffer
	remaining int64
	check     func() error
}

func (w *valueEncoder) write(data []byte) error {
	if int64(len(data)) > w.remaining {
		return ResultLimit
	}
	w.remaining -= int64(len(data))
	_, err := w.Write(data)
	return err
}

func (w *valueEncoder) value(value any) error {
	if err := w.check(); err != nil {
		return err
	}
	switch value := value.(type) {
	case []any:
		return encodeSequence(w, value)
	case script.Tuple:
		return encodeSequence(w, value)
	case []json.RawMessage:
		return encodeSequence(w, value)
	case []project.ChangePreview:
		return encodeSequence(w, value)
	case json.RawMessage:
		return w.write(value)
	case map[string]any:
		return w.dictionaryMap(value)
	case script.Dict:
		return fmt.Errorf("JSON object keys must be strings")
	case *script.Object:
		summary, err := resultOf(value)
		if err != nil {
			return err
		}
		return w.value(summary)
	case string:
		if int64(len(value))+2 > w.remaining {
			return ResultLimit
		}
	case []byte:
		if int64(len(value)) > w.remaining {
			return ResultLimit
		}
	case *big.Int:
		// Even a hexadecimal representation would exceed the limit.
		if int64(value.BitLen()/4) > w.remaining {
			return ResultLimit
		}
	case project.ChangePreview:
		if int64(len(value.Label)) > w.remaining {
			return ResultLimit
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return w.write(encoded)
}

func encodeSequence[T any](w *valueEncoder, values []T) error {
	if int64(len(values)) > w.remaining {
		return ResultLimit
	}
	if err := w.write([]byte("[")); err != nil {
		return err
	}
	for i, item := range values {
		if i > 0 {
			if err := w.write([]byte(",")); err != nil {
				return err
			}
		}
		if err := w.value(item); err != nil {
			return err
		}
	}
	return w.write([]byte("]"))
}

func (w *valueEncoder) dictionaryMap(values map[string]any) error {
	if int64(len(values)) > w.remaining {
		return ResultLimit
	}
	if err := w.write([]byte("{")); err != nil {
		return err
	}
	for i, key := range slices.Sorted(maps.Keys(values)) {
		if i > 0 {
			if err := w.write([]byte(",")); err != nil {
				return err
			}
		}
		if err := w.value(key); err != nil {
			return err
		}
		if err := w.write([]byte(":")); err != nil {
			return err
		}
		if err := w.value(values[key]); err != nil {
			return err
		}
	}
	return w.write([]byte("}"))
}
