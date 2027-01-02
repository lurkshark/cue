---
bases:
    CUE-575: a46c3447
    CUE-576: 056b8707
    CUE-577: 2cf29ab8
    CUE-578: 1e905ae5
module: cue
---

## Motivation

The producer needs a quote for one new theme even when several scenes and a transition use it. Counting every entrance as a purchase would overstate the budget.

## Interface

Allow `project.configure_recording(score={"source": "generated", "model": "google/lyria-4", "via": "fal"})` and the equivalent OpenRouter choice. Support optional `output_format` on generated score only, default MP3, with WAV available on fal. Expose `production.compile(piece, seed=None)` and include shared work under `production.plan()`. A seed asks for another rendition of the same brief. It belongs to that request and is never stored on the piece. Compiling a scene remains local to its own recording jobs. No external work occurs.

## Added

### new:score-configuration
Generated score MUST validate provider, model, output format and required inputs without changing any other role. Give a field-specific error for incompatible settings. Expose the resolved route in project inspection. Changing it affects only score requests. Do not choose a provider by availability.

### new:compile-project-piece
A committed piece MUST compile independently before first placement. Show its prompt, model, route, expected format, duration guidance, price basis and blockers. Identify routes limited to offline planning. Never attach voices or include placement directions. An out-of-range generation target offers an import or excerpt with explicit length revision. Supplied recordings remain usable regardless of length.

### new:score-plan-scope
Project planning MUST include each piece used by active scenes or direct program placements once and list all those uses. A scene subset includes only pieces used by those scenes. Ignore unused library entries, including retired-only uses. Deduplicate identical requests across pieces and show their distinct targets. Preserve separate review of the old selection.

### new:score-candidates
Planning and missing-recording inspection MUST distinguish a retained selection, available candidates awaiting choice, verified reuse elsewhere, pending generation and a missing recording. Never suggest a purchase solely because selection is outstanding. Report an older brief for review separately from the cost of an explicitly requested new rendition. A route change alone preserves the old audio and approval.

### new:seed-renditions
A recording that differs from the current piece only by seed MUST count as a rendition of it. It is an available candidate, needs no brief review and never leaves the piece missing. Only an explicit request with a new seed asks for another purchase.

## Modified

### CUE-575
A blocked job MUST state its reason, retain its estimate when the text is complete and add nothing to purchases. Include all computable generation estimates in `forecast_micros`, including blocked work before casting. Count a shared score request once. Mark missing estimates incomplete only for jobs requiring generation. Keep the known subtotal separate.

### CUE-576
The plan MUST show each job once with record, duplicate, kept, import, blocked or unpriced, subject to reuse and pending states. Missing imports include unlinked music and linked pieces configured for import. Generated pieces follow request availability. Selected imports are kept. Imports and kept jobs add no cost or incompleteness. Drafts are blocked and retired scenes omitted.

### CUE-577
Totals MUST count only new recording jobs. Reserve 50 percent above the estimate for duration billing, exactly the estimate otherwise, including one per-track charge for a new piece. An unavailable price on new work, blocked piece or blocked scene marks the total incomplete. Show the existing separate forecast for computable blocked work.

### CUE-578
Jobs stopped for one reason MUST share one entry in `blockers` identifying affected scenes, project pieces and program uses as applicable.

## Removed

## Decisions

## Notes

Create two scenes sharing one 60-second theme, two short placements, a program-only piece and an unused third piece. Compare a full and restricted plan. Check 100,000 micros once for a new theme, changed duration, an explicitly unpriced rate and zero purchasing when imported. Compile the same brief with a new seed beside a selected take and check that the plan still adds no purchase. Do not advertise submission until available.
