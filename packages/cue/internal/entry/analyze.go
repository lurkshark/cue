package entry

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const analyzeUsage = "cue [--project DIR] analyze FILE [START_MS END_MS] [--compare FILE [START_MS END_MS]]"

type analysisRequest struct {
	source         string
	startMS, endMS int64
}

func parseAnalysisRange(args []string) (analysisRequest, *commandError) {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "--") {
		return analysisRequest{}, &commandError{Code: "USAGE", Message: "Supply a file path or take:ID for each source.", Hint: "Use " + analyzeUsage + "."}
	}
	req := analysisRequest{source: args[0]}
	if len(args) == 1 {
		return req, nil
	}
	if len(args) == 3 {
		start, startErr := strconv.ParseInt(args[1], 10, 64)
		end, endErr := strconv.ParseInt(args[2], 10, 64)
		if startErr == nil && endErr == nil && start >= 0 && end > start {
			req.startMS, req.endMS = start, end
			return req, nil
		}
	}
	return req, invalidAnalysisRange(req.source, "Use both whole-millisecond bounds with 0 <= START_MS < END_MS.")
}

func invalidAnalysisRange(source, message string) *commandError {
	inspect := "cue probe FILE"
	if strings.HasPrefix(source, project.TakePrefix) {
		inspect = "cue show take:ID"
	}
	return &commandError{Code: "INVALID_ANALYSIS_RANGE", Message: message, Subject: source,
		Hint: "Check the duration with " + inspect + " and choose a nonempty range within it."}
}

type analysisMeasurement struct {
	media.SignalAnalysis
	Ref string `json:"ref,omitempty"`
}

func analyze(override string, args []string) (any, *commandError) {
	parts := [][]string{args}
	if split := slices.Index(args, "--compare"); split >= 0 {
		parts = [][]string{args[:split], args[split+1:]}
	}
	requests := make([]analysisRequest, 0, len(parts))
	var refs []string
	for _, part := range parts {
		req, diagnostic := parseAnalysisRange(part)
		if diagnostic != nil {
			return nil, diagnostic
		}
		requests = append(requests, req)
		if strings.HasPrefix(req.source, project.TakePrefix) {
			refs = append(refs, req.source)
		}
	}

	var p *project.Project
	var identity *project.Identity
	var takes map[string]project.Take
	if len(refs) != 0 {
		var diagnostic *commandError
		p, diagnostic = resolveProject(override)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer p.Close()
		id, resolved, err := p.ReelTakes(refs)
		if err != nil {
			return nil, projectError(err)
		}
		identity, takes = &id, resolved
	}

	inputs := make([]analysisInput, 0, len(requests))
	for _, req := range requests {
		input, diagnostic := openAnalysisInput(p, takes[req.source], req)
		if diagnostic != nil {
			return nil, diagnostic
		}
		defer input.file.Close()
		inputs = append(inputs, input)
	}
	primary, diagnostic := inputs[0].measure()
	if diagnostic != nil {
		return nil, diagnostic
	}
	var compare *analysisMeasurement
	if len(inputs) == 2 {
		measurement, diagnostic := inputs[1].measure()
		if diagnostic != nil {
			return nil, diagnostic
		}
		compare = &measurement
	}
	next := []string{"listen", requests[0].source}
	if req := requests[0]; req.endMS != 0 {
		next = append(next, strconv.FormatInt(req.startMS, 10), strconv.FormatInt(req.endMS, 10))
	}
	if primary.Ref != "" {
		next = scopedArgs(override, next...)
	}
	return struct {
		*project.Identity
		analysisMeasurement
		Compare  *analysisMeasurement `json:"compare,omitempty"`
		NextArgs []string             `json:"next_args"`
		Guidance string               `json:"guidance"`
	}{identity, primary, compare, next,
		"Tone estimates and attack candidates point to times to audition. Listen to the audio and its surrounding context before identifying a sound."}, nil
}

type analysisInput struct {
	file              *os.File
	source            media.AnalysisSource
	label             string
	take              project.Take
	start, end, endMS int64
}

func openAnalysisInput(p *project.Project, take project.Take, req analysisRequest) (analysisInput, *commandError) {
	input := analysisInput{label: req.source, take: take}
	var err error
	if take.Ref != "" {
		input.file, err = p.OpenTakeOriginal(take)
	} else {
		input.file, err = media.OpenAudio(req.source)
	}
	if err != nil {
		return analysisInput{}, input.readError(err)
	}
	input.source, err = media.InspectAnalysisSource(input.file, req.source)
	if err != nil {
		input.file.Close()
		return analysisInput{}, input.readError(err)
	}
	if take.Ref != "" && (input.source.SampleRate != take.SampleRate || input.source.Frames != take.Frames || input.source.Channels != take.Channels) {
		input.file.Close()
		return analysisInput{}, staleTakeSource(take.Ref)
	}
	input.end, input.endMS = input.source.Frames, input.source.DurationMS
	if req.endMS != 0 {
		start, end, valid := input.source.WindowAtMS(req.startMS, req.endMS)
		if !valid {
			input.file.Close()
			return analysisInput{}, invalidAnalysisRange(req.source, "The selected range is empty or exceeds the source duration.")
		}
		input.start, input.end, input.endMS = start, end, req.endMS
	}
	return input, nil
}

func (i analysisInput) readError(err error) *commandError {
	if i.take.Ref != "" {
		return staleTakeSource(i.take.Ref)
	}
	return audioError(i.label, err)
}

func (i analysisInput) measure() (analysisMeasurement, *commandError) {
	if i.take.Ref != "" {
		// Verify the retained identity over raw bytes using the same open file.
		// WAV sample analysis still reads PCM only within the requested interval.
		actual, err := media.Digest(i.file)
		if err != nil || actual != i.take.Digest {
			return analysisMeasurement{}, staleTakeSource(i.take.Ref)
		}
	}
	result, err := i.source.Analyze(i.start, i.end, i.endMS)
	if err != nil {
		return analysisMeasurement{}, i.readError(err)
	}
	return analysisMeasurement{SignalAnalysis: result, Ref: i.take.Ref}, nil
}
