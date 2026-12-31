---
name: script
id_prefix: SCR
depends_on: []
---

# script

Runs a Starlark program or expression within strict limits, with only the values and operations that its caller supplies. It knows nothing about projects or audio.

## Specs

When naming Go eval tests, a letter immediately before a spec prefix prevents ID matching. Test_GRT_001_Name matches GRT-001; TestGRT001 does not match GRT-001.

## Decisions
