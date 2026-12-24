package entry

import (
	"errors"
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type soundResult struct {
	projectResult
	project.Sound
}

func importSound(p *project.Project, override string, args []string) (any, *commandError) {
	var start, end int64
	if len(args) == 5 {
		var startErr, endErr error
		start, startErr = strconv.ParseInt(args[3], 10, 64)
		end, endErr = strconv.ParseInt(args[4], 10, 64)
		if startErr != nil || endErr != nil || start < 0 || end <= start {
			diagnostic := projectError(project.ErrSoundRange)
			diagnostic.Subject = args[2]
			return nil, diagnostic
		}
	}
	identity, sound, err := p.ImportSound(args[1], args[2], start, end)
	if err != nil {
		var input *project.AudioInputError
		if errors.As(err, &input) {
			return nil, audioError(args[2], input.Err)
		}
		diagnostic := projectError(err)
		diagnostic.Subject = args[2]
		var problem *project.SceneProblem
		if errors.As(err, &problem) {
			diagnostic.Subject = problem.Subject
		}
		return nil, diagnostic
	}
	return soundResult{projectResult{identity, scopedArgs(override, "listen", sound.Ref)}, sound}, nil
}
