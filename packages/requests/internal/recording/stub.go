package recording

import (
	"errors"

	"github.com/lurkshark/cue/packages/requests/internal/dialogue"
)

var errUnavailable = errors.New("request compilation is unavailable")

func (e *StrategyError) Error() string {
	return e.Field + ": " + e.Message
}

func BuiltinStrategies() []Strategy { return nil }

func ValidateStrategy(Strategy) error { return errUnavailable }

func CompileScene(Scene, []Voice, dialogue.Readings, Strategy) ([]Request, error) {
	return nil, errUnavailable
}

func CompileLine(Cue, Voice, dialogue.Readings, Strategy, LineMode) (Request, error) {
	return Request{}, errUnavailable
}
