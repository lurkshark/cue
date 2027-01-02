package project

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/lurkshark/cue/packages/mix"
)

// AudioRecipe describes immutable working audio independently of its playback
// origin. Native source boundaries and working-clock boundaries differ.
type AudioRecipe struct {
	Operation                  string
	Asset                      audioAsset
	Frames, SourceFrames, Rate int64
	Times                      map[string]int64
	Numbers                    map[string]float64
	Reflections                []RecipeReflection
	Inputs                     []*AudioRecipe
}

type RecipeReflection struct {
	Delay     int64
	Gain, Pan float64
	Lowpass   *float64
}

type savedRecipeNode struct {
	Operation    string             `json:"operation"`
	Asset        *audioAsset        `json:"asset,omitempty"`
	Frames       int64              `json:"frames"`
	SourceFrames int64              `json:"source_frames,omitempty"`
	Rate         int64              `json:"rate,omitempty"`
	Times        map[string]int64   `json:"times,omitempty"`
	Numbers      map[string]float64 `json:"numbers,omitempty"`
	Reflections  []RecipeReflection `json:"reflections,omitempty"`
	Inputs       []int              `json:"inputs,omitempty"`
}

type savedRecipe []savedRecipeNode

func (nodes savedRecipe) equal(other savedRecipe) bool {
	if len(nodes) == 0 || len(other) == 0 {
		return len(nodes) == len(other)
	}
	// Identical inputs can be shared or built separately. Compare the recipe
	// from its root using the same identity for structurally identical nodes.
	identities := make(map[string]int)
	rootID := func(recipe savedRecipe) int {
		ids := make([]int, len(recipe))
		for i, node := range recipe {
			inputs := node.Inputs
			node.Inputs = make([]int, len(inputs))
			for j, input := range inputs {
				if input < 0 || input >= i {
					return 0
				}
				node.Inputs[j] = ids[input]
			}
			data, err := json.Marshal(node)
			if err != nil {
				return 0
			}
			key := string(data)
			id, found := identities[key]
			if !found {
				id = len(identities) + 1
				identities[key] = id
			}
			ids[i] = id
		}
		return ids[len(ids)-1]
	}
	id := rootID(nodes)
	return id != 0 && id == rootID(other)
}

func recipeForSource(asset audioAsset, facts mix.Facts, value mix.Value) *AudioRecipe {
	return &AudioRecipe{Operation: "source", Asset: asset, Frames: value.Frames(), SourceFrames: facts.Frames, Rate: facts.SampleRate}
}

func (r *AudioRecipe) saved() (savedRecipe, error) {
	var nodes savedRecipe
	indices := make(map[*AudioRecipe]int)
	var add func(*AudioRecipe) (int, error)
	add = func(recipe *AudioRecipe) (int, error) {
		if recipe == nil {
			return 0, fmt.Errorf("use only the selected take, project sounds and silence")
		}
		if index, found := indices[recipe]; found {
			return index, nil
		}
		node := savedRecipeNode{Operation: recipe.Operation, Frames: recipe.Frames, Times: recipe.Times,
			Numbers: recipe.Numbers, Reflections: recipe.Reflections}
		if recipe.Operation == "source" {
			node.Asset = &recipe.Asset
			node.SourceFrames, node.Rate = recipe.SourceFrames, recipe.Rate
		}
		for _, input := range recipe.Inputs {
			index, err := add(input)
			if err != nil {
				return 0, err
			}
			node.Inputs = append(node.Inputs, index)
		}
		index := len(nodes)
		indices[recipe] = index
		nodes = append(nodes, node)
		return index, nil
	}
	_, err := add(r)
	return nodes, err
}

func (nodes savedRecipe) shape() (*AudioRecipe, error) {
	if len(nodes) == 0 {
		return nil, ErrInvalidPerformanceEdit
	}
	recipes := make([]*AudioRecipe, 0, len(nodes))
	for _, node := range nodes {
		recipe := &AudioRecipe{Operation: node.Operation, Frames: node.Frames, SourceFrames: node.SourceFrames,
			Rate: node.Rate, Times: node.Times, Numbers: node.Numbers, Reflections: node.Reflections}
		if node.Asset != nil {
			recipe.Asset = *node.Asset
		}
		for _, index := range node.Inputs {
			if index < 0 || index >= len(recipes) {
				return nil, ErrInvalidPerformanceEdit
			}
			recipe.Inputs = append(recipe.Inputs, recipes[index])
		}
		recipes = append(recipes, recipe)
	}
	return recipes[len(recipes)-1], nil
}

