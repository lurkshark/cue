# Compare the historical attachment digest with the live generation binding.
voice = project.voice("pilot")

def audit():
    outdated = []
    unassessed = []
    outdated_count = 0
    unassessed_count = 0
    current_digest = voice.generation_digest
    for scene in project.scenes:
        take = scene.take("performance")
        if take == None:
            continue
        refs = take.request_references()
        evidence = {"scene": "scene:" + scene.id, "take": "take:" + take.id}
        if refs == None:
            if voice.id in scene.script.summary()["roles"]:
                unassessed_count += 1
                if len(unassessed) < 20:
                    unassessed.append(evidence)
        else:
            for ref in refs:
                if ref["voice"] == voice.id and ref["digest"] != current_digest:
                    outdated_count += 1
                    if len(outdated) < 20:
                        evidence.update(used_digest=ref["digest"], current_digest=current_digest)
                        outdated.append(evidence)
                    break
    report({
        "voice": voice.id,
        "outdated": outdated,
        "unassessed": unassessed,
        "outdated_count": outdated_count,
        "unassessed_count": unassessed_count,
    })

audit()
