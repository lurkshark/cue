package scripthost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/script"
)

var (
	ErrNoProject    = errors.New("this script operation needs a Cue project")
	ErrFileEncoding = errors.New("named file is not UTF-8")
	ErrFileJSON     = errors.New("named file is not valid JSON")
)

type Input struct {
	script.Source
	Arguments map[string]string
	Files     map[string][]byte
	Recipe    string
}

type InputError struct {
	Subject string
	Kind    error
	Detail  string
}

func (e *InputError) Error() string {
	return fmt.Sprintf("%s %q: %s", e.Kind, e.Subject, e.Detail)
}

func (e *InputError) Unwrap() error { return e.Kind }

type namedInput struct {
	name string
	data []byte
}

func (f namedInput) result() (any, error) { return map[string]any{"name": f.name}, nil }

func (h *host) fileValues(input Input) map[string]any {
	files := make(map[string]any, len(input.Files))
	for name, data := range input.Files {
		files[name] = &script.Object{Type: "file", Key: name, Data: namedInput{name, data}}
	}
	return files
}

func (h *host) fileMembers() map[string]script.Operation {
	return map[string]script.Operation{
		"text": document(memberProperty(h.readFileText), "file.text", "Read a named input as exact UTF-8 text.", "string", unitless,
			requiring(`report(files["story"].text)`, "Pass a UTF-8 file with --file story=PATH, replacing PATH with its path."), "FILE_ENCODING"),
		"json": document(memberProperty(h.readFileJSON), "file.json", "Decode a named input as JSON data.", "JSON value", unitless,
			requiring(`report(files["notes"].json)`, "Pass a JSON file with --file notes=PATH, replacing PATH with its path."), "FILE_JSON"),
	}
}

func (h *host) readFileText(call *script.Call) (any, error) {
	file := call.Receiver.Data.(namedInput)
	if !utf8.Valid(file.data) {
		return nil, &InputError{file.name, ErrFileEncoding, "use a UTF-8 input"}
	}
	if _, err := call.ReserveMemory(int64(len(file.data))); err != nil {
		return nil, err
	}
	h.usedFiles[file.name] = file.data
	return string(file.data), nil
}

func (h *host) readFileJSON(call *script.Call) (any, error) {
	file := call.Receiver.Data.(namedInput)
	if !utf8.Valid(file.data) {
		return nil, &InputError{file.name, ErrFileJSON, "JSON must be UTF-8"}
	}
	release, err := call.ReserveMemory(2 * int64(len(file.data)))
	if err != nil {
		return nil, err
	}
	defer release()
	dec := json.NewDecoder(bytes.NewReader(file.data))
	dec.UseNumber()
	value, err := decodeInputJSON(call, dec, 0)
	if err == nil {
		if _, err = dec.Token(); err == nil {
			err = errors.New("expected one JSON value")
		} else if err == io.EOF {
			h.usedFiles[file.name] = file.data
			return value, nil
		}
	}
	var limit script.Limit
	if errors.As(err, &limit) {
		return nil, err
	}
	if stopped := call.Check(); stopped != nil {
		return nil, stopped
	}
	return nil, &InputError{file.name, ErrFileJSON, err.Error()}
}

func decodeInputJSON(call *script.Call, dec *json.Decoder, depth int) (any, error) {
	if depth > 256 {
		return nil, errors.New("JSON exceeds 256 levels of nesting")
	}
	if err := call.Check(); err != nil {
		return nil, err
	}
	if _, err := call.ReserveMemory(96); err != nil {
		return nil, err
	}
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := make(map[string]any)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := decodeInputJSON(call, dec, depth+1)
			if err != nil {
				return nil, err
			}
			object[key.(string)] = value
		}
		_, err = dec.Token()
		return object, err
	case json.Delim('['):
		items := []any{}
		for dec.More() {
			value, err := decodeInputJSON(call, dec, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		_, err = dec.Token()
		return items, err
	}
	if number, ok := token.(json.Number); ok {
		if integer, err := number.Int64(); err == nil {
			return integer, nil
		}
		if !strings.ContainsAny(string(number), ".eE") {
			value, _ := new(big.Int).SetString(string(number), 10)
			return value, nil
		}
		return number.Float64()
	}
	return token, nil
}
