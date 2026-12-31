program = project.program
edit = program.edit()

# For this integrated example, probe the current dry performance to get
# the same digest as scene 02's dry_digest in cue program --check.
second = project.scene("02")
edit["dry_pins"]["02"] = review.probe(second.edit.audio)["digest"]
edit["placements"].append({
    "id": "lead-in",
    "sound_id": "bell",
    "chapter": "02",
    "offset_ms": -100,
    "gain_db": -6,
})
program.set_edit(edit)
