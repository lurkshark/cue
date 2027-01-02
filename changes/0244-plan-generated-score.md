---
bases:
    CUE-576: 056b8707
    CUE-577: 2cf29ab8
module: cue
---

## Motivation

The producer needs a quote for one new theme even when several scenes and a transition use it. Counting every entrance as a purchase would overstate the budget.

## Interface

Allow `project.configure_recording(score={"source": "generated", "model": "google/lyria-4", "via": "fal"})` and the equivalent OpenRouter choice. Support optional `output_format` on generated score only, default MP3, with WAV available on fal. Expose `production.compile(piece)` and include shared work under `production.plan()`. Compiling a scene remains local to its own recording jobs. No external work occurs.

## Added

### new:score-configuration
Generated score MUST validate provider, model, output format and required inputs without changing any other role. Give a field-specific error for incompatible settings. Expose the resolved route in project inspection. Changing it affects only score requests. Do not choose a provider by availability.

### new:compile-project-piece
A committed piece MUST compile independently before first placement. Show its prompt, model, route, expected format, duration guidance, price basis and blockers. Identify routes limited to offline planning. Never attach voices or include placement directions. An out-of-range generation target offers an import or excerpt with explicit length revision. Supplied recordings remain usable regardless of length.

### new:score-plan-scope
Project planning MUST include each piece used by active scenes or direct program placements once and list all those uses. A scene subset includes only pieces used by those scenes. Ignore unused library entries, including retired-only uses. Deduplicate identical requests across pieces and show their distinct targets. Preserve separate review of the old selection.

## Modified

### CUE-576
The plan MUST show each job once with record, duplicate, kept, import, blocked or unpriced, subject to reuse and pending states. Missing imports include unlinked music and linked pieces configured for import. Generated pieces follow request availability. Selected imports are kept. Imports and kept jobs add no cost or incompleteness. Drafts are blocked and retired scenes omitted.

### CUE-577
Totals MUST count only new recording jobs. Reserve 50 percent above the estimate for duration billing, exactly the estimate otherwise, including one per-track charge for a new piece. An unavailable price, blocked piece or blocked scene marks the total incomplete. Show the existing separate forecast for computable blocked work.

## Removed

## Decisions

## Notes

Create two scenes sharing one 60-second theme, two short placements, a program-only piece and an unused third piece. Compare a full and restricted plan. Check 100,000 micros once for a new theme, changed duration, an explicitly unpriced rate and zero purchasing when imported. Do not advertise submission until available.
