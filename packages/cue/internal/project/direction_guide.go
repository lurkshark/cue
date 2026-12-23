package project

func (s Strategy) directionGuide() string {
	switch s.Performance.Adapter {
	case seedScene:
		return seedSceneGuide
	case drama:
		return dramaGuide
	default:
		return ""
	}
}

const seedSceneGuide = `Integrated Seed compiles one performance prompt. The cast field pairs each numbered reference slot with a voice name and direction. The sounds field is the full timeline in cue order, including dialogue, effects, ambience, and pauses. The notes field adds recording constraints, the beat, location, and scene notes. Add music separately during finishing.

Keep canonical dialogue text as plain spoken words with punctuation. Write a plain whole-turn instruction in delivery, or repeat the full line in delivery with inline acting notes in square brackets. Removing those notes must leave the canonical words and punctuation before pronunciation readings are applied. Avoid SSML and nested, empty, or unbalanced tags. Keep a multiword glossary phrase together and put an acting note before or after it.

Author starts and durations in whole milliseconds. Use positive duration_ms for effects, ambience, and pauses. Set start_ms only for explicit starts. Cue renders those times in seconds and leaves unspecified starts to cue order. Keep explicit foreground starts in cue order. An ambience bed may overlap them.

Cue assigns @Audio1 onward in first-speaking order, one slot per voice, reusing its slot on later lines. Each speaking voice needs a verified, nonsilent WAV generation reference with explicit permission. See cue help reference for the binding command. Listening samples stay local. Use cue prompts 01 to inspect the ordered slots and WAV digests.

Example. Give Mara the canonical text “You found the key.” and delivery “[quietly] You found the key.” Place a key scrape at 800 ms for 250 ms before her line. With Mara as the first speaker, the timeline includes
  (at 0 s for 5 s) Ambience: Low hallway hum.
  (at 0.8 s for 0.25 s) Sound effect: A key scrapes across tile.
  @Audio1: [quietly] You found the key.
  (for 0.5 s) Pause: Let the discovery settle.

Correction. Move the acting tag out of canonical text if it reads “[quietly] You found the key.” Save “You found the key.” as text and keep the tagged line in delivery.`

const dramaGuide = `Layered Drama compiles the performance as ordered voice and directed text pairs. Set fish_id on every speaking voice card. That Fish voice ID supplies the voice. The text uses the direction, delivery, and reading fields. Cue brackets the card direction and any plain whole-turn delivery. For inline delivery, the reading holds the full directed line with its square-bracketed acting notes and the delivery field is empty. No audio attachments go into the Drama request.

Keep canonical dialogue text as plain spoken words with punctuation. For inline acting notes, strip the brackets and their contents to check that the remaining words and punctuation match the canonical line before pronunciation readings apply. Avoid SSML and nested, empty, or unbalanced tags. Put notes beside a multiword glossary phrase so the reading can be applied to the whole phrase.

Author timing in whole milliseconds and keep explicit foreground starts in cue order. Use pauses and sound placement timing for assembly. With a Seed sound route configured for the cue kind, Cue compiles one isolated job per effect or ambience cue, keyed by cue ID. Its prompt uses duration in decimal seconds and the sound description. Those jobs use no voice attachments. For a cue kind without a route, supply a local recording. Import score separately and mix the layers after recording.

Example. With fish_id set and “Warm and clear” as Mara's card direction, use “You found the key.” as canonical text and “[quietly] You found the key.” as delivery. The default Drama template yields this directed text for her Fish voice ID
  [Warm and clear]

  [quietly] You found the key.
Give the separate key scrape cue a duration_ms of 250 and the description “A key scrapes across tile.” The Seed sound prompt asks for a 0.25 s effect. Place the scrape before Mara's line during assembly.

Correction. Replace the nested tags in “[quietly [relieved]] You found the key.” with “[quietly, relieved] You found the key.” Keep the canonical line unchanged.`
