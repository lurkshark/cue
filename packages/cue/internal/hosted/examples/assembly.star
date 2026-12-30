# Use a fresh two-scene integrated project with synthetic performance takes
# of at least 3 seconds each and a 320 ms synthetic bell saved as sound:bell.
first = project.scene("01")
second = project.scene("02")
program = project.program

def assemble():
    # Always start from the selected takes so a second run repeats no cuts.
    base = first.take("performance").audio
    first.set_edit(audio.join([base.clip(0, 1000), base.remove(0, 1200)], crossfade_ms=10))
    second.set_edit(second.take("performance").audio.gain(-2))
    listen(base.clip(500, 1700), label="Before the cut")
    listen(first.edit.audio.clip(500, 1500), label="After the cut")

    # With no chapter gap, the second strike begins 100 ms before scene 02.
    change_ms = first.edit.duration_ms
    edit = program.edit()
    edit["placements"] = [
        {"id": "opening-bell", "sound_id": "bell", "at_ms": 0, "gain_db": -6},
        {"id": "bridge-bell", "sound_id": "bell", "at_ms": change_ms - 100, "gain_db": -6},
    ]
    program.set_edit(edit)
    master = program.master({"loudness_lufs": -16, "true_peak_dbtp": -1})
    listen(master.clip(change_ms - 500, change_ms + 700), label="Bell across the chapter change")
    report({"scene_01_ms": change_ms, "master": master})

assemble()
