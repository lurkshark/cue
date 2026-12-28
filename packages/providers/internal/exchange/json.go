package exchange

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

func decodeJSONObject(data []byte, deferredField string) (map[string]json.RawMessage, bool) {
	var fields map[string]json.RawMessage
	if !jsonWithoutDuplicates(data, deferredField) || json.Unmarshal(data, &fields) != nil || fields == nil {
		return nil, false
	}
	return fields, true
}

// uniqueJSON checks for repeated keys even in objects inside arrays or fields
// that the exchange does not otherwise use.
func uniqueJSON(data []byte) bool {
	return jsonWithoutDuplicates(data, "")
}

// A deferred field still has to contain valid JSON. The caller checks its
// fields separately so it can report a more specific diagnostic.
func jsonWithoutDuplicates(data []byte, deferredField string) bool {
	if !utf8.Valid(data) || !json.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return uniqueJSONValue(decoder, deferredField)
}

func uniqueJSONValue(decoder *json.Decoder, deferredField string) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for decoder.More() {
			name, err := decoder.Token()
			key, ok := name.(string)
			if err != nil || !ok || seen[key] {
				return false
			}
			seen[key] = true
			if deferredField != "" && key == deferredField {
				var raw json.RawMessage
				if decoder.Decode(&raw) != nil {
					return false
				}
			} else if !uniqueJSONValue(decoder, "") {
				return false
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if !uniqueJSONValue(decoder, "") {
				return false
			}
		}
	default:
		return true
	}
	_, err = decoder.Token()
	return err == nil
}

func jsonString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func missingOrNull(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(raw, []byte("null"))
}