func (nodes savedRecipe) open(openSource func(audioAsset) (ScriptAudio, error)) (ScriptAudio, error) {
	if len(nodes) == 0 {
		return ScriptAudio{}, ErrInvalidPerformanceEdit
	}
	values := make([]ScriptAudio, 0, len(nodes))
	for _, node := range nodes {
		var audio ScriptAudio
		var err error
		if node.Asset != nil {
			audio, err = openSource(*node.Asset)
		} else {
			inputs := make([]ScriptAudio, 0, len(node.Inputs))
			for _, index := range node.Inputs {
				if index < 0 || index >= len(values) {
					return ScriptAudio{}, ErrInvalidPerformanceEdit
				}
				inputs = append(inputs, values[index])
			}
			audio, err = BuildAudio(node.Operation, node.Times, node.Numbers, node.Reflections, inputs)
		}
		if err != nil {
			return ScriptAudio{}, err
		}
		if audio.Value.Frames() != node.Frames {
			return ScriptAudio{}, ErrInvalidPerformanceEdit
		}
		values = append(values, audio)
	}
	return values[len(values)-1], nil
}

func BuildAudio(op string, times map[string]int64, numbers map[string]float64, reflections []RecipeReflection, inputs []ScriptAudio) (ScriptAudio, error) {
	values := make([]mix.Value, len(inputs))
	recipe := &AudioRecipe{Operation: op, Times: times, Numbers: numbers, Reflections: reflections, Inputs: make([]*AudioRecipe, len(inputs))}
	for i, input := range inputs {
		values[i], recipe.Inputs[i] = input.Value, input.Recipe
	}
	value, err := applyAudioRecipe(op, times, numbers, reflections, values)
	if err != nil {
		return ScriptAudio{}, err
	}
	recipe.Frames = value.Frames()
	audio := ScriptAudio{Value: value, Recipe: recipe, Origin: AudioOrigin{Kind: "edit"}}
	if op == "clip" {
		audio = inputs[0].ClipForPlayback(value, times["start_ms"], times["end_ms"])
	} else if len(inputs) > 0 && op != "concat" {
		audio = inputs[0].EditedForPlayback(value)
	}
	if op != "clip" && slices.ContainsFunc(inputs, func(a ScriptAudio) bool { return a.deferredValue != nil }) {
		audio.deferredValue = recipe.deferred(inputs)
	}
	audio.Recipe = recipe
	return audio, nil
}

func (r AudioRecipe) deferred(inputs []ScriptAudio) func([]ReviewSpan, mix.ReadOptions) (mix.Value, error) {
	// Use the existing edit clock mapper to select the required window of each
	// immediate input, even if that input has no persistent edit recipe.
	r.Inputs = make([]*AudioRecipe, len(inputs))
	positions := make(map[*AudioRecipe]int, len(inputs))
	for i, input := range inputs {
		part := &AudioRecipe{Frames: input.Value.Frames()}
		r.Inputs[i], positions[part] = part, i
	}
	return func(windows []ReviewSpan, options mix.ReadOptions) (mix.Value, error) {
		needed := make([][]ReviewSpan, len(inputs))
		for _, window := range windows {
			err := r.windows(window.StartFrame, window.EndFrame, func(part recipeWindow) error {
				i, found := positions[part.input]
				if !found || inputs[i].deferredValue == nil {
					return nil
				}
				start := max(window.StartFrame, part.start) - part.start
				end := min(window.EndFrame-part.start, part.frames)
				if r.Operation == "lowpass" || r.Operation == "highpass" || part.reflection != nil && part.reflection.Lowpass != nil {
					// The mix filter warms up from an earlier half-second boundary.
					const history = mix.WorkingRate / 2
					start = max(0, start/history-1) * history
				}
				needed[i] = append(needed[i], ReviewSpan{start + part.offset, end + part.offset})
				if len(needed[i]) > editMapWorkLimit {
					return ErrEditMapSize
				}
				return nil
			})
			if err != nil {
				return mix.Value{}, err
			}
		}
		values := make([]mix.Value, len(inputs))
		for i, input := range inputs {
			values[i] = input.Value
			if len(needed[i]) == 0 {
				continue
			}
			var err error
			values[i], err = input.deferredValue(mergeEditSpans(needed[i]), options)
			if err != nil {
				return mix.Value{}, err
			}
		}
		return applyAudioRecipe(r.Operation, r.Times, r.Numbers, r.Reflections, values)
	}
}

