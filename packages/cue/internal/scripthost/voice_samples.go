package scripthost

import (
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const voiceSampleExample = `project.voice("keeper").add_sample(files["recording"].audio, label="Pronunciation example")`
const voiceReferenceExample = `project.voice("keeper").set_reference(files["recording"].audio)`
const voiceRequired = "Use a project with voice keeper."
const voiceReferenceRequired = voiceRequired + " Apply a change setting its reference with --permit-generation keeper."

func (h *host) bindVoiceAudio(members map[string]script.Operation) {
	members["add_sample"] = document(authoringMethod([]script.Parameter{
		parameter("audio", "Audio", false), parameter("label", "string", false),
	}, true, h.addVoiceSample), "voice.add_sample(audio, label)", "Stage a labeled recording for listening in insertion order.", "None", audioUnits,
		requiring(voiceSampleExample, voiceRequired+" "+namedAudioRequired), "INVALID_SAMPLE_LABEL", "STALE_AUDIO_SOURCE")
	members["samples"] = document(memberProperty(h.voiceSamples), "voice.samples",
		"Read the voice's listening samples in insertion order.", "list of voice_sample", unitless,
		requiring(`report(project.voice("keeper").samples)`, voiceRequired))
	members["set_reference"] = document(authoringMethod([]script.Parameter{
		{Name: "audio_or_take", Types: []string{"Audio", "take"}},
	}, true, h.setVoiceReference), "voice.set_reference(audio_or_take)",
		"Stage a whole generation recording. Apply requires --permit-generation for this voice and records the reason.",
		"None", "2 to 30 seconds", requiring(voiceReferenceExample, voiceRequired+" Pass a 2 to 30 second nonsilent WAV or MP3 with --file recording=PATH."),
		"INVALID_GENERATION_REFERENCE", "REFERENCE_DURATION", "SILENT_AUDIO", "STALE_AUDIO_SOURCE", "GENERATION_PERMISSION_REQUIRED")
	members["clear_reference"] = document(stringMethod("reason", true, h.clearVoiceReference), "voice.clear_reference(reason)",
		"Stage withdrawal of permission and retain the recording for listening.", "None", unitless,
		requiring(`project.voice("keeper").clear_reference("The speaker withdrew permission")`, voiceReferenceRequired),
		"REASON_REQUIRED", "GENERATION_REFERENCE_REQUIRED")
	members["generation_ref"] = document(memberProperty(h.voiceReference), "voice.generation_ref",
		"Read the staged or active recording selected for generation.", "generation_ref or None", "Milliseconds",
		requiring(`report(project.voice("keeper").generation_ref)`, voiceRequired))
}

func (h *host) addVoiceSample(call *script.Call) (any, error) {
	voice := call.Receiver.Data.(voiceView)
	if voice.base {
		return nil, errReadOnlyView
	}
	label := call.Arguments["label"].(string)
	if _, err := call.ReserveMemory(int64(len(label)) + 384); err != nil {
		return nil, err
	}
	audio := call.Arguments["audio"].(*script.Object).Data.(audioValue)
	defer h.pauseAudioClock(call)()
	return nil, voice.run.AddVoiceSample(call.Context, voice.id, audio.ScriptAudio, label, &h.audioWork)
}

func (h *host) setVoiceReference(call *script.Call) (any, error) {
	voice := call.Receiver.Data.(voiceView)
	if voice.base {
		return nil, errReadOnlyView
	}
	if _, err := call.ReserveMemory(512); err != nil {
		return nil, err
	}
	var audio project.ScriptAudio
	switch value := call.Arguments["audio_or_take"].(*script.Object).Data.(type) {
	case takeView:
		take, err := voice.run.Take(value.take.Ref, value.base)
		if err != nil {
			return nil, err
		}
		audio, err = voice.run.TakeAudio(call.Context, take, value.base)
		if err != nil {
			return nil, err
		}
	case audioValue:
		audio = value.ScriptAudio
	}
	defer h.pauseAudioClock(call)()
	return nil, voice.run.SetVoiceGenerationReference(call.Context, voice.id, audio, &h.audioWork)
}

func (h *host) clearVoiceReference(call *script.Call) (any, error) {
	voice := call.Receiver.Data.(voiceView)
	if voice.base {
		return nil, errReadOnlyView
	}
	reason := call.Arguments["reason"].(string)
	if _, err := call.ReserveMemory(int64(len(reason)) + 640); err != nil {
		return nil, err
	}
	return nil, voice.run.ClearVoiceGenerationReference(voice.id, reason)
}

type voiceSampleView struct {
	voice  voiceView
	sample project.ListeningSample
	fields record
}

func (v voiceSampleView) result() (any, error) { return v.fields.result() }

func (h *host) voiceSamples(call *script.Call) (any, error) {
	voice := call.Receiver.Data.(voiceView)
	samples, err := voice.run.VoiceSamples(voice.id, voice.base)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(samples))
	for i, sample := range samples {
		if _, err := call.ReserveMemory(int64(len(sample.Label)) + 512); err != nil {
			return nil, err
		}
		if err := call.Check(); err != nil {
			return nil, err
		}
		ref := "voice-sample:" + voice.id + ":" + strconv.Itoa(i+1)
		items = append(items, &script.Object{Type: "voice_sample", Key: ref, Data: voiceSampleView{
			voice: voice, sample: sample, fields: record{"ref": ref, "revision": h.id.Revision, "label": sample.Label},
		}})
	}
	return items, nil
}

