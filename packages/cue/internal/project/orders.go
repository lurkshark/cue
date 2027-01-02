package project

import (
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	orderPrefix          = "order_"
	orderCollection      = "orders"
	orderSpendDependency = "order-spending"
	orderReuseDependency = "order-reuse:"
)

var (
	ErrOrderMissing    = errors.New("recording order was not found in this project")
	ErrOrderExpired    = errors.New("the recording order has expired")
	ErrOrderStale      = errors.New("none of the unsent recording parts still match the committed project")
	ErrOrderPermission = errors.New("generation permission was withdrawn or changed for this order")
	ErrOrderRequest    = errors.New("an order needs a nonempty list of usable compiled recording requests")
	ErrOrderLabel      = errors.New("the order label must be valid UTF-8 text")
)

type OrderRequest struct {
	Scene string
	Job   ProductionJob
}

type Order struct {
	ID             string      `json:"id,omitempty"`
	Label          string      `json:"label"`
	Revision       string      `json:"revision"`
	ExpiresAt      int64       `json:"expires_at"`
	EstimateMicros int64       `json:"estimate_micros"`
	ReserveMicros  int64       `json:"reserve_micros"`
	UnpricedParts  int         `json:"unpriced_parts"`
	State          string      `json:"state"`
	Guidance       string      `json:"guidance,omitempty"`
	Parts          []OrderPart `json:"parts"`
	Grant          *OrderGrant `json:"grant,omitempty"`
}

type OrderPart struct {
	ID             string             `json:"id,omitempty"`
	Scene          string             `json:"scene"`
	Job            string             `json:"job"`
	Provider       string             `json:"provider"`
	Model          string             `json:"model"`
	RequestDigest  string             `json:"request_digest"`
	References     []ReferenceSummary `json:"references"`
	EstimateMicros *int64             `json:"estimate_micros"`
	ReserveMicros  *int64             `json:"reserve_micros"`
	HoldMicros     *int64             `json:"hold_micros,omitempty"`
	ChargeMicros   *int64             `json:"charge_micros,omitempty"`
	State          string             `json:"state"`
	Take           string             `json:"take,omitempty"`
	GenerationID   *string            `json:"generation_id,omitempty"`
	RequestID      string             `json:"request_id,omitempty"`
	Guidance       string             `json:"guidance,omitempty"`
	Attempt        string             `json:"attempt,omitempty"`
	FailureCode    string             `json:"failure_code,omitempty"`
	FailureReason  string             `json:"failure_reason,omitempty"`
	HTTPStatus     *int               `json:"http_status,omitempty"`

	request    CompiledRequest
	permission []string
	attemptRef string
	replaces   string
}

func (part OrderPart) HasSubmission() bool { return part.attemptRef != "" }

func (part OrderPart) Request() ProductionJob {
	action := "record"
	switch {
	case part.State == "reused":
		action = "reuse"
	case part.State == "pending" && part.attemptRef == "":
		action = "pending"
	case part.EstimateMicros == nil:
		action = "unpriced"
	}
	return ProductionJob{Job: part.Job, Action: action, Digest: part.RequestDigest, EstimateMicros: part.EstimateMicros,
		ReserveMicros: part.ReserveMicros, Request: part.request, Reason: part.Guidance}
}