func applyAudioRecipe(op string, t map[string]int64, n map[string]float64, taps []RecipeReflection, inputs []mix.Value) (mix.Value, error) {
	switch op {
	case "silence":
		return mix.Silence(t["ms"])
	case "concat":
		gap, overlap := t["gap_ms"], t["crossfade_ms"]
		if gap < 0 || overlap < 0 || gap > 0 && overlap > 0 {
			return mix.Value{}, fmt.Errorf("gap and crossfade must be nonnegative and only one can be nonzero")
		}
		parts := make([]mix.JoinPart, len(inputs))
		for i, input := range inputs {
			parts[i].Value = input
			if i != 0 {
				parts[i].Gap, parts[i].Overlap = gap, overlap
			}
		}
		return mix.Concat(parts)
	}
	if len(inputs) == 0 {
		return mix.Value{}, ErrInvalidPerformanceEdit
	}
	v := inputs[0]
	start, end, overlap := t["start_ms"], t["end_ms"], t["crossfade_ms"]
	switch op {
	case "clip":
		return v.Clip(start, end)
	case "repeat":
		return v.Repeat(t["count"], overlap)
	case "remove", "replace":
		return spliceRecipe(v, inputs[1:], start, end, overlap)
	case "insert":
		return v.Insert(t["at_ms"], inputs[1], overlap)
	case "mix":
		return mix.Mix(v, []mix.PlacedSound{{Value: inputs[1], Start: t["at_ms"]}})
	case "fade":
		return v.Fade(t["in_ms"], t["out_ms"])
	case "envelope":
		fade := t["fade_ms"]
		return v.Envelope([]mix.EnvelopeInterval{{Start: start, End: end, Target: math.Pow(10, n["gain_db"]/20), FadeIn: fade, FadeOut: fade}})
	case "pan":
		var end *float64
		if value, found := n["end"]; found {
			end = &value
		}
		return v.Pan(n["position"], end)
	case "reflections":
		return reflectRecipe(v, taps)
	case "gain":
		return v.Gain(n["db"])
	case "lowpass":
		return v.Lowpass(n["hz"])
	case "highpass":
		return v.Highpass(n["hz"])
	case "width":
		return v.Width(n["amount"])
	}
	return mix.Value{}, fmt.Errorf("unknown audio recipe operation %q", op)
}

func spliceRecipe(v mix.Value, replacement []mix.Value, start, end, overlap int64) (mix.Value, error) {
	if _, err := v.Clip(start, end); err != nil {
		return mix.Value{}, err
	}
	if overlap < 0 {
		return mix.Value{}, fmt.Errorf("crossfade must be nonnegative")
	}
	if overlap == 0 {
		if len(replacement) != 0 {
			return v.Replace(start, end, replacement[0])
		}
		return v.Remove(start, end)
	}
	var parts []mix.JoinPart
	appendPart := func(value mix.Value) {
		part := mix.JoinPart{Value: value}
		if len(parts) != 0 {
			part.Overlap = overlap
		}
		parts = append(parts, part)
	}
	if start > 0 {
		head, _ := v.Clip(0, start)
		appendPart(head)
	}
	if len(replacement) != 0 && replacement[0].Frames() != 0 {
		appendPart(replacement[0])
	}
	if end < v.Frames() {
		tail, _ := v.Clip(end, v.Frames())
		appendPart(tail)
	}
	if len(parts) == 0 {
		return mix.Silence(0)
	}
	return mix.Concat(parts)
}

func reflectRecipe(v mix.Value, inputs []RecipeReflection) (mix.Value, error) {
	taps := make([]mix.Reflection, 0, len(inputs))
	exactMS := true
	const framesPerMS = mix.WorkingRate / 1000
	for _, tap := range inputs {
		taps = append(taps, mix.Reflection{DelayMS: tap.Delay / framesPerMS, GainDB: tap.Gain, Pan: tap.Pan, LowpassHz: tap.Lowpass})
		exactMS = exactMS && tap.Delay%framesPerMS == 0
	}
	if exactMS {
		return v.Reflections(taps)
	}
	if v.Frames() == 0 {
		return v, nil
	}
	mono, err := v.Width(0)
	if err != nil {
		return mix.Value{}, err
	}
	returns := make([]mix.PlacedSound, 0, len(inputs))
	for _, tap := range inputs {
		value := mono
		if tap.Lowpass != nil {
			value, err = value.Lowpass(*tap.Lowpass)
			if err != nil {
				return mix.Value{}, err
			}
		}
		returns = append(returns, mix.PlacedSound{Value: value, Start: tap.Delay, GainDB: tap.Gain, Pan: tap.Pan})
	}
	return mix.Mix(v, returns)
}
