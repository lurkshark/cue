package project

func (r *ChangeRun) ProductionAudition(voice, text, scene, cue string, direction *string, base bool, options CompileOptions) (ProductionJob, error) {
	if _, err := r.Voice(voice, base, true); err != nil {
		return ProductionJob{}, err
	}
	if scene != "" {
		if _, err := r.Scene(scene, base, true); err != nil {
			return ProductionJob{}, err
		}
	}
	inputs, err := r.productionInputs(base, true, options)
	if err != nil {
		return ProductionJob{}, err
	}
	request, err := inputs.inspect.productionAudition(voice, text, scene, cue, direction)
	if err != nil {
		return ProductionJob{}, err
	}
	return r.productionSampleJob("", request, inputs)
}

func (v *Inspection) productionAudition(voice, text, scene, cue string, direction *string) (CompiledRequest, error) {
	if scene != "" {
		line, err := v.Scene(scene)
		if err != nil {
			return CompiledRequest{}, err
		}
		index, err := dialogueIndex(line.Scene, cue)
		if err != nil {
			return CompiledRequest{}, sceneProblem(ErrAuditionLine, cue, "choose one spoken dialogue line")
		}
		text = line.Cues[index].Text
	}
	request, err := v.CompileRoleAudition(voice, text, direction)
	if err == nil {
		request.audition.InputScene, request.audition.InputCue = scene, cue
	}
	return request, err
}

func (r *ChangeRun) ProductionLineTest(voice, scene, cue, term string, base bool, options CompileOptions) (ProductionJob, error) {
	if _, err := r.Voice(voice, base, true); err != nil {
		return ProductionJob{}, err
	}
	if _, err := r.Scene(scene, base, true); err != nil {
		return ProductionJob{}, err
	}
	if err := r.observe(voiceReferencePrefix + voice); err != nil {
		return ProductionJob{}, err
	}
	if !base {
		if edit, staged := r.voiceGeneration[voice]; staged && !edit.Renewal {
			return ProductionJob{}, sceneProblem(ErrGenerationReferenceRequired, voice, "apply a permitted reference for the voice before testing its reading")
		}
	}
	inputs, err := r.productionInputs(base, true, options)
	if err != nil {
		return ProductionJob{}, err
	}
	request, _, err := inputs.inspect.compileVoiceLineTest(scene, cue, voice, term, inputs.options)
	if err != nil {
		return ProductionJob{}, err
	}
	return r.productionSampleJob(scene, request, inputs)
}

func (r *ChangeRun) productionSampleJob(scene string, request CompiledRequest, inputs productionInputs) (ProductionJob, error) {
	job := ProductionJob{Job: request.Job, Digest: request.RequestDigest, Request: request}
	state, err := r.productionAvailability(scene, "", request, inputs.integrity, inputs.options)
	if err != nil {
		return job, err
	}
	job.setAvailability(state)
	if job.Action == "" {
		job.Action = "record"
		_, reserve, _ := productionRequestPrice(request)
		job.ReserveMicros = &reserve
	}
	return job, nil
}

func (r CompiledRequest) Guidance() string { return r.guidance }