func (r *ChangeRun) PrepareOrder(requests []OrderRequest, label string, replaceDamaged bool, rateAvailable func(string, string) bool, opts CompileOptions) (Order, error) {
	if len(requests) == 0 {
		return Order{}, ErrOrderRequest
	}
	if !utf8.ValidString(label) || strings.ContainsRune(label, 0) {
		return Order{}, ErrOrderLabel
	}
	strategy, err := r.Strategy(false)
	if err != nil {
		return Order{}, err
	}
	if err := r.observe(glossaryReadingsRef); err != nil {
		return Order{}, err
	}

	order := Order{Label: label, Revision: r.base.Revision, State: "prepared", ExpiresAt: r.startedAt.Add(changeLifetime).UnixMilli()}
	seen := make(map[string]bool)
	integrity := make(map[string]string)
	rates := make(map[[2]string]bool)
	if opts.references == nil {
		opts.references = make(map[string]bool)
	}
	opts.observeAudio = r.observeAudio
	committed := orderRequestCache{view: r.base, opts: opts}
	working := orderRequestCache{view: r.view(false), opts: opts, generationEdits: r.voiceGeneration}
	for _, item := range requests {
		job, request := item.Job, item.Job.Request
		if job.Digest == "" || job.Action == "import" {
			return Order{}, sceneProblem(ErrOrderRequest, job.Job, job.Reason)
		}
		if seen[job.Digest] {
			continue
		}
		seen[job.Digest] = true
		var sceneRef, selected string
		if item.Scene != "" {
			sceneRef = ScenePrefix + item.Scene
		}
		if request.audition == nil {
			scene, err := r.Scene(item.Scene, false, true)
			if err != nil {
				return Order{}, err
			}
			if err := r.observeRequestScene(scene, strategy); err != nil {
				return Order{}, err
			}
			selected, err = r.takeSelection(item.Scene, job.Job, false)
			if err != nil {
				return Order{}, err
			}
		}
		part := OrderPart{
			Scene: sceneRef, Job: job.Job, Provider: request.Via, Model: request.Model,
			RequestDigest: job.Digest, References: request.referenceSummaries(), State: "ready",
			request: request, Guidance: request.route.supplierWarning(),
		}
		state, err := r.productionAvailability(item.Scene, selected, request, integrity, opts)
		if err != nil {
			return Order{}, err
		}
		if state.RequestStatus != requestMatched && state.pending.Ref == "" {
			for _, blocker := range request.blockers {
				if errors.Is(blocker.err, ErrGenerationPermission) {
					return Order{}, blocker.err
				}
			}
		}
		switch {
		case state.RequestStatus == requestMatched:
			part.State, part.Take = "reused", state.RequestTake
			part.Guidance = "Listen to the verified recording."
		case state.pending.Ref != "":
			part.State, part.Guidance = "pending", "Check the outstanding request "+state.pending.Ref+"."
		case state.damagedTake.Ref != "":
			if !replaceDamaged || state.paid.Ref == "" {
				return Order{}, sceneProblem(ErrOrderRequest, job.Job, state.damageReason())
			}
			part.replaces = state.paid.Ref
		}
		matches, err := committed.matches(part)
		if err != nil {
			return Order{}, err
		}
		if matches {
			matches, err = working.matches(part)
			if err != nil {
				return Order{}, err
			}
		}
		if !matches {
			order.State = "preview_only"
			order.Guidance = "Apply the intended recording inputs before preparing an order."
		}
		if !part.needsGrant() {
			part.permission = make([]string, len(part.References))
			order.Parts = append(order.Parts, part)
			continue
		}
		if err := r.observe(orderSpendDependency); err != nil {
			return Order{}, err
		}
		if r.reads[orderSpendDependency] == "blocked" {
			return Order{}, ErrUnreservedSpend
		}
		estimate, reserve, err := orderRequestPrice(job, part.replaces != "")
		if err != nil {
			return Order{}, err
		}
		part.EstimateMicros, part.ReserveMicros = &estimate, &reserve
		if rateAvailable != nil {
			key := [2]string{part.Provider, part.Model}
			available, found := rates[key]
			if !found {
				available = rateAvailable(part.Provider, part.Model)
				rates[key] = available
			}
			if !available {
				part.EstimateMicros, part.ReserveMicros = nil, nil
				part.Guidance = strings.TrimSpace(part.Guidance + " No historical rate is available.")
			}
		}
		if matches {
			if err := part.freezePermissions(r.base.tx); err != nil {
				return Order{}, err
			}
		}
		switch {
		case part.EstimateMicros == nil:
			order.UnpricedParts++
		case !addProductionAmount(&order.EstimateMicros, *part.EstimateMicros) ||
			!addProductionAmount(&order.ReserveMicros, *part.ReserveMicros):
			return Order{}, sceneProblem(ErrScriptForecastRange, part.Scene, "reduce the number or duration of parts to bring the order total into range")
		}
		order.Parts = append(order.Parts, part)
	}
	if order.State == "prepared" {
		order.ID = orderPrefix + rand.Text()
		for i := range order.Parts {
			order.Parts[i].ID = "part:p_" + rand.Text()
		}
		r.orders = append(r.orders, order)
	}
	return order, nil
}

