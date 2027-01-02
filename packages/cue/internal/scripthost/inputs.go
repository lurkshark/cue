package scripthost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

var (
	ErrNoProject             = errors.New("this script operation needs a Cue project")
	ErrFileEncoding          = errors.New("named file is not UTF-8")
	ErrFileJSON              = errors.New("named file is not valid JSON")
	ErrDamagedInputAudio     = errors.New("named file contains damaged audio")
	ErrUnsupportedInputAudio = errors.New("named file has an unsupported audio format")
)

type Input struct {
	script.Source
	Arguments     map[string]string
	Files         map[string]NamedFile
	AudioStats    bool
	Recipe        string
	Getenv        func(string) string
	RateAvailable func(provider, model string) bool
	CaptureAudio  func(id string, wav []byte)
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

type NamedFile struct {
	File *os.File
	Path string
	Size int64
}

type namedInput struct {
	name string
	NamedFile
}

type namedAudioReader struct{ io.ReaderAt }

func (namedAudioReader) Close() error { return nil }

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
		"audio": document(memberProperty(h.readFileAudio), "file.audio", "Open named WAV or MP3 audio by its contents.", "Audio", audioUnits,
			requiring(`report(files["recording"].audio.frames)`, namedAudioRequired), "DAMAGED_AUDIO", "UNSUPPORTED_AUDIO"),
		"text": document(memberProperty(h.readFileText), "file.text", "Read a named input as exact UTF-8 text.", "string", unitless,
			requiring(`report(files["story"].text)`, "Pass a UTF-8 file with --file story=PATH, replacing PATH with its path."), "FILE_ENCODING"),
		"json": document(memberProperty(h.readFileJSON), "file.json", "Decode a named input as JSON data.", "JSON value", unitless,
			requiring(`report(files["notes"].json)`, "Pass a JSON file with --file notes=PATH, replacing PATH with its path."), "FILE_JSON"),
	}
}

const namedAudioRequired = "Pass a WAV or MP3 with --file recording=PATH, replacing PATH with its path."

func (h *host) readFileAudio(call *script.Call) (any, error) {
	file := call.Receiver.Data.(namedInput)
	if result := h.namedAudio[file.name]; result != nil {
		return result, nil
	}
	source := mix.Source{Name: file.name, Open: func() (mix.SourceReader, int64, error) {
		return namedAudioReader{file.File}, file.Size, nil
	}}
	// Validate the named input's format and digest before it becomes an Audio
	// value. Its PCM is read separately when the script uses the audio.
	resume := h.pauseAudioClock(call)
	facts, value, err := mix.Open(source, mix.OpenOptions{Context: call.Context})
	resume()
	if err != nil {
		if cause := context.Cause(call.Context); cause != nil {
			return nil, cause
		}
		kind := ErrDamagedInputAudio
		if errors.Is(err, mix.ErrUnsupported) {
			kind = ErrUnsupportedInputAudio
		}
		return nil, &InputError{file.name, kind, err.Error()}
	}
	result := audioObject(project.ScriptAudio{Source: &source, Value: value, Facts: facts, Origin: project.AudioOrigin{Kind: "file", Path: file.Path}, Playback: project.FilePlaybackSource(file.Path, facts)})
	h.namedAudio[file.name] = result
	return result, nil
}

func (h *host) fileData(call *script.Call, file namedInput) ([]byte, error) {
	if data, ok := h.usedFiles[file.name]; ok {
		return data, nil
	}
	if file.Size > h.limits.FileBytes-h.usedFileBytes {
		return nil, &InputError{file.name, FileLimit, "use a smaller file for text or JSON access"}
	}
	if _, err := call.ReserveMemory(file.Size); err != nil {
		return nil, &InputError{file.name, err, "use a smaller file for text or JSON access"}
	}
	data := make([]byte, file.Size)
	if _, err := io.ReadFull(io.NewSectionReader(file.File, 0, file.Size), data); err != nil {
		return nil, err
	}
	h.usedFileBytes += file.Size
	h.usedFiles[file.name] = data
	return data, nil
}

func (h *host) readFileText(call *script.Call) (any, error) {
	file := call.Receiver.Data.(namedInput)
	data, err := h.fileData(call, file)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, &InputError{file.name, ErrFileEncoding, "use a UTF-8 input"}
	}
	if _, err := call.ReserveMemory(int64(len(data))); err != nil {
		return nil, err
	}
	return string(data), nil
}

func (h *host) readFileJSON(call *script.Call) (any, error) {
	file := call.Receiver.Data.(namedInput)
	data, err := h.fileData(call, file)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, &InputError{file.name, ErrFileJSON, "JSON must be UTF-8"}
	}
	release, err := call.ReserveMemory(2 * int64(len(data)))
	if err != nil {
		return nil, err
	}
	defer release()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeInputJSON(call, dec, 0)
	if err == nil {
		if _, err = dec.Token(); err == nil {
			err = errors.New("expected one JSON value")
		} else if err == io.EOF {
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
