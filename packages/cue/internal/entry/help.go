package entry

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/hosted"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	reviewJoinsGuidance   = " Use cue run " + reviewJoinsRef + " --arg scene=01 to hear every join in the scene. The recipe needs a scene with a saved edit and plays nothing when the edit has no joins."
	recordedSceneGuidance = " In consultative mode ask the producer before changing each active scene with a selected recording. Use the current token from cue status to report the choice with cue decide scene:ID TOKEN revise --actor producer --reason TEXT."
	importSourceUsage     = "cue [--project DIR] import source PATH --id ID"
	importVoiceUsage      = "cue [--project DIR] import voice FILE --id ID [--base REV]"
	importSceneUsage      = "cue [--project DIR] import scene FILE --id ID [--base REV]"
	importDocumentUsage   = "cue [--project DIR] import document PATH --id brief --base REV"
	importTakeUsage       = "cue [--project DIR] import take FILE --scene ID --job JOB --id TAKE"
	importStrategyUsage   = "cue [--project DIR] import strategy FILE --id NAME@N"
	importTranscriptUsage = "cue [--project DIR] import transcript FILE --take ID"
	importReceiptUsage    = "cue [--project DIR] import receipt FILE --take ID"
	importAuditionUsage   = "cue [--project DIR] import audition FILE --quote QUOTE --receipt RECEIPT"
)

type helpEntry struct {
	Topic       string   `json:"topic"`
	Usage       []string `json:"usage"`
	Description string   `json:"description"`
	Examples    []string `json:"examples"`
}

