---
module: cue
---

## Motivation

In Averoigne, a place or a lowercase word could vary as easily as a person's name.

## Interface

cue terms [--find TEXT]; cue terms --set TERM READING | --remove TERM [--apply --base REV].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:reading-glossary-inventory
Inventory MUST suggest people, places, named things and unusual terms across ordered scenes. Exact phrase lookup MUST also find arbitrary lowercase and Unicode terms, with cue, speaker and adjacent dialogue. Avoid accidental substring replacement inside another word.

### new:reading-glossary-spoken
Setting or removing a reading MUST first preview affected scenes, speakers and before/after lines. Explicit apply at a current base MUST persist case-sensitive longest whole-phrase substitutions in spoken text only. Preserve script spelling and punctuation and reject invalid markup, conflicts and stale application. Both operations are previews by default. Show any blocked substitutions and never partially apply a batch.

## Modified

## Removed

## Decisions