func orderRequestPrice(job ProductionJob, replacing bool) (int64, int64, error) {
	if job.Action == "blocked" && (!replacing || !job.damaged || len(job.Request.blockers) != 0) {
		return 0, 0, sceneProblem(ErrOrderRequest, job.Job, job.Reason)
	}
	estimate, reserve, valid := productionRequestPrice(job.Request)
	if !valid {
		// All compiled routes have built-in estimates. A missing amount here
		// means it exceeded the integer range before any rate override.
		return 0, 0, sceneProblem(ErrScriptForecastRange, job.Job, "shorten the request to bring its estimate and suggested reserve into range")
	}
	return estimate, reserve, nil
}

func (part *OrderPart) freezePermissions(tx *catalogTx) error {
	part.permission = make([]string, 0, len(part.References))
	for _, ref := range part.References {
		active, revision, err := tx.activeGenerationPermission(ref.Voice)
		if err != nil {
			return err
		}
		if active == nil || active.Digest != ref.Digest || revision == "" {
			return newOrderPermissionError(ref.Voice)
		}
		part.permission = append(part.permission, revision)
	}
	return nil
}

func newOrderPermissionError(voice string) error {
	return sceneProblem(ErrOrderPermission, VoicePrefix+voice, "prepare a new order using the current generation permission")
}

func (order Order) checkPermissions(tx *catalogTx) error {
	for _, part := range order.Parts {
		if part.State == "reused" || part.State == "pending" && part.attemptRef == "" {
			continue
		}
		if err := part.checkPermissions(tx); err != nil {
			return err
		}
	}
	return nil
}

func (part OrderPart) checkPermissions(tx *catalogTx) error {
	for i, ref := range part.References {
		active, revision, err := tx.activeGenerationPermission(ref.Voice)
		if err != nil {
			return err
		}
		if active == nil || active.Digest != ref.Digest || i >= len(part.permission) || part.permission[i] != revision {
			return newOrderPermissionError(ref.Voice)
		}
	}
	return nil
}

type orderRequestCache struct {
	view            *Inspection
	opts            CompileOptions
	scenes          map[string][]CompiledRequest
	generationEdits map[string]stagedGenerationEdit
}

func (cache *orderRequestCache) matches(part OrderPart) (bool, error) {
	id := strings.TrimPrefix(part.Scene, ScenePrefix)
	if part.request.audition != nil {
		if part.request.route.Adapter == seedLineTest {
			if _, staged := cache.generationEdits[part.request.audition.Voice]; staged {
				return false, nil
			}
		}
		request, err := cache.view.currentQuoteRequest(id, part.request, cache.opts)
		if err != nil && !isQuoteInputBlocker(err) {
			return false, err
		}
		return err == nil && request.Job == part.Job && request.RequestDigest == part.RequestDigest &&
			slices.Equal(request.referenceSummaries(), part.References), nil
	}
	if cache.scenes == nil {
		cache.scenes = make(map[string][]CompiledRequest)
	}
	requests, found := cache.scenes[id]
	if !found {
		var err error
		if cache.view.edits == nil {
			requests, err = cache.view.CompileScene(id, cache.opts)
		} else {
			requests, err = cache.workingRequests(id)
		}
		if err != nil && !isQuoteInputBlocker(err) {
			return false, err
		}
		cache.scenes[id] = requests
	}
	return slices.ContainsFunc(requests, func(current CompiledRequest) bool {
		return len(current.blockers) == 0 && current.Job == part.Job &&
			current.RequestDigest == part.RequestDigest && slices.Equal(current.referenceSummaries(), part.References)
	}), nil
}