var helpEntries = []helpEntry{
	{
		"mcp", []string{"cue mcp"},
		"Configure a local MCP server in your client with command cue and argument mcp, using stdin and stdout. Start in the desired project or pass --project PATH in args. Call the read-only listen tool with args for listen, review, compare, reel or audition. Supply stdin for a plan read from -. Each audio_url remains in the JSON text and the matching WAV follows as audio. The agent hears it only if its model accepts audio. Run edits, heard reports, exports and byte-limited requests in the CLI.",
		[]string{`{"mcpServers":{"cue":{"command":"cue","args":["mcp"]}}}`, `{"args":["listen","take:01","--stereo"]}`},
	},
	workflowHelp,
	assemblyHelp,
	{
		"help", []string{"cue help [TOPIC]", "cue COMMAND --help", "cue --help"},
		"Read workflow help from any directory. Use a command name or an import topic.",
		[]string{"cue help import scene", "cue status --help"},
	},
	{
		"version", []string{"cue version", "cue --version"},
		"Use command -v cue to find the executable your shell runs. The product field distinguishes lurkshark/cue from the CUE configuration language. The version gives no indication of whether a newer release is available.",
		[]string{"cue version", "cue --version"},
	},
	{
		"init", []string{"cue init PATH"},
		"Create a project in a new or empty directory. Cue writes the .cue/project.json marker and returns the command to begin intake.",
		[]string{"cue init ./production"},
	},
	{
		"probe", []string{"cue probe FILE"},
		"Inspect a mono or stereo PCM16 WAV or MP3 without opening a project. Use a caller-relative or absolute file path. The result reports sample rate, channels, frames per channel, duration rounded up to milliseconds, file digest, peak, and downmixed peak.",
		[]string{"cue probe recordings/take.wav", "cue probe final.mp3"},
	},
	{
		"treat", []string{treatUsage},
		"Apply room treatment to a WAV or MP3 and save a fresh 48 kHz stereo PCM16 WAV. Settings accept fade_in_ms and fade_out_ms in whole milliseconds, gain_db, pan from -1 to 1, and an acoustics object. Acoustics accepts highpass_hz and lowpass_hz above 0 and below 24000, width from 0 to 2 (default 1), end_pan from -1 to 1, and up to twelve reflections. A reflection requires delay_ms from 1 to 500 in whole milliseconds and negative gain_db, with optional pan and lowpass_hz. The result reports clipping. Use cue api audio.treat for the Starlark equivalent.",
		[]string{`room.json contains {"gain_db":-3,"pan":0.25,"acoustics":{"highpass_hz":180,"lowpass_hz":4200,"reflections":[{"delay_ms":28,"gain_db":-9,"pan":-0.4}]}}`,
			"cue treat chime.wav room.json --out stairwell-chime.wav"},
	},
	{
		"listen", []string{"cue listen FILE [START_MS END_MS] [--compact|--stereo] [--part N] [--out NEW.wav] [--max-bytes N]", "cue [--project DIR] listen {take:ID|edit:ID|sound:ID|mix:ID} [START_MS END_MS] [--compact|--stereo] [--part N] [--out NEW.wav] [--max-bytes N]", "cue [--project DIR] listen HANDLE [START_MS END_MS] [--out FILE]", "cue [--project DIR] listen PROPOSAL [--part N] [--out NEW.wav]", batchUsage},
		"Play a caller-relative or absolute WAV or MP3 without opening a project, or use a take:ID, committed edit:ID, sound:ID, scene mix reference, or delivery:ID from a project. Find the current mix in cue status SCENE. The start is included and the end is excluded. Compact playback defaults to 16 kHz mono in parts of up to 20 seconds. Stereo playback uses 48 kHz stereo in parts of up to 3500 ms. Parts start at 1. By default audio_url is a private file:// WAV available for at least one hour after the last request. Use --out to save a fresh WAV, or --max-bytes for inline audio with a limit on the encoded JSON response. Follow next_args to continue playback or retrieve an excerpt by handle. Use cue listen HANDLE to play the selected format in parts. Add --out to export the whole excerpt. Optional handle times are relative to the start of the excerpt. Retrieve hosted auditions in their originating project. Rerun the script for a fresh handle after expiry. Pass a saved proposal ID to hear its stereo windows in audition order. Follow next_args in the same project to hear each part. For --batch, pass a JSON array of labeled windows from a file or stdin. Give each entry a file path or a ref containing a take:ID and both time boundaries. The reel uses 180 ms gaps. Reopen playback pages with the same plan and --page N, starting at 1. For stdin, resupply the plan on each invocation. Batch --out saves the complete stereo reel. Choose a remedy under the applicable editorial policy before correcting a defect. Approval requires a separate decision." + reviewJoinsGuidance,
		[]string{"cue listen rehearsal.mp3 1000 4500", "cue listen take:local-01 --stereo", "cue listen sound:bell --stereo", `cue listen "$EDIT_REF" --stereo`, "cue listen recordings/take.wav --stereo --part 2 --out excerpt.wav", `cue listen "$HANDLE" 100 450 --out excerpt.wav`,
			`rehearsals.json contains [{"label":"First reading","file":"rehearsal.wav","start_ms":0,"end_ms":3500},{"label":"Second reading","ref":"take:local-01","start_ms":1000,"end_ms":4500}]`,
			"cue listen --batch rehearsals.json --out reel.wav", `cue listen "$PROPOSAL"`},
	},
	{
		"analyze", []string{analyzeUsage},
		"Measure channel peaks, mono peak and RMS, quiet spans, sustained tones, and attack candidates in a WAV, MP3, or retained take:ID. Omit the bounds to measure the entire source. Explicit ranges use whole milliseconds, with the start included and the end excluded. Supply --compare with its own source and optional bounds to compare two windows. Quiet spans mark blocks where every channel is below -50 dBFS RMS. Times use the original source clock. Listen to the surrounding audio before identifying a sound.",
		[]string{"cue analyze lift.wav 400 1700 --compare rehearsal.wav 200 1050", "cue analyze take:local-01 1200 1600"},
	},
	{
		"reel", []string{sampleReelUsage, manualReelUsage},
		"Each audio_url points to a private file:// WAV available for at least one hour. Compare recurring sounds or manually chosen excerpts in stereo with 180 ms gaps. Pass the manifest from the matching program render to locate known placements, including their room settings and reflections. Waveform matches are approximate. Add context in whole milliseconds before the onset and after the direct sound or reflection tail. Manual positions play in the supplied order. Use --match-level to match sample peaks while preserving stereo balance. Use --out with a fresh directory to save the whole reel as reel.wav. Run cue api examples.recurring_sound for a preview of the same dry sound in two locations.",
		[]string{"cue reel master.wav bell.wav --program program.json --before-ms 100 --after-ms 350 --out bell-reel", "cue reel take.wav --at 200 --at 1200 --duration-ms 350 --match-level"},
	},
	{
		"windows", []string{windowsUsage},
		"Plan overlapping listening windows for a caller-relative or absolute WAV or MP3, or a retained take:ID. Pass only the returned plan array on stdin to cue listen --batch -. Choose one focus mode to find likely speech endings, audible events, sustained tones, sharp attacks, or matches to a local WAV or MP3 sample. Run a candidate's listen_args to audition it in context. Sound matches are ranked by similarity and weaker matches are marked uncertain.",
		[]string{"cue windows rehearsal.wav", "cue windows take:local-01 --endings", "cue windows rehearsal.wav --sound bell.wav"},
	},
	{
		"next", []string{"cue [--project DIR] next"},
		"Resume one action at a time. Cue leads with outstanding charges and interrupted orders, then producer authority, comparisons or verification, production work, and approvals. A playable master stays available in delivery.listen_args, with changed chapters identified when the delivery is stale. Run next_args as arguments to cue after replacing any indicated placeholders. A read action includes its project and expected revision. Keep those arguments together and rerun cue next if the revision conflicts. Next shows up to ten approvals. Follow approval_summary.show_args for omitted entries. Use cue status for the full roster and billing ledger, cue context SCENE for missing inputs and decisions, and cue review REF to resume listening on the indicated clock. Follow learn for help with the current action.",
		[]string{"cue next", "cue --project ./production next"},
	},
	{
		"status", []string{"cue [--project DIR] status [SCENE]"},
		"List imported sources and voices, active scenes in playback order, and retired scenes. See each active review target's approval state, blockers, and current decision token. Project status includes saved delivery playback, listening coverage, and billing activity, including charges for retired scenes. Supply a scene ID or scene:ID to focus on its readiness, reviews, and decisions. The cue eval example returns unrecorded active scene refs, the budget, and job refs with unsettled charges.",
		[]string{"cue status", "cue status 01", "cue eval '" + hosted.CompactStatusQuery + "'"},
	},
	{
		"eval", []string{"cue [--project DIR] eval EXPR"},
		"Evaluate a read-only Starlark expression against the current production and return one JSON value. Use cue api to browse the available objects and cue api limits for the host ceilings.",
		[]string{`cue eval 'project.title'`, `cue eval '[s.id for s in project.scenes if s.stale]'`},
	},
	{
		"run", []string{"cue [--project DIR] run FILE.star|-", "cue [--project DIR] run --propose FILE.star|-", "cue [--project DIR] run --save NAME FILE.star|-", "cue [--project DIR] run --apply --key KEY --reason TEXT [--permit-generation VOICE=take:ID] FILE.star|-", "cue [--project DIR] run [--save NAME | --propose | --apply --key KEY --reason TEXT] @project/NAME [--arg KEY=VALUE ...]", "cue [--project DIR] run @builtin/review-joins --arg scene=ID"},
		"Run a Starlark file from the caller's directory, or read stdin with -. A registered @project/NAME runs its pinned source and project libraries. A file path uses the current script and libraries. Supply declared recipe inputs with --arg KEY=VALUE and inspect them with cue show RECIPE. Project selection follows the caller's directory or --project. Preview returns explicit reports, requested auditions, and staged impact, then discards the edits. The built-in review-joins recipe previews the active performance edit's joins. Use cue api Audio and cue api listen to find audition operations. Use --propose to save auditioned options nominated with candidate.propose() and keep the active edit unchanged. Use --apply with a nonblank key and reason to commit permitted edits together and receive an attributed receipt. Use --permit-generation VOICE=take:ID to authorize a staged generation reference for that voice and verified audition. Use --save NAME to commit permitted edits in a separate project with its own choices and review ledger. Find its path with cue show revision:NAME.",
		[]string{"cue run inspect.star", "cue run @project/room --arg preset=hall", "cue run @builtin/review-joins --arg scene=01", "cue run --propose pauses.star", "cue run --save alternate edit.star", `echo 'report(project.scenes, fields=["id", "title"])' | cue run -`, `cue run --apply --key opening-revision --reason "Clarify the opening line" edit.star`},
	},
	{
		"register", []string{registerRecipeUsage},
		"Read recipes/NAME.star from the project and pin its exact bytes and transitive project:lib/NAME.star imports without executing the code. Use a first-line # cue JSON header on recipes and libraries. Include api_version 1, a description, a capabilities array, and an arguments object. Capabilities request project.read, project.edit, or audio.render. Each argument declares type string, bool, int, or number. A default makes it optional. Numeric min and max are inclusive. Register again to use revised files.",
		[]string{`# cue {"api_version":1,"description":"Compare room presets","capabilities":["audio.render"],"arguments":{"preset":{"type":"string","default":"hall"}}}`, "cue register @project/room"},
	},
	{
		"api", []string{"cue api [TOPIC]", "cue [--project DIR] api recipes|libraries"},
		"Browse Starlark families, signatures, return types, units, modes, and runnable examples from any directory. Use cue api all for the full index, cue api examples for the embedded preview scripts, and cue api limits for the effective run and eval ceilings. Use cue api recipes to list built-in recipes from any directory. In a project it also lists registered recipes, and cue api libraries lists current library files.",
		[]string{"cue api", "cue api all", "cue api examples", "cue api limits", "cue api project", "cue api Scene.take", "cue api report", "cue api recipes", "cue api libraries"},
	},
	{
		"import", []string{importSourceUsage, importVoiceUsage, importSceneUsage, importDocumentUsage, importTakeUsage, importTranscriptUsage, importReceiptUsage, importAuditionUsage, importStrategyUsage},
		"Commit a source, voice card, scene, revised brief, recorded take, transcript, recording receipt, verified audition, or strategy from a file. Paths are relative to the caller's working directory unless absolute. Use cue help import KIND for the file requirements.",
		[]string{"cue import source story.txt --id story"},
	},
	{
		"import strategy", []string{importStrategyUsage},
		"Register an immutable project-local strategy from UTF-8 JSON. Supply version 1, layout integrated or layered, literal guidance, and a performance route. Optional cost_basis, reference_requirements, and limitations describe the choice for intake. An integrated strategy uses seed-scene for performance. A layered strategy uses drama for performance and can add seed-sound routes in sfx and ambience. Each route gives adapter, via, model, supplier, and template. Use each required {{field}} once. Seed scene requires cast, sounds, and notes. Drama requires direction, delivery, and reading. Seed sound requires seconds and description. Inspect a bundled definition with cue show strategy:ID for a supported model and route, then use a new NAME@N for each revision.",
		[]string{"cue show strategy:layered-scene@2", "cue import strategy studio.json --id studio@1"},
	},
	{
		"import source", []string{importSourceUsage},
		"Import a nonempty UTF-8 story file under a source ID. Use the resulting source:ID reference to cite the story in a scene.",
		[]string{"cue import source story.txt --id story"},
	},
	{
		"import voice", []string{importVoiceUsage},
		"Import a UTF-8 JSON voice card with nonblank name and direction strings. The character and fish_id strings are optional. For an existing card, pass the current project revision as --base. Assign the bare voice ID in scene dialogue cues." + recordedSceneGuidance + " A producer revision request on voice:ID covers that card across all scenes.",
		[]string{`narrator.json contains {"name":"Narrator","direction":"Read quietly with a pause between sentences."}`, "cue import voice narrator.json --id narrator"},
	},
	{
		"import scene", []string{importSceneUsage},
		"Import UTF-8 JSON for a new scene or an existing draft. Pass the current project revision as --base when replacing an authored scene. A ready scene has a title, a cited source, a beat, and at least one dialogue cue with a voice ID, canonical text, and a matching turn with delivery direction. Set draft to true for incomplete work. Optional notes and location are strings. Pause, sfx, ambience, and music cues have an ID, kind, description, positive duration_ms, and optional nonnegative start_ms." + recordedSceneGuidance + " A producer revision request on script:ID also covers its document.",
		[]string{
			`opening.json contains {"title":"Opening","source":"source:story","beat":"The narrator notices a light.","draft":false,"cues":[{"id":"first","kind":"dialogue","voice":"narrator","text":"A light came on."}],"turns":[{"cue":"first","delivery":"Quietly, with surprise."}]}`,
			"cue import scene opening.json --id 01",
		},
	},
	{
		"import document", []string{importDocumentUsage},
		"Replace the frozen brief with a nonblank UTF-8 Markdown file. Substitute the project revision returned by cue export brief for r42 in the example.",
		[]string{"cue import document bible.md --id brief --base r42"},
	},
	{
		"import take", []string{importTakeUsage},
		"Import a mono or stereo PCM16 WAV or MP3 for a ready scene. Use the bare scene ID and the performance job for a full integrated recording or the dialogue in a layered scene. In a layered scene, use the sound cue ID for each isolated effect, ambience, or music recording. The first take for a job becomes its raw selection. Later takes remain available by their own IDs.",
		[]string{"cue import take recordings/opening.wav --scene 01 --job performance --id local-01"},
	},
	{
		"import transcript", []string{importTranscriptUsage},
		"Attach optional transcript evidence to a performance take. Supply the bare take ID and use the digest from cue show take:ID as audio_sha256. Give each ordered segment start_ms, end_ms, and text. Ranges use whole milliseconds in the original take and may touch at their boundaries. Follow the returned alignment reference or run cue review take:ID --diff to hear discrepancies. Import again after a scene document edit to align the transcript to the current script.",
		[]string{"cue import transcript opening-transcript.json --take local-01",
			`opening-transcript.json contains {"audio_sha256":"DIGEST_FROM_SHOW_TAKE","segments":[{"start_ms":710,"end_ms":2600,"text":"A light came on."}]}`},
	},
	{
		"import receipt", []string{importReceiptUsage},
		"Bind a recording receipt to an imported take. The JSON object must contain request (one complete job object from cue compile), provider (the job's via value), and audio_sha256 (the original recording digest from cue show take:ID). Use cue history take:ID for validated receipt summaries.",
		[]string{"cue import receipt opening-receipt.json --take local-01"},
	},
	{
		"cast", []string{"cue [--project DIR] cast SCENE CUE DIRECTION", "cue [--project DIR] cast --voice ID --line TEXT [--direction TEXT]", "cue [--project DIR] cast --voice ID"},
		"Quote a dry original voice reading one line with the current glossary. Use --voice to quote from a voice card or list the role's auditions. A role quote uses the card direction unless you supply --direction. A draft can be uncast. Choose a varied 6–20 word line for a reference and review the duration warning before ordering. Use cue show QUOTE to inspect the exact model inputs. Ordering requires separate spending authorization.",
		[]string{`cue cast 01 opening "Low and measured, with clear consonants"`, `cue cast --voice narrator --line "The last light went out as the tide turned."`, `cue cast --voice narrator`},
	},
	{
		"test-line", []string{"cue [--project DIR] test-line SCENE CUE [--term TERM]"},
		"Quote one dry reading in the cue's assigned voice using its permitted generation reference. Use --term with a unique, case-sensitive phrase to choose a short excerpt from a longer line. Inspect the exact inputs with cue show QUOTE. The quote is optional and priced separately from the scene.",
		[]string{`cue test-line 01 opening --term "river gate"`},
	},
	{
		"import audition", []string{importAuditionUsage},
		"Retain a casting audition or pronunciation test with a JSON receipt containing the exact request from cue show QUOTE, its provider route in provider, and the audio file's original byte digest in audio_sha256. Use cue probe FILE to obtain the digest. The result identifies the take and job.",
		[]string{`cue import audition sample.wav --quote "$QUOTE" --receipt receipt.json`},
	},
	{
		"cast-reference", []string{"cue [--project DIR] cast-reference JOB --voice ID --permit-generation"},
		"Attach the whole verified audition as an immutable generation reference for the chosen voice. The decoded audio must be 2–30 seconds. Pass --permit-generation with the producer's explicit permission for this voice and audition. To keep a local comparison, use cue reference take:ID --voice ID --purpose listening.",
		[]string{`cue cast-reference "$JOB" --voice narrator --permit-generation`},
	},
	{
		"reference", []string{
			"cue [--project DIR] reference FILE --voice ID --purpose listening|generation [--permit-generation]",
			"cue [--project DIR] reference take:ID --voice ID --purpose listening",
			"cue [--project DIR] reference --voice ID --withdraw-generation --base REV --reason TEXT",
		},
		"Attach a caller-relative or absolute WAV or MP3 to a voice. Use listening for local comparison with a file or a verified audition take. Use generation with explicit --permit-generation to make the whole take eligible for external use. To withdraw that permission, substitute the current project revision from cue show voice:ID for r42. Run cue api examples.voice_attachments to audit selected takes against current attachment digests.",
		[]string{
			"cue reference rehearsal.wav --voice narrator --purpose listening",
			"cue reference approved.wav --voice narrator --purpose generation --permit-generation",
			`cue reference --voice narrator --withdraw-generation --base r42 --reason "The producer withdrew permission"`,
		},
	},
	{
		"compare", []string{compareUsage, compareTermUsage},
		"Each audio_url points to a private file:// WAV available for at least one hour. Use a voice ID or voice:ID. Hear local listening samples in attachment order, followed by a representative excerpt from each active speaking scene with usable timing. A voice without listening samples can preview its current authorized generation reference locally. Transcript estimates favor sustained speech with little overlap. Pass scene and cue selectors to replace the automatic selection. Add explicit half-open millisecond bounds to use a manual range. Skipped scenes and unresolved cues appear separately. Follow next_args or reopen a page with the same query and --page N. Use --level-match to match preview sample peaks and report gain and headroom. Upload permission requires its own explicit grant. Use --term with a case-sensitive whole phrase to compare its readings across active dialogue. Inspect skipped takes with cue review or cue listen. For a cue with one occurrence, use --at with a half-open range in the selected raw take's milliseconds to supply or replace its timing. Use --take take:ID to compare occurrences in one retained performance. Add --delivery to play confirmed line ranges on the saved master. With --delivery, give --at offsets in milliseconds within the rendered chapter. Term reels play in compact mono pages and --out saves the complete stereo WAV to a fresh path.",
		[]string{"cue compare narrator", "cue compare narrator 01:first:700:2550 02:reply --level-match", `cue compare --term "night watch" --delivery --at 01:first:700:2550 --out readings.wav`},
	},
	{
		"check", []string{"cue [--project DIR] check SCENE", "cue [--project DIR] check scene:ID", "cue [--project DIR] check program [PLAN] [--gain-db DB] [--peak-limit DBFS]", "cue [--project DIR] check program [PLAN] --loudness LUFS [--true-peak DBTP]", "cue [--project DIR] check program --audit [--cold]", checkLinesUsage, prepareLinesUsage},
		"Verify the selected take for every recording job in a ready scene. Supply scene:ID or a bare scene ID other than program. Use check scene:program for the recordings of a scene named program. The report identifies missing selections, digest failures, decode failures, and usable recordings. After a successful check, follow next_args to start or resume any unfinished review in the scene. Use check program to preview the whole program's WAV digest, peaks, duration, and chapter bounds without saving a render. It accepts the same plan and mastering options as render program and reports advisory loudness for the finished master and each chapter. The --audit option covers only what the saved program uses. It checks the master, chapters, selections, repairs, review intervals, decisions and billing. Use cue storage --verify to check retained audio outside the saved program. Add --cold to rebuild from committed inputs without using the render cache or changing the project. Matching audio does not imply approval. Outside a project, use --lines to check an ordered JSON line plan. Set draft to true or false and supply a lines array with speaker, text, and take for each line. Relative takes resolve from the plan directory. Use trim_head_ms and trim_tail_ms to trim, gap_ms or crossfade_ms before the line, and gain_db to adjust its level. Check reports source spans, output spans, duration, and peak without writing audio. Use --lines --source to prepare an editable draft JSON plan from prose on stdout.",
		[]string{"cue check 01", "cue check scene:program", "cue check program --gain-db -3 --peak-limit -1", "cue check program --loudness -16", "cue check program --audit --cold", "cue check --lines --source story.txt > lines.json", "cue check --lines lines.json"},
	},
	{
		"mix-check", []string{"cue [--project DIR] mix-check SCENE [DRAFT]"},
		"Measure audio without saving a render. Use a bare scene ID or scene:ID and a caller-relative or absolute draft JSON file. With an integrated draft, set audio_sha256 from cue show take:ID and use unique named cuts with half-open whole-millisecond start_ms and end_ms. Use end_ms 0 for EOF, gap_before_ms or crossfade_ms before a cut, and gain_db to adjust its level. The scene-only check provides master_sha256 for Scene.set_envelopes and warns when replacement can suppress dialogue.\n\n" +
			"For a layered scene, supply a draft with version 1 and dialogue_sha256 from the selected performance. Use lead_in_ms for leading silence and tail_ms for silence after the dialogue and layers finish. List unique named gaps in original at_ms order. Use duration_ms for a fixed gap and fade_ms for linear boundary fades. At a quiet insert, list the sound cue IDs in effects and use optional hold_ms after the last direct sound.\n\n" +
			"Key layers by bare sound cue ID and bind each with its selected audio_sha256. Use one anchor of start or finish, gap with a name, or after with a dialogue cue confirmed using cue mark. Standalone offset_ms can be signed. Insert offsets must be nonnegative and run from the gap start or the previous effect's direct end. Trim with trim_start_ms and trim_end_ms, set normalize_peak above zero and up to one, and use the fade, gain, pan, and acoustics fields from cue help treat.\n\n" +
			"To loop a standalone layer, set until to an object with one anchor, gap, or after selector. The direct sound ends at that chapter frame. Set crossfade_ms for equal-power joins and leave at least three fade lengths after trimming the source. A negative duck_db lowers that layer during detected speech. Zero preserves its level. The report includes chapter-local gaps, confirmed speech_spans, detected active_speech_spans, resolved layers, a source time map, peak, and overloads.",
		[]string{"cue mix-check 01", "cue mix-check scene:01 rhythm.json",
			`Integrated draft JSON {"audio_sha256":"TAKE_DIGEST","cuts":[{"name":"lead","start_ms":0,"end_ms":2000},{"name":"reply","start_ms":2200,"end_ms":0,"gap_before_ms":80,"gain_db":-1}],"tail_ms":90}`,
			"cue mix-check scene:01 layered.json",
			`Layered draft JSON {"version":1,"dialogue_sha256":"PERFORMANCE_DIGEST","lead_in_ms":10,"gaps":[{"name":"signal","at_ms":50,"effects":["ring"],"hold_ms":5}],"layers":{"ring":{"audio_sha256":"RING_DIGEST","offset_ms":4},"room":{"audio_sha256":"ROOM_DIGEST","anchor":"start","until":{"anchor":"finish"},"crossfade_ms":20,"duck_db":-9}},"tail_ms":150}`},
	},
	{
		"suggest", []string{"cue [--project DIR] suggest SCENE [TEMPLATE]"},
		"Prepare a layered mix draft from the selected recordings and ordered script. Confirmed line spans and transcript estimates for the selected performance help locate quiet cuts between lines. Uncertain effects are listed with their preceding line and selected recording digest when available. Add those effects manually after listening to the candidate silences on the original recording clock. New ambience starts at chapter zero and new music starts at the end of the dialogue timeline. Save the draft object for cue mix-check or cue audition. Pass a layered draft as TEMPLATE to keep its timings and settings. Match its digests to the current selections.",
		[]string{"cue suggest 01", "cue suggest scene:01 director-mix.json"},
	},
	{
		"audition", []string{"cue [--project DIR] audition SCENE DRAFT [JOIN]", auditionUsage},
		"Each audio_url points to a private file:// WAV available for at least one hour. Play up to 3500 ms of stereo context per window, with absolute 48 kHz output frames and source spans. For an integrated draft, name an incoming cut or omit JOIN for the first join. For a layered draft, name a sound cue or omit CUE for all drafted sounds in chapter order. For a handle, omit --out <path> from listen_args to play or replace <path> with a fresh WAV path to export. Set --at-ms to the insert gap's original-clock cut and --hold-ms to its final hold. Use --offset-ms or --gain-db to set the selected layer's offset or level. Save the returned draft object to keep a refinement. Choose a remedy under the applicable editorial policy before correcting a defect.",
		[]string{"cue audition 01 rhythm.json", "cue audition 01 rhythm.json reply", "cue audition 01 layered.json", "cue audition 01 layered.json ring --hold-ms 120"},
	},
	{
		"program", []string{"cue [--project DIR] program [--check] [PLAN]"},
		"Assemble verified active scene mixes using the saved program edit. A caller-relative or absolute JSON plan sets only chapter gaps. Use a script for scene levels, fades, music, and a closing sound. See cue help assemble for a walkthrough. Use cue api Program to learn how to reorder chapters, pin timed overrides, overlap transitions, and place program sounds. Use --check to return the WAV digest, peak, loudness, duration, and half-open chapter frame ranges without saving a render. Use cue check program to specify a master gain, sample peak ceiling, or loudness target. Set gap_ms between chapters and gap_before_ms overrides keyed by bare scene ID. Gaps use nonnegative whole milliseconds. A gap-only plan defaults to zero, and only a chapter override inserts silence before the first chapter. Render to keep exportable 48 kHz stereo WAVs for the program and each chapter. Checks and renders report dry cache activity and reused and recomputed frame ranges. Set CUE_NO_CACHE=1 to bypass the render cache. Use cue show program to recall the latest render, its saved input revision, and whether its assembly inputs have changed.",
		[]string{"cue program --check", "cue program gap-plan.json", `Plan JSON {"gap_ms": 160, "gap_before_ms": {"01": 50, "02": 0}}`},
	},
	{
		"cache", []string{"cue [--project DIR] cache [--verify|--clear]"},
		"List replaceable dry and mixed chapter artifacts in the selected project. The scope and owner_project fields identify the dry cache used for program renders. Connected saved copies share verified dry audio through the owner, and use their local cache if the share is unavailable. Select the owner to inspect its artifacts. Use --verify to report verified, corrupt, and missing artifacts and the sum of verified bytes. The next program check or render rebuilds damaged or missing entries from retained media. Use --clear to remove only the selected project's render cache. Set CUE_NO_CACHE=1 to check or render without reading or writing cache artifacts.",
		[]string{"cue cache", "cue cache --verify", "cue --project ./production cache --clear"},
	},
	{
		"render", []string{"cue [--project DIR] render SCENE [DRAFT]", "cue [--project DIR] render SCENE DRAFT --stems", "cue [--project DIR] render program [PLAN] [--gain-db DB] [--peak-limit DBFS]", "cue [--project DIR] render program [PLAN] --loudness LUFS [--true-peak DBTP]", renderLinesUsage},
		"Keep an exportable 48 kHz stereo WAV and mix manifest for the scene. Supply an integrated or layered draft to create a separate preview. Run cue help mix-check for the draft fields and examples. With no draft, render the active mix or integrated performance. Add --stems to a layered draft to retain aligned dialogue, effects, ambience, music, unscored, and master WAVs. Export each with its ref under stems. Use render program to assemble the active scene mixes. Run cue help program for plan fields. Master gain applies to the entire program, including transitions and tails. Gain defaults to 0 dB and the peak ceiling defaults to 0 dBFS. Lower gain if the program would overload or exceed the ceiling. The manifest reports pre- and post-gain peaks as linear sample amplitudes. The loudness report gives integrated, maximum momentary, and maximum short-term loudness in LUFS, loudness range in LU, and true peak in dBTP for the finished master and each chapter slice. Unavailable measurements are null. Use --loudness from -40 to -5 LUFS to apply one gain to the program and limit true peaks. The ceiling defaults to -1 dBTP and --true-peak accepts -9 to 0 dBTP. A target cannot be combined with gain or a sample peak ceiling. The manifest records the target, true peak ceiling, applied gain, and largest reduction. An unmeasurable program or a target requiring more than 6 dB of peak reduction fails before saving a render. Use cue export with the returned ref to save a copy. Use --lines outside a project to render a finished line plan with draft set to false. Run cue check --lines PLAN to inspect it first. Line rendering writes a 24 kHz mono PCM16 WAV to a fresh path and refuses overloads.",
		[]string{"cue render 01", "cue render 01 rhythm.json", "cue render 01 layered.json --stems", "cue render program transitions.json", "cue render program --gain-db -3 --peak-limit -1", "cue render program --loudness -16 --true-peak -1", "cue render --lines lines.json --out readings.wav"},
	},
	{
		"master", []string{"cue [--project DIR] master SCENE"},
		"Master the committed layered mix or active integrated performance as a 48 kHz stereo PCM16 WAV. Integrated scenes use the uncut selection by default. Run cue mix-check to inspect levels and correct overloads before retrying. Use cue export with the returned ref to save a copy.",
		[]string{"cue master scene:01"},
	},
	{
		"takes", []string{takesUsage, keepPerformanceUsage, comparePerformancesUsage, replayPerformanceUsage, selectRecordingUsage, restorePerformanceUsage},
		"Each audio_url points to a private file:// WAV available for at least one hour. List a scene's earlier and matching performances, auditions, sound jobs, and chronological edits with reasons and parents. Use a bare scene ID or scene:ID. Use current to refer to the raw selection. Use --keep to save a case-sensitive name and reason with the retained performance. Pass edited in place of REF to keep the current committed edit. Quote names with spaces and use names without colons. Use cue show scene:ID --at REV with the listed scene_revision to recover a saved take's script. To compare, give each short ref or saved name its own half-open millisecond range on that version's clock. Give a single saved name to play the full take or edit. Follow next_args for more compact pages, or use --out to export the full stereo reel to a fresh path. Use --select with a retained take:ID and the project revision from cue status to switch a recording for its matching job. Use --restore with two saved take names to switch the entire script and its performance together. The --from name must match the live script and raw selection. Read switch history with cue history scene:ID. Use cue api Scene.edit_at to stage a historical edit. Approval requires a separate decision." + recordedSceneGuidance + " A producer regeneration choice covers the switch to its replacement and back to the original. First recordings need no choice.",
		[]string{"cue takes scene:01", `cue takes 01 --keep first-reading current --reason "Keep the quiet opening."`,
			`cue takes 01 --keep shorter-pause edited --reason "Keep the trimmed pause for comparison."`,
			"cue takes 01 --compare first-reading:400:2500 t2:700:2700 --out readings.wav", "cue takes 01 --compare first-reading",
			`cue takes 01 --select take:alternate --base "$REVISION" --reason "The reply is clearer."`,
			"cue takes 01 --restore first-reading --from second-reading"},
	},
	{
		"review", []string{reviewPageUsage, reviewHeardUsage, reviewWithdrawUsage, reviewDiffUsage, reviewTimingUsage},
		"Use a raw take:ID, a committed edit:ID, or a delivery:ID for overlapping pages starting at 1. Delivery pages identify intersecting transitions and use the program clock for heard reports. Omit --out <path> from listen_args to play, or supply a fresh WAV path to export. Follow next_args for the next page. Give each heard interval in half-open milliseconds with the page's digest and a nonblank note. " + reviewHeardGuidance + " Performance review links retained pronunciation evidence for recurring terms. With --diff, read the script and transcript differences and play their compact audio windows. Estimated times are approximate, including when several cues fall inside one segment. Use next_args for manual review. To check timing, supply a scene ID and --timing to list sounds and nearby dialogue. Add a sound ID and a dialogue ID to compare their positions in the selected raw performance. A positive line_minus_sound_ms means the sound starts first. Override either estimate with a whole-millisecond position before EOF. Pass the returned plan array on stdin to cue listen --batch -. Approval requires a separate decision." + reviewJoinsGuidance,
		[]string{"cue review take:local-01 --page 2", "cue review take:local-01 --diff", `cue review take:local-01 --heard 0 3500 --sha "$DIGEST" --note "The opening line is clear."`,
			"cue review 01 --timing", "cue review 01 --timing bell greeting --sound-ms 1400 --line-ms 1920"},
	},
	{
		"issue", []string{issueUsage},
		"File a defect using one UTF-8 JSON object at a caller-relative or absolute path. Supply a bare id, the exact retained ref, its digest in audio_sha256, and its stage. Use raw for take:ID or edited for a committed edit:ID. Supply start_ms and end_ms as a half-open interval on the cited audio's clock. Describe the intended result in expected, what you heard in observed, and the concrete listening evidence in evidence. Offer at least two distinct remedies from edit, regenerate, and accept as objects with action, rationale, and optional JSON booleans significant and additional_spend. Set the flags to true for a significant change or extra spending. Omitted flags default to false. Put one offered action in recommendation. Key tradeoffs by the offered actions and give quality, continuity, performance_risk, and cost for each. Use listen_args to replay the evidence and follow any playback next_args to hear the remainder. To supersede a resolved issue, supply its bare ID in supersedes. Run cue api examples.repair for a three-option private audition.",
		[]string{"cue issue 01 bell-issue.json", "cue issues bell-overlap"},
	},
	{
		"issues", []string{issuesUsage},
		"List reports in filing order or read one by its bare issue ID. Each report retains its own issue_version and the playback command for its exact audio and interval. Issue detail shows the current editorial authority, remedy choices, any passing check, and links to superseding reports.",
		[]string{"cue issues", "cue issues bell-overlap"},
	},
	{
		"verify", []string{verifyUsage},
		"After listening, supply the bare issue ID and the current issue_version from cue issues ID. For acceptance, recheck the exact cited audio. For a repair, use the current committed edit and include the changed passage. Use a half-open range on the applicable clock in whole milliseconds and describe what you heard with --evidence. A pass closes the issue. A fail keeps the evidence and reopens the remedy choice. Approval requires a separate decision.",
		[]string{`cue verify bell-overlap "$ISSUE_VERSION" pass take:local-01 1000 4500 --evidence "The reply is clear under the chime."`},
	},
	{
		"proposals", []string{"cue [--project DIR] proposals"},
		"List saved alternatives in nomination order with preview IDs, expiry, and current applicability. Use cue show PROPOSAL to inspect an option and cue listen PROPOSAL to replay its windows.",
		[]string{"cue proposals"},
	},
	{
		"apply", []string{applyUsage},
		"Select a saved option from cue proposals and record the reason. Cue checks its expiry, inputs, and current editorial authority, then commits the frozen operations. Use cue history PROPOSAL to read its receipt and cue next to find the affected verification window.",
		[]string{`cue apply "$PROPOSAL" --reason "The longer pause preserves the reply."`},
	},
	{
		"sound", []string{"cue [--project DIR] sound ID FILE_OR_REF [START_MS END_MS]"},
		"Save a whole WAV or MP3 recording or extract an excerpt from a caller-relative file, take:ID, edit:ID, or sound:ID. Supply both times for a half-open range on the source clock. Choose an unused ID and a nonempty selection with audible samples. The saved 48 kHz stereo WAV has its own digest and retains the source digest and frame span.",
		[]string{"cue sound bell recordings/bell.wav", "cue sound garden-bell take:garden-rehearsal 900 1240"},
	},
	{
		"sounds", []string{"cue [--project DIR] sounds"},
		"List reusable sounds in the order they were added. Use cue show sound:ID to inspect provenance, cue listen sound:ID to play it, or cue export sound:ID PATH to save a WAV.",
		[]string{"cue sounds", "cue show sound:bell", "cue listen sound:bell", "cue export sound:bell bell.wav"},
	},
	{
		"strategies", []string{"cue [--project DIR] strategies"},
		"Compare bundled strategies and any definitions imported into the current project. The options include layout, cost basis, reference requirements, limitations, and guidance. Use cue show strategy:ID for the full definition. During intake, use cue answer strategy ID. To change a project's pinned version, use cue impact strategy ID and project.set_strategy(ID) in a hosted run.",
		[]string{"cue strategies", "cue show strategy:integrated-fal@1", "cue impact strategy layered-fal@1"},
	},
	{
		"show", []string{"cue [--project DIR] show {source:ID|voice:ID|brief|scene:ID|take:ID|edit:ID|alignment:ID|sound:ID|strategy:ID|program|delivery:ID}", "cue [--project DIR] show brief --at REV", "cue [--project DIR] show scene:ID --at REV", "cue [--project DIR] show revision:NAME", "cue [--project DIR] show HANDLE", "cue [--project DIR] show PAGE", "cue [--project DIR] show PROPOSAL", "cue [--project DIR] show QUOTE", "cue [--project DIR] show @project/NAME|@project/lib/NAME|@builtin/review-joins"},
		"Read the committed source, voice card, brief, scene, take, or sound metadata. Pass strategy:ID to inspect a versioned strategy definition. Use cue show program to recover the latest program render and its input revision. Pass a delivery:ID from cue status or cue history to recover its media digest, settings, and render manifest. Pass an edit:ID from cue takes SCENE to read its digest, frame count, and timing map on the 48 kHz edit clock. Pass the alignment reference from cue import transcript to see the original segments, cue matches, and unmatched words. A voice card shows its current generation eligibility and prior withdrawals. Use cue history brief for brief revisions. Use the scene_revision from a script or scene decision in cue history for a historical scene document. Pass a returned audio: handle to inspect its source digest, stage, time origin, duration, and expiry. Open a hosted audition in its issuing project or a saved copy that retained it. Use cue show revision:NAME to find the absolute project root of a saved copy. Pass a returned page: continuation in the originating project to read the next part of a hosted report. Pass a saved proposal ID to inspect its captured operations, impact, repair decisions, playback windows, and siblings. Pass a quote ID from cue estimate or cue cast to recover its frozen terms and applicability. Casting quotes also show their exact model inputs. Pass a recipe or library reference to inspect its header, exact source, and digest. Registered recipes also show their pinned dependency digests.",
		[]string{"cue show scene:01", `cue show scene:01 --at "$SCENE_REVISION"`, "cue show voice:narrator", "cue show take:local-01", `cue show "$EDIT_REF"`, "cue show brief --at r42", "cue show program", `cue show "$DELIVERY_REF"`, `cue show "$ALIGNMENT"`, `cue show "$HANDLE"`, `cue show "$PROPOSAL"`, `cue show "$QUOTE"`, "cue show revision:alternate", "cue show @project/room", "cue show @project/lib/acoustics"},
	},
	{
		"answer", []string{"cue [--project DIR] answer KEY VALUE ... [--reason TEXT]"},
		"Record one or more producer answers in one command. The required fields are title, audience, treatment, narrator, sound, and strategy. Use a versioned strategy ID from cue strategies. A change to editorial_policy requires --reason with the producer's rationale.",
		[]string{`cue answer title "First Light" sound "A distant bell"`, `cue answer editorial_policy consultative --reason "The producer will choose revisions"`},
	},
	{
		"setup", []string{"cue [--project DIR] setup [--preview]"},
		"Preview the production bible and remaining questions with --preview. After the interview, run setup to freeze the brief and create the opening draft if needed.",
		[]string{"cue setup --preview", "cue setup"},
	},
	{
		"adapt", []string{"cue help adapt"},
		`Start the brief with fidelity and a target duration for the whole story. For a faithful reading, preserve the original wording in the narrator's lines and direct the pacing. For a dramatization, agree with the producer on what can be condensed, recast as dialogue, or conveyed through sound. Budget time for the spoken words, pauses, and effects, then read each scene aloud to check its share of the runtime.

Plan named voices and their roles, including the narrator. Record each recurring motif and what it signals. Keep a pronunciation glossary for names, places, and unusual words, and preserve their spelling in the script. Carry these choices forward in the brief as you draft later scenes. Use cue export brief to make a working copy and cue help import document to commit a revision.

For each scene, select a source excerpt, cite its imported source, and track the passage and the beat it serves. Decide what the listener can learn through audible action, dialogue, or narration. Name each speaker and assign the voice ID to each dialogue cue. Give the location a recognizable acoustic character, and carry its room tone and recurring sounds between scenes until the story gives the listener a reason to hear a change.

Example for a dramatization. On the page, Mara sees a key slide under the locked door. Let the key scrape across the tile, then give Mara the line “You found the key.” The scrape establishes the action and her response identifies what arrived. In a faithful reading, have the narrator read the original sentence about Mara seeing the key.

Open cue context 01 for the brief, source, and current scene. Use cue help import scene for the scene document and cue help direct for delivery and sound direction.`,
		[]string{"cue setup --preview", "cue context 01", "cue export brief bible.md"},
	},
	{
		"direct", []string{"cue help direct"},
		"Open cue context 01 while drafting a scene. It shows the current strategy's coaching and the adapter's direction guide. Use the guide to write delivery notes, cue timing, and sound descriptions. An integrated Seed scene is directed as one performance. A layered scene uses ordered Drama dialogue turns, separate effects and ambience, and timing for the mix. When the scene is ready and its voice bindings are in place, run cue prompts 01 to inspect the exact model-facing text and any reference identities. Both commands run locally.",
		[]string{"cue context 01", "cue prompts 01"},
	},
	{
		"add-scene", []string{"cue [--project DIR] add-scene ID SOURCE_REF"},
		"Append a draft using an unused scene ID and the reference of an imported source.",
		[]string{"cue add-scene 02 source:story"},
	},
	{
		"estimate", []string{"cue [--project DIR] estimate SCENE [--unknown-rate]", "cue [--project DIR] estimate --script", "cue [--project DIR] estimate --remaining [SCENE ...]"},
		"Estimate a scene to see fresh work, matching recordings, exact duplicates, pending attempts, and unresolved jobs. Use cue show with the pending attempt's job reference to find its next action. Fresh priced jobs receive offline quotes that expire after one hour. Use --unknown-rate to quote eligible fresh requests without a price. Those quotes require explicit acknowledgment and a positive reservation when issuing a grant. Use cue show QUOTE to check applicability. Use --script to forecast one recording pass for the active script in integer USD micros using an offline historical rate preset. Runtime totals cover the script written so far, including drafts. Gaps appear separately. Runtime totals omit overlaps and program sounds. Use cue check program for the exact length once every scene is recorded. Directed drafts can be priced before generation references or Fish Audio IDs are available. Review missing bindings and blocked jobs separately. When a job is unpriced, use the known subtotal until its direction is complete. Suggested holds are informational. Casting, tests, and retakes are excluded. Scene estimates link retained pronunciation evidence and suggest optional line tests for uncovered speakers. Use --remaining to review remaining work and available budget offline without issuing quotes. Pass scene references to limit the plan. Drafts appear as blocked, and the plan groups jobs that share a blocker. Follow next_args to estimate the first scene with new work or inspect the first pending job.",
		[]string{"cue estimate scene:01", "cue estimate scene:01 --unknown-rate", "cue estimate --script", "cue estimate --remaining", "cue estimate --remaining scene:01 scene:02"},
	},
	{
		"budget", []string{budgetUsage},
		"Show the cumulative project limit, confirmed charges, outstanding holds, unreserved unknowns, available funds, pending attempts, and overruns. Amounts use whole USD micros. Use --set MICROS to record the producer's limit. A zero limit stops future purchases and preserves existing charges and holds.",
		[]string{"cue budget", "cue budget --set 250000"},
	},
	{
		"grant", []string{grantUsage},
		"Record the producer's authorization for a current quote, with a reservation, a future RFC 3339 UTC expiry, and a reason. Supply --ack-unknown-rate and a positive reservation for an unknown-rate quote. The grant binds the project, exact request, provider, and each attachment's current permission. Issuing a grant leaves the balance and job ledger intact. Run this command outside hosted scripts.",
		[]string{`cue grant q_19cs --reserve 25000 --expires 2030-01-01T12:00:00Z --reason "Producer authorized the opening performance"`},
	},
	{
		"submit", []string{submitUsage},
		"Submit an OpenRouter or fal quote with its spending grant. New purchases require OPENROUTER_API_KEY or FAL_KEY for the quote's provider, current request inputs and generation permission, applicable producer authorization, available funds, and no unsettled provider costs without holds. Cue reuses matching pending attempts and verified deliveries. A failed or uncertain job or a fal job with a result error can be ordered again once the charge is settled. Use a fresh quote and grant if there is no recoverable delivery. Follow next_args to poll a queued job or recover an interrupted order.",
		[]string{"cue submit q_19cs --grant g_6k"},
	},
	{
		"poll", []string{pollUsage},
		"Check a fal job. Queued jobs use FAL_KEY. After fal reports COMPLETED, a result with HTTP 400 or 422 marks the job failed. Other result errors leave it queued for another poll. A failed job reports its saved error, and a ready job returns its saved take. Verify the actual cost with fal and use cue charge to settle the hold.",
		[]string{"cue poll job:j_28"},
	},
	{
		"jobs", []string{"cue [--project DIR] jobs"},
		"List provider attempts in recorded order. The separate external_charges list shows reported costs for orders placed outside Cue. Use cue show JOB to inspect the attempt, original hold, and provider request or generation ID. Settled jobs show the confirmed charge and any overrun in whole USD micros. A ready attempt links its verified recording in take. Inspect failure_code and http_status for recorded errors. When present, failure_reason is the provider’s explanation. Follow Cue’s hint for next steps.",
		[]string{"cue jobs", "cue show job:j_28"},
	},
	{
		"sync-cost", []string{syncCostUsage, syncPendingUsage},
		"Look up an unsettled OpenRouter job by its retained generation ID using OPENROUTER_API_KEY. Cue rounds the verified USD cost up to whole micros and reconciles the hold. A settled job returns its recorded cost. Use --pending to check all eligible jobs in one pass, or add --wait with positive whole seconds to poll delayed billing within a shared deadline. The batch lists settled, skipped, and outstanding jobs. Use cue jobs to obtain the retained job ref. For a job without an OpenRouter generation ID, verify the actual cost with the provider and use cue charge.",
		[]string{"cue sync-cost job:j_28", "cue sync-cost --pending", "cue sync-cost --pending --wait 4"},
	},
	{
		"charge", []string{chargeUsage, externalChargeUsage},
		"Settle a fal job or a job without an OpenRouter generation ID using the verified provider charge in whole USD micros. For a job with an OpenRouter generation ID, run cue sync-cost first. If the completed lookup finds no usable cost, you can enter an independently verified charge. Use zero for a confirmed zero charge. Give a reason that identifies how you verified the amount. An identical retry reuses the recorded charge. For an order placed outside Cue, use --external with openrouter and its generation ID or fal and its request ID. This records a reported cost offline. If Cue lost the response to its own order, settle it with cue charge JOB instead.",
		[]string{`cue charge job:j_28 27500 --reason "Verified against the provider invoice"`},
	},
	{
		"recover", []string{recoverUsage},
		"Recover a provider job from saved evidence offline. A saved fal acknowledgment restores the queued job so polling can continue. Cue checks a saved recording against its receipt before making it playable. The hold stays pending billing reconciliation. If evidence is missing or damaged, inspect the job and restore the original evidence or reconcile the hold with the provider.",
		[]string{"cue recover job:j_28"},
	},
	{
		"prices", []string{pricesUsage},
		"Look up USD rates for Cue's supported speech models from any directory. OpenRouter's speech catalog is public. fal uses FAL_KEY from the environment. The receipt gives each provider billing unit and the historical rates used by offline estimates. Requests contain only catalog selectors and the required fal authentication.",
		[]string{"cue prices openrouter", "cue prices fal"},
	},
	{
		"plan", []string{"cue [--project DIR] plan SCENE"},
		"Show the ordered job IDs, request digests, and recording reuse for a ready scene. A matched request identifies a verified take, which may be an alternate or belong to another scene. Use cue check for the current local selection. Supply a bare scene ID or scene:ID. Integrated Seed requires a verified, permitted generation reference for each speaking voice. Layered Drama requires fish_id on each speaking voice card and adds isolated effect and ambience jobs when routes are configured.",
		[]string{"cue plan 01"},
	},
	{
		"prompts", []string{"cue [--project DIR] prompts SCENE"},
		"Inspect each job's model-facing input. Seed jobs show prompt text and any ordered generation reference slots, voice IDs, and WAV digests. A Drama performance shows ordered Fish voice IDs and directed dialogue. Use cue compile to save the complete inputs locally.",
		[]string{"cue prompts scene:01"},
	},
	{
		"compile", []string{"cue [--project DIR] compile SCENE --out NEW.json", "cue [--project DIR] compile SCENE --wire --out NEW.json", "cue [--project DIR] compile QUOTE --wire --out NEW.json"},
		"Save complete model inputs to a fresh local JSON file, including permitted Seed references as base64 WAV. Use --wire for provider request bodies, with a scene ID or a quote ID from cue cast or cue test-line. The destination is relative to the caller unless absolute.",
		[]string{"cue compile 01 --out scene-01-request.json", "cue compile scene:01 --wire --out scene-01-wire.json"},
	},
	{
		"context", []string{"cue [--project DIR] context ID"},
		"Read a scene's brief, cited source, script, used voices, strategy guidance, missing inputs, related decisions, and billing activity. Review frames use the reported clock and rate. Raw recordings use the original source clock and source_sample_rate. Use learn for help with the scene's current work. Supply a bare scene ID or scene:ID.",
		[]string{"cue context 01"},
	},
	{
		"mark", []string{"cue [--project DIR] mark TAKE CUE START_MS END_MS --sha HASH"},
		"After listening, confirm a dialogue cue with a nonempty half-open span on the original take clock. Use a distinct name and equal bounds to mark a point before the end of the take. Supply the digest from cue show take:ID. Use Scene.place with after for a confirmed line or at for a named marker. Remove and recreate a placement to use a new confirmation.",
		[]string{`cue mark take:local-01 greeting 300 400 --sha "$DIGEST"`, `cue mark take:local-01 door-opens 650 650 --sha "$DIGEST"`},
	},
	{
		"impact", []string{
			"cue [--project DIR] impact",
			"cue [--project DIR] impact line SCENE CUE TEXT",
			"cue [--project DIR] impact voice ID DIRECTION",
			"cue [--project DIR] impact bible TEXT",
			"cue [--project DIR] impact strategy ID",
		},
		"Run without arguments to find unresolved placement anchors. Preview a line rewrite, voice direction, production bible, or strategy change with the corresponding subcommand. See affected scenes, recording dependencies, decisions that lose coverage, retained approvals, and listening work. A strategy preview reports missing voice bindings and distinguishes changed job routes from guidance changes. An imported take without a provider receipt has unassessed request identity.",
		[]string{"cue impact", `cue impact line 01 first "The light is still on."`, `cue impact voice narrator "Leave room for a breath."`,
			`cue impact bible "$(cat revised-bible.md)"`, "cue impact strategy layered-scene@2"},
	},
	{
		"terms", []string{
			"cue [--project DIR] terms [--find TEXT]",
			"cue [--project DIR] terms --set TERM READING [--apply --base REV]",
			"cue [--project DIR] terms --remove TERM [--apply --base REV]",
			"cue [--project DIR] terms --note TERM --voice ID --reading TEXT --reason TEXT --evidence take:ID [--supersedes NOTE]",
		},
		"Suggest names and unusual words from active scenes, or find exact phrases with neighboring dialogue. Use --note to record a speaker's intentional variant with a reason and retained audio. Use --supersedes to replace that speaker's current note while keeping its history. Set and remove preview changes to spoken lines, recording dependencies, approvals, and listening work. Use --apply with the preview's revision. Readings match case and use the longest whole phrase at each position. Move acting tags outside a phrase to resolve blocked substitutions." + recordedSceneGuidance + " A producer revision request on script:ID also covers that scene's spoken readings.",
		[]string{`cue terms --find "river gate"`, `cue terms --set "river gate" "RIV-er gayt"`, `cue terms --remove "river gate" --apply --base "$REVISION"`, `cue terms --note sough --voice narrator --reading sow --reason "Use the regional vowel" --evidence take:local-01`},
	},
	{
		"storage", []string{"cue [--project DIR] storage [--verify]", "cue [--project DIR] storage --export PATH --out NEW_FILE"},
		project.StorageTotalsGuidance + " " + project.StorageCacheGuidance + " Use --verify to check each recovery object and working file against its recorded digest. The originals report checks the selected project's retained takes, sounds, listening samples, generation references, saved scene edits and scene mixes, and recordings received for paid orders. It excludes program renders and private auditions. A take's source_path is provenance only after import. Export a verified recovery object by passing its exact listed path to --export and a fresh caller path to --out. Detached copies can verify their local members.",
		[]string{"cue storage --verify", `cue storage --export "$OBJECT_PATH" --out recovered.wav`},
	},
	{
		"export", []string{"cue [--project DIR] export {brief|voice:ID|scene:ID|render:ID|sound:ID|take:ID} PATH"},
		"Write a working copy of a committed brief, voice card, scene, saved render, sound, or take to a fresh file in an existing directory. Exporting a take preserves the original WAV or MP3 bytes and leaves the path extension unchanged. Use the returned project revision as --base when importing document edits. Use the ref from cue render or cue master to export a digest-verified WAV. Use cue publish separately to register a program delivery.",
		[]string{"cue export brief bible.md", "cue export scene:01 opening.json", "cue export sound:bell bell.wav", "cue export take:01:performance original.mp3", `cue export "$REF" opening.wav`},
	},
	{
		"publish", []string{"cue [--project DIR] publish REF"},
		"Register a verified program master as a local delivery. Pass the master ref from cue render program for the current revision. Each active scene needs current approval and outstanding issues need a passing verification. The receipt includes the delivery ref, WAV digest, mastering settings, and render manifest. Find saved deliveries with cue history and inspect them with cue show delivery:ID.",
		[]string{`cue publish "$RENDER_REF"`, `cue show "$DELIVERY_REF"`},
	},
	{
		"decide", []string{decideUsage, decideIssueUsage},
		"Review a script:ID, voice:ID, take:ID, or scene:ID and use its current token from cue status. Approve the current inputs, request a revision, or add a note. A note preserves the current verdict and refreshes the token. A scene requires approvals of its script, used voices, and usable selected takes. For a delivery:ID, report the producer’s approval or revision request with --actor producer. Get a historical delivery’s token from cue history delivery:ID. Use --actor agent for your own decision or --actor producer to report a producer choice. For issue:ID, choose an offered remedy with the issue_version from cue issues ID as --revision and a nonblank reason. The issue form defaults to agent. Consultative policy requires the producer for every remedy. Delegated policy requires the producer for significant changes and extra spending. Autonomous choices stay within the brief, and purchases require separate authorization. A policy change reopens a selected issue for a new decision." + recordedSceneGuidance + " A scene choice covers any edit to that scene. A script:ID choice covers its document and readings. A voice:ID choice covers that card across all scenes. Only a current producer revise decision counts. Changes to the reviewed inputs invalidate it. Repair choices and generation permissions remain separate.",
		[]string{`cue decide script:01 "$TOKEN" approve --reason "The producer accepted the wording" --actor producer`,
			`cue decide issue:bell-overlap edit --revision "$ISSUE_VERSION" --reason "Preserve the delivery and fade the bell tail"`},
	},
	{
		"history", []string{"cue [--project DIR] history [TARGET]", "cue [--project DIR] history brief", "cue [--project DIR] history program", "cue [--project DIR] history take:ID", "cue [--project DIR] history issue:ID", "cue [--project DIR] history PROPOSAL"},
		"Read decision events in commit order for the project or one script:ID, voice:ID, take:ID, or scene:ID. Project history lists registered deliveries in publication order. Use a take, edit, or delivery reference to read its listening observations. Delivery history records the input revision and WAV digest for each decision. Use a scene reference to read recording switches and their reasons. Use history brief for brief replacements and their old and new revisions. Use history program for committed assembly edits and their parents. Run cue api Program.at to retrieve a saved plan or its chapter overrides. Use an issue reference to read its filing, remedy choices, checks, and supersession in order. Use a proposal ID to read its apply receipt.",
		[]string{"cue history", "cue history script:01", "cue history brief", "cue history program", "cue history take:local-01", "cue history issue:bell-overlap", `cue history "$PROPOSAL"`},
	},
	{
		"retire", []string{"cue [--project DIR] retire scene:ID --base REV --reason TEXT"},
		"Remove a scene from active work while retaining its document, history, and position. Substitute the current project revision from cue status for r42 and record the director's reason." + recordedSceneGuidance + " Restoring a retired scene needs no additional choice.",
		[]string{`cue retire scene:01 --base r42 --reason "Cut from rehearsal"`},
	},
	{
		"restore", []string{"cue [--project DIR] restore scene:ID --base REV --reason TEXT"},
		"Return a retired scene to its original place in active work. Substitute the current project revision from cue status for r42 and record the director's reason.",
		[]string{`cue restore scene:01 --base r42 --reason "Return to rehearsal"`},
	},
}

