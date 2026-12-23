# Compare pause lengths using the same synthetic room tone for each option.
scene = project.scene("01")
base = scene.edit.audio
room = base.clip(1000, 1200)

def audition_repairs():
    options = []
    listen(base.clip(1050, 2350), label="Original")
    for extra_ms in [40, 100, 180]:
        label = "Add %d ms of room tone" % extra_ms
        # Each join consumes 10 ms of overlap.
        corrected = base.insert(1400, room.clip(0, extra_ms + 20), crossfade_ms=10)
        candidate = scene.candidate(label=label, edit=corrected)
        candidate.listen(1050, 2350 + extra_ms)
        options.append({"label": label, "added_ms": extra_ms})
    report({"scene": "scene:" + scene.id, "options": options})

audition_repairs()
