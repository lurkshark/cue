package scripthost

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

const (
	orderLookup    = `project.order("ORDER_ID")`
	orderRequired  = "Prepare an order with cue run and replace ORDER_ID with its ID."
	orderExample   = `report(production.order(production.compile(project.scene("07")), label="Scene 07"))`
	orderTimeUnits = "USD micros and Unix milliseconds"
)

type orderView struct{ project.Order }

func (v orderView) result() (any, error) {
	value, err := jsonScriptValue(v.Order)
	if err != nil {
		return nil, err
	}
	summary := value.(map[string]any)
	setOrderResultIdentity(summary, v.Revision)
	if parts, ok := summary["parts"].([]any); ok {
		for _, part := range parts {
			setOrderResultIdentity(part.(map[string]any), v.Revision)
		}
	}
	omitResultDigests(summary)
	return summary, nil
}

type orderPartView struct {
	project.OrderPart
	revision string
}

func (v orderPartView) result() (any, error) {
	value, err := jsonScriptValue(v.OrderPart)
	if err != nil {
		return nil, err
	}
	summary := value.(map[string]any)
	setOrderResultIdentity(summary, v.revision)
	omitResultDigests(summary)
	return summary, nil
}

func setOrderResultIdentity(summary map[string]any, revision string) {
	if id, ok := summary["id"]; ok {
		summary["ref"] = id
		summary["revision"] = revision
	}
}

func orderObject(order project.Order) *script.Object {
	return &script.Object{Type: "order", Key: order.ID, Data: orderView{order}}
}

func (h *host) bindOrders(projectMembers map[string]script.Operation, types map[string]script.ObjectType) {
	projectMembers["budget"] = document(script.Operation{Invoke: h.budget}, "project.budget()",
		"Read the budget, confirmed charges, open holds, available funds, overruns and outside charges.",
		"dictionary", "USD micros", "report(project.budget())")
	projectMembers["order"] = document(stringMethod("id", false, h.order), "project.order(id)",
		"Inspect a recording order and its current grant.", "order", orderTimeUnits,
		requiring("report("+orderLookup+")", orderRequired), "ORDER_NOT_FOUND")
	projectMembers["orders"] = document(memberProperty(h.orders), "project.orders",
		"List prepared orders in the order they were created.", "collection of order", orderTimeUnits, "report(project.orders)")
	types["production"].Members["order"] = document(script.Operation{
		Effect: true,
		Parameters: []script.Parameter{
			{Name: "requests", Types: []string{"list"}},
			{Name: "label", Types: []string{"string"}, Optional: true},
			{Name: "replace_damaged", Types: []string{"bool"}, Optional: true},
		},
		Invoke: h.prepareOrder,
	}, `production.order(requests, label="", replace_damaged=False)`, "Freeze recording requests when the run succeeds. Apply changes to their inputs first. Set replace_damaged to authorize preparing a replacement for paid audio that cannot be restored.", "order", orderTimeUnits,
		requiring(orderExample, productionRequired), "INVALID_ORDER", "GENERATION_PERMISSION_REQUIRED", "ORDER_AMOUNT_RANGE", "UNRESERVED_SPEND")

	orderMembers := map[string]script.Operation{
		"parts": document(memberProperty(func(call *script.Call) (any, error) {
			order := call.Receiver.Data.(orderView)
			parts := make([]any, 0, len(order.Parts))
			for _, part := range order.Parts {
				parts = append(parts, &script.Object{
					Type: "order.part", Key: part.ID, Data: orderPartView{part, order.Revision},
				})
			}
			return parts, nil
		}), "order.parts", "Read each frozen order part.", "list of order parts", orderTimeUnits,
			requiring("report("+orderLookup+".parts)", orderRequired)),
	}
	partMembers := map[string]script.Operation{
		"request": document(memberProperty(func(call *script.Call) (any, error) {
			part := call.Receiver.Data.(orderPartView)
			return &script.Object{Type: "request", Key: part.ID, Data: requestView{
				job: part.Request(), ref: part.ID, revision: part.revision, scene: strings.TrimPrefix(part.Scene, project.ScenePrefix),
			}}, nil
		}), "order.part.request", "Inspect the exact frozen recording request.", "request", unitless,
			requiring("report("+orderLookup+".parts[0].request.prompt)", orderRequired)),
	}
	partLookup := orderLookup + ".parts[0]"
	for _, field := range []struct{ name, kind, units string }{
		{"id", "string or None", unitless}, {"ref", "string or None", unitless}, {"revision", "string", unitless},
		{"label", "string", unitless}, {"state", "string", unitless},
		{"estimate_micros", "integer", "USD micros"}, {"reserve_micros", "integer", "USD micros"},
		{"expires_at", "integer", "Unix milliseconds"}, {"grant", "dictionary or None", orderTimeUnits},
	} {
		orderMembers[field.name] = orderSummaryProperty("order", field.name, field.kind, field.units, orderLookup)
	}
	for _, field := range []struct{ name, kind, units string }{
		{"id", "string or None", unitless}, {"ref", "string or None", unitless}, {"revision", "string or None", unitless},
		{"job", "string", unitless}, {"scene", "string", unitless},
		{"state", "string", unitless}, {"take", "string or None", unitless}, {"generation_id", "string or None", unitless},
		{"request_id", "string or None", unitless},
		{"estimate_micros", "integer or None", "USD micros"}, {"reserve_micros", "integer or None", "USD micros"},
		{"hold_micros", "integer or None", "USD micros"}, {"charge_micros", "integer or None", "USD micros"},
	} {
		partMembers[field.name] = orderSummaryProperty("order.part", field.name, field.kind, field.units, partLookup)
	}
	types["order"] = withSummary(orderMembers, "order", requiring("report("+orderLookup+".summary())", orderRequired))
	types["order.part"] = withSummary(partMembers, "order.part", requiring("report("+partLookup+".summary())", orderRequired))
}

