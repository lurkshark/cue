package hosted

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"time"

	"go.starlark.net/resolve"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	MaxLibraries    = 16
	MaxLibraryBytes = 256 << 10
)

type Script struct {
	program *starlark.Program
	modules map[string]*starlark.Program
	Sources map[string][]byte
	memory  *memoryBudget
}

func (s *Script) Dependencies() map[string]string {
	dependencies := make(map[string]string, len(s.Sources))
	for module, source := range s.Sources {
		dependencies[module] = project.RecipeDigest(source)
	}
	return dependencies
}

// CompileRunScript starts measuring before compilation so constants retained
// by the entry program and its libraries count during execution.
func CompileRunScript(filename string, source []byte, readModule func(string, int) ([]byte, error), limits Limits, deadline time.Time) (*Script, error) {
	memory := newMemoryBudget(limits.MemoryBytes)
	script, err := CompileScript(filename, source, readModule, limits, deadline)
	if err != nil {
		return nil, err
	}
	script.memory = memory
	return script, nil
}

// CompileScript resolves the explicit module graph without initializing code.
// The reader supplies either current project files or a registration's pins.
func CompileScript(filename string, source []byte, readModule func(string, int) ([]byte, error), limits Limits, deadline time.Time) (*Script, error) {
	script := &Script{modules: make(map[string]*starlark.Program), Sources: make(map[string][]byte)}
	active := make(map[string]bool)
	exports := make(map[string]map[string]bool)
	remaining := limits.ProgramBytes
	libraryBytes := MaxLibraryBytes
	var compile func(string, []byte, bool) (*starlark.Program, error)
	compile = func(name string, source []byte, library bool) (*starlark.Program, error) {
		if err := CheckDeadline(deadline); err != nil {
			return nil, err
		}
		remaining -= len(source)
		if remaining < 0 {
			return nil, LimitError("program_bytes")
		}
		options := &syntax.FileOptions{TopLevelControl: true, GlobalReassign: true}
		isPredeclared := func(name string) bool {
			switch name {
			case "project", "audio", "review", "production", "args", "print", reportSymbol.Name, listenSymbol.Name,
				memoryBinary, memoryCall, memoryExpand, memoryExpandArgs, memorySlice, deadlineCheckpoint:
				return true
			}
			return false
		}
		file, err := options.Parse(name, source, 0)
		if err != nil {
			return nil, locate("run", err)
		}
		instrumentScript(file)
		program, err := starlark.FileProgram(file, isPredeclared)
		if err != nil {
			return nil, locate("run", err)
		}
		for _, stmt := range file.Stmts {
			load, ok := stmt.(*syntax.LoadStmt)
			if !ok {
				continue
			}
			module := load.ModuleName()
			loadError := func(err error) error {
				return &Error{Operation: "load", Line: int(load.Load.Line), Subject: &module, Err: err}
			}
			if active[module] {
				return nil, loadError(errors.New("cyclic project library import"))
			}
			if script.modules[module] == nil {
				if len(script.modules)+len(active) >= MaxLibraries {
					return nil, loadError(LimitError("libraries"))
				}
				body, err := readModule(module, min(remaining, libraryBytes))
				if err != nil {
					if errors.Is(err, project.ErrRecipeSize) && libraryBytes < remaining {
						err = LimitError("library_bytes")
					}
					return nil, loadError(err)
				}
				libraryBytes -= len(body)
				if _, err := project.ParseRecipeHeader(module, body, true); err != nil {
					return nil, loadError(err)
				}
				active[module] = true
				compiled, err := compile(module, body, true)
				delete(active, module)
				if err != nil {
					return nil, err
				}
				script.Sources[module] = body
				script.modules[module] = compiled
			}
			for _, symbol := range load.From {
				if !exports[module][symbol.Name] {
					return nil, loadError(fmt.Errorf("module does not define %q", symbol.Name))
				}
			}
		}
		if library {
			names := make(map[string]bool)
			for _, binding := range file.Module.(*resolve.Module).Globals {
				names[binding.First.Name] = true
			}
			exports[name] = names
		}
		return program, nil
	}

	var err error
	script.program, err = compile(filename, source, false)
	if err == nil {
		err = CheckDeadline(deadline)
	}
	return script, err
}

func recipeArgs(values map[string]any) *starlark.Dict {
	args := starlark.NewDict(len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		var value starlark.Value
		switch v := values[key].(type) {
		case string:
			value = starlark.String(v)
		case bool:
			value = starlark.Bool(v)
		case *big.Int:
			value = starlark.MakeBigInt(v)
		case float64:
			value = starlark.Float(v)
		}
		// String keys are always hashable and unique.
		_ = args.SetKey(starlark.String(key), value)
	}
	args.Freeze()
	return args
}

func (e *execution) checkModuleEffect() error {
	if err := e.checkTime(); err != nil {
		return err
	}
	if e.moduleDepth > 0 {
		return errors.New("project library initialization cannot use host operations or emit output")
	}
	return nil
}

func (e *execution) loadLibraries(script *Script, globals starlark.StringDict) func(*starlark.Thread, string) (starlark.StringDict, error) {
	cache := make(map[string]starlark.StringDict)
	libraryGlobals := make(starlark.StringDict, len(globals)+1)
	maps.Copy(libraryGlobals, globals)
	libraryGlobals["print"] = starlark.NewBuiltin("print", func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		if err := e.checkModuleEffect(); err != nil {
			return nil, err
		}
		return starlark.Universe["print"].(*starlark.Builtin).CallInternal(thread, args, kwargs)
	})
	return func(thread *starlark.Thread, module string) (starlark.StringDict, error) {
		if err := trackOperation(thread, "load"); err != nil {
			return nil, err
		}
		if globals, ok := cache[module]; ok {
			return globals, nil
		}
		program := script.modules[module]
		if program == nil {
			return nil, &Error{Operation: "load", Subject: &module, Err: errors.New("module is outside the resolved project library graph")}
		}
		e.moduleDepth++
		defer func() { e.moduleDepth-- }()
		values, err := program.Init(thread, libraryGlobals)
		if err != nil {
			return nil, locate("load", err)
		}
		values.Freeze()
		cache[module] = values
		return values, nil
	}
}
