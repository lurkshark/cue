package project

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const supportedScriptAPI = 1

type RecipeHeader struct {
	API         int                       `json:"api"`
	Description string                    `json:"description"`
	Arguments   map[string]RecipeArgument `json:"args"`
}

type RecipeArgument struct {
	Type    string `json:"type"`
	Default any    `json:"default,omitempty"`
	Min     any    `json:"min,omitempty"`
	Max     any    `json:"max,omitempty"`
}

func ParseRecipeHeader(ref, source string, library bool) (*RecipeHeader, error) {
	line, _, _ := strings.Cut(source, "\n")
	body, found := strings.CutPrefix(line, "# cue ")
	if !found {
		return nil, recipeProblem(ErrRecipeHeader, ref, "the first line must contain # cue and a JSON header declaring api")
	}
	if !utf8.ValidString(source) {
		return nil, recipeProblem(ErrRecipeHeader, ref, "source must be UTF-8")
	}
	var header RecipeHeader
	var arguments json.RawMessage
	fields := map[string]any{"api": &header.API}
	if !library {
		fields["description"], fields["args"] = &header.Description, &arguments
	}
	if err := decodeMixFields([]byte(body), fields); err != nil {
		return nil, recipeProblem(ErrRecipeHeader, ref, err.Error())
	}
	if len(fields) != 0 {
		return nil, recipeProblem(ErrRecipeHeader, ref, "missing header fields: "+strings.Join(slices.Sorted(maps.Keys(fields)), ", "))
	}
	if header.API != supportedScriptAPI {
		return nil, recipeProblem(ErrRecipeHeader, ref, fmt.Sprintf("unsupported API version %d; this Cue supports API version %d", header.API, supportedScriptAPI))
	}
	if library {
		return &header, nil
	}
	if strings.TrimSpace(header.Description) == "" {
		return nil, recipeProblem(ErrRecipeHeader, ref, "description must be nonblank")
	}
	header.Arguments = make(map[string]RecipeArgument)
	err := visitMixFields(arguments, func(key string, raw json.RawMessage) error {
		if key == "" || strings.Contains(key, "=") {
			return fmt.Errorf("invalid argument name %q", key)
		}
		if _, exists := header.Arguments[key]; exists {
			return fmt.Errorf("repeated argument %q", key)
		}
		arg, err := parseRecipeArgument(raw)
		if err != nil {
			return fmt.Errorf("argument %q: %w", key, err)
		}
		header.Arguments[key] = arg
		return nil
	})
	if err != nil {
		return nil, recipeProblem(ErrRecipeHeader, ref, err.Error())
	}
	return &header, nil
}

func parseRecipeArgument(raw json.RawMessage) (RecipeArgument, error) {
	var arg RecipeArgument
	var defaultValue, minValue, maxValue json.RawMessage
	if err := decodeMixFields(raw, map[string]any{
		"type": &arg.Type, "default": &defaultValue, "min": &minValue, "max": &maxValue,
	}); err != nil {
		return arg, err
	}
	switch arg.Type {
	case "bool", "string":
		if minValue != nil || maxValue != nil {
			return arg, fmt.Errorf("min and max require a numeric type")
		}
	case "int", "number":
	default:
		return arg, fmt.Errorf("type must be string, bool, int, or number")
	}

	for _, field := range []struct {
		name string
		raw  json.RawMessage
		dest *any
	}{
		{"default", defaultValue, &arg.Default}, {"min", minValue, &arg.Min}, {"max", maxValue, &arg.Max},
	} {
		if field.raw == nil {
			continue
		}
		var value any
		if arg.Type == "string" {
			var literal string
			if err := json.Unmarshal(field.raw, &literal); err != nil {
				return arg, fmt.Errorf("%s must be a string", field.name)
			}
			value = literal
		} else {
			value = arg.parse(string(field.raw))
			if value == nil {
				return arg, fmt.Errorf("%s must be a valid %s", field.name, arg.Type)
			}
		}
		*field.dest = value
	}
	if arg.Min != nil && arg.Max != nil && compareRecipeNumbers(arg.Min, arg.Max) > 0 {
		return arg, fmt.Errorf("min exceeds max")
	}
	if arg.Default != nil && !arg.inRange(arg.Default) {
		return arg, fmt.Errorf("default falls outside the inclusive bounds")
	}
	return arg, nil
}

func (arg RecipeArgument) parse(raw string) any {
	switch arg.Type {
	case "string":
		if utf8.ValidString(raw) {
			return raw
		}
	case "bool":
		switch raw {
		case "true":
			return true
		case "false":
			return false
		}
	case "int":
		if n, ok := new(big.Int).SetString(raw, 10); ok {
			return n
		}
	case "number":
		if n, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			if n == 0 {
				return float64(0)
			}
			return n
		}
	}
	return nil
}

func (arg RecipeArgument) inRange(value any) bool {
	return (arg.Min == nil || compareRecipeNumbers(value, arg.Min) >= 0) &&
		(arg.Max == nil || compareRecipeNumbers(value, arg.Max) <= 0)
}

func compareRecipeNumbers(left, right any) int {
	if integer, ok := left.(*big.Int); ok {
		return integer.Cmp(right.(*big.Int))
	}
	l, r := left.(float64), right.(float64)
	switch {
	case l < r:
		return -1
	case l > r:
		return 1
	default:
		return 0
	}
}

func (h *RecipeHeader) BindArguments(arguments map[string]string) (map[string]any, error) {
	values := make(map[string]any, len(h.Arguments))
	for _, key := range slices.Sorted(maps.Keys(arguments)) {
		arg, declared := h.Arguments[key]
		if !declared {
			return nil, recipeProblem(ErrRecipeArgument, key, "argument is not declared in the recipe header")
		}
		value := arg.parse(arguments[key])
		if value == nil {
			return nil, recipeProblem(ErrRecipeArgument, key, "expected a valid "+arg.Type)
		}
		if !arg.inRange(value) {
			return nil, recipeProblem(ErrRecipeArgument, key, "value falls outside the inclusive bounds")
		}
		values[key] = value
	}
	for _, key := range slices.Sorted(maps.Keys(h.Arguments)) {
		if _, exists := values[key]; exists {
			continue
		}
		arg := h.Arguments[key]
		if arg.Default == nil {
			return nil, recipeProblem(ErrRecipeArgument, key, "supply this required argument")
		}
		values[key] = arg.Default
	}
	return values, nil
}
