# Audition one dry bell with settings derived from each scene's location.
bell = project.sound("bell").audio

def compare_locations():
    locations = []
    for scene_id in ["01", "02"]:
        scene = project.scene(scene_id)
        if not scene.location or scene.exterior == None:
            fail("Set location and exterior on scene " + scene.id)
        if scene.exterior:
            settings = {"gain_db": -3, "acoustics": {"highpass_hz": 160}}
        else:
            settings = {"gain_db": -6, "acoustics": {
                "lowpass_hz": 4200,
                "reflections": [{"delay_ms": 38, "gain_db": -13, "pan": -0.35}],
            }}
        label = "Bell at " + scene.location
        listen(audio.treat(bell, **settings), label=label)
        locations.append({"scene": "scene:" + scene.id, "label": label, "treatment": settings})
    report({"sound": "sound:bell", "dry": bell, "locations": locations})

compare_locations()
