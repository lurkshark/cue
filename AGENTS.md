<!-- fireweed:start -->
This project uses fireweed. Specs and change files are the source of truth.
Run `fireweed playbook author-change` before authoring changes and
`fireweed context <change>` before each step.
<!-- fireweed:end -->

## Running the rebuild

A goal agent coordinating the full queue follows README.md. A worker assigned one phase must stay in that phase and use its Fireweed playbook. Never launch a nested worker from a phase, advance the queue yourself as a worker, or manually commit phase work. Audit agents follow the audit reading restrictions.

Use this checkout alone. The product contract is in SYSTEM.md and the authored changes. Use cue-design.md for design intent. Keep creative examples and production data separate from executable behavior. Use American English. Keep audio generation offline during the rebuild, including in examples and verification.