func (h *host) budget(call *script.Call) (any, error) {
	view := call.Receiver.Data.(projectView)
	budget, err := view.run.Budget()
	if err != nil {
		return nil, err
	}
	for _, charge := range budget.ExternalCharges {
		if _, err := call.ReserveMemory(256 + int64(len(charge.GenerationID)) + int64(len(charge.Reason))); err != nil {
			return nil, err
		}
	}
	return jsonScriptValue(budget)
}

func orderSummaryProperty(kind, field, returns, units, lookup string) script.Operation {
	return document(memberProperty(func(call *script.Call) (any, error) {
		value, err := resultOf(call.Receiver)
		if err != nil {
			return nil, err
		}
		return value.(map[string]any)[field], nil
	}), kind+"."+field, "Read "+strings.ReplaceAll(field, "_", " ")+" for this "+strings.ReplaceAll(kind, ".", " ")+".",
		returns, units, requiring("report("+lookup+"."+field+")", orderRequired))
}

func (h *host) prepareOrder(call *script.Call) (any, error) {
	items, _ := call.Arguments["requests"].([]any)
	label, _ := call.Arguments["label"].(string)
	replace, _ := call.Arguments["replace_damaged"].(bool)
	if _, err := call.ReserveMemory(int64(len(label)) + int64(len(items))*512); err != nil {
		return nil, err
	}
	requests := make([]project.OrderRequest, 0, len(items))
	for _, item := range items {
		if err := call.Check(); err != nil {
			return nil, err
		}
		object, ok := item.(*script.Object)
		if !ok || object.Type != "request" {
			return nil, fmt.Errorf("%w: pass a list of objects from production.compile", project.ErrOrderRequest)
		}
		view := object.Data.(requestView)
		if view.historical {
			return nil, fmt.Errorf("%w: compile current production requests before preparing an order", project.ErrOrderRequest)
		}
		requests = append(requests, project.OrderRequest{Scene: view.scene, Job: view.job})
	}
	order, err := h.changeRun.PrepareOrder(requests, label, replace, h.rateAvailable, h.requestCompileOptions(call))
	if err != nil {
		return nil, err
	}
	return orderObject(order), nil
}

func (h *host) order(call *script.Call) (any, error) {
	view := call.Receiver.Data.(projectView)
	order, err := view.run.Order(call.Arguments["id"].(string), view.base)
	if err != nil {
		return nil, err
	}
	return checkedOrderObject(call, order)
}

func (h *host) orders(call *script.Call) (any, error) {
	view := call.Receiver.Data.(projectView)
	orders := []any{}
	err := view.run.Orders(view.base, func(order project.Order) error {
		object, err := checkedOrderObject(call, order)
		if err != nil {
			return err
		}
		orders = append(orders, object)
		return nil
	})
	return orders, err
}

func checkedOrderObject(call *script.Call, order project.Order) (*script.Object, error) {
	if _, err := call.ReserveMemory(int64(len(order.Label)) + int64(len(order.Parts))*512); err != nil {
		return nil, err
	}
	for _, part := range order.Parts {
		request := part.Request().Request
		bytes := int64(len(request.Prompt))
		for _, turn := range request.Turns {
			bytes += int64(len(turn.Text) + len(turn.Voice))
		}
		if _, err := call.ReserveMemory(bytes); err != nil {
			return nil, err
		}
	}
	return orderObject(order), call.Check()
}
