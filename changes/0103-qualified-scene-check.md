---
module: cue
---

## Motivation

A director can name a scene program. Its recording check now opens the whole program instead, and next can send the listener to the wrong operation. The director must be able to check this scene even while another chapter is unfinished.

## Interface

Accept cue check scene:ID for a scene recording check. Keep check program for the program preview, check program --audit for delivery audits, and the existing bare scene IDs for ordinary recording checks. Explain the distinction in help.

## Added

### new:qualified-scene-check
A qualified scene:ID passed to check MUST check that scene's recordings, including scene:program, with the same jobs, diagnostics and review actions as ordinary scene checks. Whenever Cue directs the caller to check the recordings of the scene named program, next_args MUST use scene:program. Bare check program MUST keep previewing the whole program, and check help must explain the two forms.

## Modified

## Removed

## Decisions

## Notes

Exercise both a playable and a missing recording. Follow the actual suggested arguments in a project whose first review is for scene:program. Keep existing bare-ID suggestions for ordinary scenes.