func (cache *orderRequestCache) workingRequests(id string) ([]CompiledRequest, error) {
	scene, err := cache.view.Scene(id)
	if err != nil || scene.Retired || scene.Draft {
		return nil, err
	}
	strategy, err := cache.view.compileStrategy()
	if err != nil {
		return nil, err
	}
	readings, err := cache.view.pronunciations()
	if err != nil {
		return nil, err
	}
	return cache.view.sceneRequests(scene.Scene, strategy, compileReadings(readings), cache.opts, cache.generationEdits)
}

func (r *ChangeRun) Order(id string, base bool) (Order, error) {
	order, err := r.readOrder(id, base)
	if err == nil {
		r.reads[id] = fingerprint(order)
	}
	return order, err
}

func (r *ChangeRun) readOrder(id string, base bool) (Order, error) {
	if !base {
		for _, order := range r.orders {
			if order.ID == id {
				return order, nil
			}
		}
	}
	order, err := r.base.tx.readOrder(id)
	if err != nil {
		return Order{}, err
	}
	if err := order.inspect(r.base.tx, r.startedAt.UnixMilli()); err != nil {
		return Order{}, err
	}
	return order, nil
}

func (r *ChangeRun) Orders(base bool, visit func(Order) error) error {
	return r.visitOrders(base, true, visit)
}

func (r *ChangeRun) visitOrders(base, observe bool, visit func(Order) error) error {
	if observe {
		if err := r.observe(orderCollection); err != nil {
			return err
		}
	}
	ids, err := r.base.tx.orderIDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		order, err := r.readOrder(id, base)
		if err != nil {
			return err
		}
		if observe {
			r.reads[order.ID] = fingerprint(order)
		}
		if err := visit(order); err != nil {
			return err
		}
	}
	if !base {
		for _, order := range r.orders {
			if observe {
				r.reads[order.ID] = fingerprint(order)
			}
			if err := visit(order); err != nil {
				return err
			}
		}
	}
	return nil
}

func (order *Order) inspect(tx *catalogTx, now int64) error {
	permission := order.checkPermissions(tx)
	switch {
	case permission != nil && !errors.Is(permission, ErrOrderPermission):
		return permission
	case permission != nil:
		order.State, order.Guidance = "permission_withdrawn", permission.Error()
	case now >= order.ExpiresAt:
		order.State = "expired"
	}
	holds := make(map[string]int64)
	if order.State == "prepared" {
		grant, err := tx.currentOrderGrant(*order)
		if err != nil {
			return err
		}
		if grant != nil && now < grant.ExpiresAt {
			order.Grant = grant
			// Before submission the part summary previews the grant's holds.
			// Once sending starts, the part summary reports actual holds and
			// the grant still reports the corresponding allocations.
			if !slices.ContainsFunc(order.Parts, OrderPart.HasSubmission) {
				for _, allocation := range grant.Parts {
					holds[allocation.ID] = allocation.HoldMicros
				}
			}
		}
	}
	for i := range order.Parts {
		part := &order.Parts[i]
		if part.attemptRef != "" {
			attempt, err := tx.spendAttempt(part.attemptRef)
			if err != nil {
				return err
			}
			if err := tx.applyOrderAttempt(part, attempt, now); err != nil {
				return err
			}
		} else if hold, ok := holds[part.ID]; ok {
			part.HoldMicros = &hold
		}
	}
	return nil
}

func orderNotFound(id string) error {
	return sceneProblem(ErrOrderMissing, id, "use an ID from project.orders in this project")
}
