package hosted

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

var ErrRecipeCapability = errors.New("recipe capability required")

var capabilityNames = [...]string{
	project.RecipeReadCapability,
	project.RecipeAudioCapability,
	project.RecipeEditCapability,
}

type Capabilities uint8

const allCapabilities Capabilities = 1<<len(capabilityNames) - 1

func CallerCapabilities(config string) (Capabilities, error) {
	if config == "" {
		return allCapabilities, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(config), &names); err != nil || names == nil {
		return 0, errors.New("CUE_HOST_CAPABILITIES must be a JSON array of capability names")
	}
	var caller Capabilities
	for _, name := range names {
		i := slices.Index(capabilityNames[:], name)
		if i < 0 {
			return 0, fmt.Errorf("CUE_HOST_CAPABILITIES contains unknown capability %q", name)
		}
		caller |= 1 << i
	}
	return caller, nil
}

func (caller Capabilities) permits(name string) bool {
	i := slices.Index(capabilityNames[:], name)
	return i >= 0 && caller&(1<<i) != 0
}

// Restrictions identifies the caller's effective narrowing for retries.
// Preserve existing request identities when the caller grants the full declaration.
func (caller Capabilities) Restrictions(header *project.RecipeHeader) []string {
	var denied []string
	for _, name := range capabilityNames {
		if !caller.permits(name) && (header == nil || slices.Contains(header.Capabilities, name)) {
			denied = append(denied, name)
		}
	}
	return denied
}

func (e *execution) requireCapability(name string) error {
	if err := e.checkModuleEffect(); err != nil {
		return err
	}
	return e.caller.require(e.header, name)
}

func (caller Capabilities) CanReadProject(header *project.RecipeHeader) bool {
	return caller.require(header, project.RecipeReadCapability) == nil
}

func (caller Capabilities) require(header *project.RecipeHeader, name string) error {
	if header != nil && !slices.Contains(header.Capabilities, name) {
		return fmt.Errorf("%w: declare %s in the recipe header", ErrRecipeCapability, name)
	}
	if !caller.permits(name) {
		return fmt.Errorf("%w: the caller did not grant %s", ErrRecipeCapability, name)
	}
	return nil
}
