package hosted

import (
	"fmt"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func sceneSetEnvelopes(o *object) (starlark.Value, error) {
	return bindMutation(o, "set_envelopes", func(b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var digest string
		var value starlark.Value
		invalid := func(detail string) error { return project.InvalidEnvelope(o.id, detail) }
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "master_sha256", &digest, "intervals", &value); err != nil {
			return nil, invalid(err.Error())
		}
		list, ok := audioSequence(value)
		if !ok {
			return nil, invalid("intervals must be a list or tuple of dictionaries")
		}
		if err := o.host.debitScratch(int64(list.Len()) * 160); err != nil {
			return nil, err
		}
		intervals := make([]project.EnvelopeInterval, list.Len())
		for i := range intervals {
			if err := o.host.checkTime(); err != nil {
				return nil, err
			}
			e := &intervals[i]
			var mute starlark.Value
			var gain *float64
			name := fmt.Sprintf("interval %d", i+1)
			if err := unpackTreatmentDict(name, list.Index(i), "start_ms", &e.StartMS, "end_ms", &e.EndMS,
				"mute?", &mute, "gain_db?", treatmentOptionalNumber(&gain), "fade_in_ms?", &e.FadeInMS, "fade_out_ms?", &e.FadeOutMS); err != nil {
				return nil, invalid(err.Error())
			}
			switch {
			case mute == starlark.True && gain == nil:
				e.Mute = true
			case mute == nil && gain != nil:
				e.GainDB = *gain
			default:
				return nil, invalid(name + " needs exactly one target, mute=True or gain_db")
			}
		}
		take, _, dry, err := placementPerformance(o)
		if err != nil {
			return nil, err
		}
		if take.Ref == "" {
			return nil, invalid("select a performance before setting envelopes")
		}
		dryDigest, err := dry.WAVDigest(o.host.checkTime)
		if err != nil {
			return nil, err
		}
		return starlark.None, o.host.working.SetEnvelopes(o.id, digest, dryDigest, dry.Frames(), intervals)
	})
}
