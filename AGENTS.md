<!-- fireweed:start -->
This project uses fireweed. Specs and change files are the source of truth.
Run `fireweed playbook author-change` before authoring changes and
`fireweed context <change>` before each step.
<!-- fireweed:end -->

## Working in this repository

The product contract is in SYSTEM.md and packages/*/SPEC.md. Use cue-design.md for design intent. README.md covers building, verification and how a change moves through the queue.

A worker assigned one phase must stay in that phase and use its Fireweed playbook. Never launch a nested worker from a phase, advance the queue yourself as a worker, or manually commit phase work. Audit agents follow the audit reading restrictions.

Behavior changes go through a change file. Commit edits to the protected files in fireweed.yaml directly, apart from any change's phase commits.

Keep creative examples and production data separate from executable behavior. Use American English. Keep audio generation offline in development, including in examples and verification. Never use real provider keys.
