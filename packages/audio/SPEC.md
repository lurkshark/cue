---
depends_on: []
id_prefix: AUD
name: audio
---

# audio

Sound processing that needs no project, catalog, file or command.

## Specs

### AUD-001
Converting F frames from rate A to rate B MUST produce F x B / A frames, rounded up. Output frame k represents the source at time k / B, so a sound keeps its position.

### AUD-002
Tones up to 90% of half the lower rate MUST keep their level within 0.5 dB.

### AUD-003
When converting to a higher rate, false tones from a tone up to 90% of half the source rate MUST be at least 80 dB below it. When converting to a lower rate, a tone at least 10% above half the output rate MUST come out at least 80 dB below its original level.

### AUD-004
Any requested output range MUST equal the same frames of the full conversion exactly, whatever ranges were requested before.

### AUD-005
The signal before the first source frame and after the last MUST be treated as holding that frame's value. A constant signal stays constant to both ends.

### AUD-006
When the two rates are equal, output samples MUST equal the source samples exactly.

### AUD-007
A rate or frame count that isn't positive, or a range outside the output, MUST return an error and no samples.

## Decisions

- band-limited-resampling: Output ranges use half-open frame indices. An empty range at any position through the output frame count returns zero samples.

- band-limited-resampling: The caller fills blocks identified by absolute source frame index, and each requested block is within the source frame count. A block read error ends the conversion and returns no samples.

- band-limited-resampling: A conversion whose rounded frame count exceeds int64 returns an error. A nonempty range with a nil reader returns an error.