type generationRefView struct {
	ref    project.GenerationReference
	fields record
}

func (v generationRefView) result() (any, error) { return v.fields.result() }

func (h *host) voiceReference(call *script.Call) (any, error) {
	voice := call.Receiver.Data.(voiceView)
	ref, err := voice.run.VoiceGenerationReference(voice.id, voice.base)
	if err != nil || ref == nil {
		return nil, err
	}
	key := "voice-reference:" + voice.id
	return &script.Object{Type: "generation_ref", Key: key, Data: generationRefView{
		ref: *ref, fields: record{"ref": key, "revision": h.id.Revision, "duration_ms": ref.DurationMS, "permitted": ref.Permitted},
	}}, nil
}

func (h *host) voiceAudioTypes(types map[string]script.ObjectType) {
	const sampleRequired = voiceRequired + " Add a listening sample first."
	const sample = `project.voice("keeper").samples[0]`
	types["voice_sample"] = withSummary(map[string]script.Operation{
		"label": document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(voiceSampleView).sample.Label, nil
		}), "voice_sample.label", "Read the sample's listening label.", "string", unitless,
			requiring("report("+sample+".label)", sampleRequired)),
		"audio": document(memberProperty(func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(voiceSampleView)
			audio, err := view.voice.run.VoiceSampleAudio(call.Context, view.voice.id, view.sample, view.voice.base)
			if err != nil {
				return nil, err
			}
			return audioObject(audio), nil
		}), "voice_sample.audio", "Read the retained sample as playable audio.", "Audio", audioUnits,
			requiring("report("+sample+".audio)", sampleRequired), "STALE_AUDIO_SOURCE"),
	}, "voice_sample", requiring("report("+sample+".summary())", sampleRequired))
	const ref = `project.voice("keeper").generation_ref`
	members := make(map[string]script.Operation)
	for _, field := range []struct {
		name, description, returns, units string
		read                              func(project.GenerationReference) any
	}{
		{"digest", "Read the digest of the prepared WAV sent to the provider.", "string", unitless, func(r project.GenerationReference) any { return r.Digest }},
		{"source_digest", "Read the digest of the retained original file.", "string", unitless, func(r project.GenerationReference) any { return r.SourceDigest }},
		{"duration_ms", "Read the original recording duration.", "integer", "Milliseconds", func(r project.GenerationReference) any { return r.DurationMS }},
		{"permitted", "Read whether the recording is permitted for generation in this project.", "boolean", unitless, func(r project.GenerationReference) any { return r.Permitted }},
	} {
		members[field.name] = document(memberProperty(func(call *script.Call) (any, error) {
			return field.read(call.Receiver.Data.(generationRefView).ref), nil
		}), "generation_ref."+field.name, field.description, field.returns, field.units,
			requiring("report("+ref+"."+field.name+")", voiceReferenceRequired))
	}
	types["generation_ref"] = withSummary(members, "generation_ref", requiring("report("+ref+".summary())", voiceReferenceRequired))
}
