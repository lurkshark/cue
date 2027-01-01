package scripthost

import (
	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type deliveryView struct{ project.Delivery }

func (v deliveryView) result() (any, error) {
	settings, err := jsonScriptValue(v.Settings)
	if err != nil {
		return nil, err
	}
	return record{
		"ref": v.Ref, "render": v.Render, "revision": v.Manifest.InputRevision,
		"digest": v.Digest, "settings": settings, "frames": v.Manifest.Frames,
		"duration_ms": v.Manifest.DurationMS,
	}.result()
}

func deliveryObject(d project.Delivery) *script.Object {
	return &script.Object{Type: "delivery", Key: d.Ref, Data: deliveryView{d}}
}

func (h *host) bindDeliveries(members map[string]script.Operation, types map[string]script.ObjectType) {
	const publishSetup = renderSetup + " Resolve open issues and record current approvals for each active scene."
	const deliverySetup = "Publish a stored program render and apply the saved change first."
	const deliveryExample = "d = project.deliveries[0]\n"
	members["publish"] = document(script.Operation{
		Effect: true, Parameters: []script.Parameter{{Name: "render", Types: []string{"render"}}},
		Invoke: func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(projectView)
			if view.base {
				return nil, errReadOnlyView
			}
			render := call.Arguments["render"].(*script.Object).Data.(renderView)
			defer h.pauseAudioClock(call)()
			delivery, err := view.run.Publish(render.ScriptRender)
			if err != nil {
				return nil, err
			}
			return deliveryObject(delivery), nil
		},
	}, "project.publish(render)", "Stage publication of a current retained program render after checking scene approvals and open issues.", "delivery", unitless,
		requiring(renderExample+"report(project.publish(r))", publishSetup), "RENDER_NOT_PUBLISHABLE", "STALE_RENDER", "PUBLICATION_BLOCKED", "STALE_AUDIO_SOURCE")
	members["deliveries"] = document(memberProperty(func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		rows, err := view.run.Deliveries(view.base)
		if err != nil {
			return nil, err
		}
		items := make([]any, 0, len(rows))
		for _, row := range rows {
			if err := call.Check(); err != nil {
				return nil, err
			}
			if _, err := call.ReserveMemory(384); err != nil {
				return nil, err
			}
			items = append(items, deliveryObject(row))
		}
		return items, nil
	}), "project.deliveries", "List deliveries in publication order, including publications staged in this preview.", "list of delivery", unitless, "report(project.deliveries)")
	members["delivery_report"] = document(script.Operation{
		Parameters: []script.Parameter{{Name: "delivery", Types: []string{"delivery"}}},
		Invoke: func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(projectView)
			delivery := call.Arguments["delivery"].(*script.Object).Data.(deliveryView)
			defer h.pauseAudioClock(call)()
			report, err := view.run.DeliveryReport(delivery.Delivery, view.base)
			if err != nil {
				return nil, err
			}
			return jsonScriptValue(report)
		},
	}, "project.delivery_report(delivery)", "Inspect a delivery's audio integrity, scene takes, open issues, approvals, unheard ranges, confirmed charges and open holds.", "dictionary", audioUnits+" and USD micros",
		requiring(deliveryExample+"report(project.delivery_report(d))", deliverySetup))

	deliveryMembers := recordMembers("delivery", []string{"ref", "render", "revision", "digest", "settings", "frames", "duration_ms"})
	for _, prop := range []struct{ name, helper, returns, units string }{
		{"ref", "Read the published delivery reference.", "string", unitless},
		{"render", "Read the retained render reference.", "string", unitless},
		{"revision", "Read the content revision that was rendered.", "string", unitless},
		{"digest", "Read the retained master file digest.", "string", unitless},
		{"settings", "Read the mastering settings retained for this delivery.", "dictionary", audioUnits},
		{"frames", "Read the length of the retained master in frames.", "integer", "48 kHz frames"},
		{"duration_ms", "Read the duration of the retained master.", "integer", "Milliseconds"},
	} {
		deliveryMembers[prop.name] = document(deliveryMembers[prop.name], "delivery."+prop.name,
			prop.helper, prop.returns, prop.units, requiring(deliveryExample+"report(d."+prop.name+")", deliverySetup))
	}
	types["delivery"] = withSummary(deliveryMembers, "delivery", requiring(deliveryExample+"report(d.summary())", deliverySetup))
}