func help(args []string) (any, *commandError) {
	if len(args) == 0 {
		return rootHelp(), nil
	}
	topic := strings.Join(args, " ")
	for _, entry := range helpEntries {
		if topic == entry.Topic {
			return entry, nil
		}
	}
	diagnostic := &commandError{Code: "USAGE", Message: fmt.Sprintf("Unknown help topic %q.", topic), Hint: "Run cue help to see the available topics."}
	if related := relatedHelpTopic(strings.ToLower(topic)); related != "" {
		diagnostic.Hint = "Did you mean cue help " + related + "? " + diagnostic.Hint
	}
	return nil, diagnostic
}

type automationHelp struct {
	Description string   `json:"description"`
	Examples    []string `json:"examples"`
}

func rootHelp() any {
	var usage []string
	topics := make([]string, 0, len(helpEntries))
	seen := make(map[string]bool)
	for _, entry := range helpEntries {
		topics = append(topics, entry.Topic)
		for _, form := range entry.Usage {
			if !seen[form] {
				usage = append(usage, form)
				seen[form] = true
			}
		}
	}
	return struct {
		Automation automationHelp `json:"automation"`
		Usage      []string       `json:"usage"`
		Topics     []string       `json:"topics"`
		Discovery  string         `json:"discovery"`
		Workflow   []string       `json:"workflow"`
		Examples   []string       `json:"examples"`
	}{
		Automation: automationHelp{
			Description: "Before writing a separate program to automate a production, try Cue's built-in Starlark scripting. Use eval to query all scenes and run to edit scenes or audition mixes. A run previews changes by default. Use --apply with a key and reason to commit them. Scripts cannot place an order, grant spending or permission, or approve work.",
			Examples:    []string{"cue api", "cue api examples", `cue eval '[s.id for s in project.scenes]'`, "cue run @builtin/review-joins --arg scene=01"},
		},
		Usage:     usage,
		Topics:    topics,
		Discovery: "Cue searches upward from the physical working directory and opens the nearest .cue/project.json marker. Use --project PATH to select an exact root. Use cue init PATH to create a project. Help works from any directory.",
		Workflow: []string{
			"Use cue help workflows for a guided route with sample commands from adaptation through delivery and billing recovery.",
			"Start with cue init and cue import source. Use cue next to work through the producer interview, then cue setup --preview and cue setup to review and freeze the brief.",
			"Use cue help adapt to plan the adaptation and cue help direct to find direction and prompt examples.",
			"Use cue status to see scene readiness and cue context to adapt and cast a scene from its brief and source. Use cue help import scene and cue help import voice for the JSON formats.",
			"Use cue eval for a read-only production query, cue run for scripted reports, and cue api to find script operations, examples, and registered recipes.",
			"Use cue terms to find pronunciations to check and preview reading changes across active scenes.",
			"Use cue estimate --script to forecast a directed script before attaching recordings to the cast.",
			"Use cue mark to confirm a line span or a named point on a take. Use cue impact to find unresolved anchors or preview how a line, voice direction, bible, or strategy change affects recordings and review.",
			"Use cue reference to attach samples to a voice card, cue compare to hear its listening samples, and cue show voice:ID to inspect generation permission.",
			"Use cue plan to identify a ready scene's recording jobs, cue prompts to inspect their inputs, and cue compile to export them locally. Use cue estimate SCENE to prepare offline recording quotes.",
			"Use cue budget to inspect or set the project spending limit, cue grant to record the producer's authorization for an exact quote, and cue jobs to inspect provider attempts.",
			"Use cue submit QUOTE --grant ID to order an authorized recording. Use cue poll JOB to check queued fal work and cue show JOB to find a ready take. Use cue recover JOB to finish an interrupted delivery from saved evidence.",
			"Use cue sync-cost JOB or cue sync-cost --pending to reconcile OpenRouter billing. For manual settlement, verify the provider charge and run cue charge JOB MICROS --reason TEXT.",
			"Use cue import take to register recordings, cue check to verify the selected scene inputs, and cue listen take:ID to hear a retained take.",
			"Use cue takes to find earlier recordings, keep a performance with its script, and compare excerpts.",
			"Use cue sound to save a reusable recording or excerpt and cue sounds to find it in a later session.",
			"Use cue review to listen through a take in overlapping pages and report heard intervals. Use cue status for coverage and cue history REF for evidence. A scene mix has its own reference and review coverage.",
			"Use the issue_report action from project listening or review to file a defect with evidence and remedy choices. Use cue issues to reopen it and cue decide issue:ID to record a remedy under the current policy.",
			"Use cue run --propose to save auditioned options, cue proposals to find them, and cue apply to select one with a reason.",
			"Use cue verify to record an issue outcome after listening. Use cue history issue:ID to revisit its choices, checks, and supersession.",
			"Use approval tokens from cue status with cue decide to record approvals, revision requests, and notes. Use cue history to read decisions and their attribution.",
			"Use cue analyze to locate quiet spans, tones, and sharp attacks, then audition the relevant passage with cue listen. Use cue reel to compare recurring sounds or manual excerpts.",
			"Use cue windows to plan full listening coverage or find candidate excerpts for endings, effects, and sample matches.",
			"Use cue import transcript to attach optional evidence. Use cue review take:ID --diff to find playback windows for discrepancies.",
			"Use cue suggest to prepare a layered draft, cue mix-check to measure a mix, cue audition to hear draft joins or cue windows, and cue render or cue master to keep an exportable WAV.",
			"Use cue program --check to inspect the assembled timeline and cue program to save the master and chapters.",
			"Use cue render program to set explicit master gain and a peak ceiling. Use cue export to share a WAV copy and cue publish to register a delivery after review. Use cue check program --audit --cold to independently reproduce a saved delivery.",
			"Use cue check --lines --source FILE to prepare standalone line readings, cue check --lines PLAN to measure them, and cue render --lines PLAN --out FILE to save a listening copy.",
			"Use cue export to make working copies for editing. Use cue help TOPIC for argument shapes and examples.",
		},
		Examples: []string{"cue init ./production", "cue --project ./production import source story.txt --id story", "cue --project ./production next"},
	}
}

func relatedHelpTopic(topic string) string {
	var related string
	best := 3
	for _, entry := range helpEntries {
		if distance := editDistance(topic, entry.Topic); distance < best {
			related, best = entry.Topic, distance
		}
	}
	if related == "" {
		command, _, _ := strings.Cut(topic, " ")
		for _, entry := range helpEntries {
			if entry.Topic == command {
				return command
			}
		}
	}
	return related
}

func editDistance(input, candidate string) int {
	row := make([]int, len(candidate)+1)
	for j := range row {
		row[j] = j
	}
	for i := 0; i < len(input); i++ {
		diagonal := row[0]
		row[0] = i + 1
		for j := 0; j < len(candidate); j++ {
			replacement := diagonal
			if input[i] != candidate[j] {
				replacement++
			}
			diagonal = row[j+1]
			row[j+1] = min(row[j]+1, diagonal+1, replacement)
		}
	}
	return row[len(candidate)]
}
