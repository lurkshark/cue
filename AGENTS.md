<!-- fireweed:start -->
This project uses fireweed. Specs and change files are the source of truth.
Run `fireweed playbook author-change` before authoring changes and
`fireweed context <change>` before each step.
<!-- fireweed:end -->

## Cue

If you are coordinating the rebuild, read HANDOFF.md and SYSTEM.md. Work on the first eligible change. The optional reference archive is historical evidence. Keep the implementation original and the evals observable through the public interface.

If Fireweed assigned you a phase, follow its context and playbook. Do not run a nested worker, advance another phase, mark your own audit complete or commit by hand. Use the module's retained API for evals. Leave user media, secrets, model calls and network access out of the test path. Write American English. Use the original story's spelling inside quotations.
