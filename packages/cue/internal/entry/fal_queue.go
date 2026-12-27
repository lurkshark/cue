package entry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/cliargs"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

const (
	pollUsage       = "cue [--project DIR] poll JOB"
	falQueueOrigin  = "https://queue.fal.run/"
	falRequestsPath = "bytedance/seed-audio-1.5/requests/"
	falJSONLimit    = 1 << 20
)

var falMediaLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func submitFal(p *project.Project, override string, sub project.ProviderSubmission, key string, transport http.RoundTripper) (any, *commandError) {
	ctx, cancel := context.WithTimeout(context.Background(), speechDeadline)
	defer cancel()
	client := falQueueClient{transport, key, sub.Ref}
	fields, status, diagnostic := client.queueJSON(ctx, http.MethodPost, sub.Endpoint, sub.Body)
	if diagnostic == nil {
		id := falStringField(fields, "request_id")
		if !project.ValidFalRequestID(id) || strings.Contains(id, key) {
			diagnostic = client.failure("INVALID_RESPONSE", "fal did not return a valid request ID.")
		} else {
			sub.RequestID = id
			return recordFalAcknowledgment(p, override, sub, client)
		}
	}
	diagnostic.Hint = "Inspect the retained attempt with cue show " + sub.Ref + " and reconcile the hold with the provider."
	rejected := status != nil && *status >= 400 && *status < 600
	return submissionFailure(p, override, diagnostic, status, nil, rejected)
}

func recordFalAcknowledgment(p *project.Project, override string, sub project.ProviderSubmission, client falQueueClient) (any, *commandError) {
	if err := p.KeepFalAcknowledgment(sub); err != nil {
		diagnostic := client.failure("QUEUE_STORE_FAILED", "Cue could not save the fal queue acknowledgment locally.")
		diagnostic.Hint = "Check the project storage and reconcile the retained hold with fal using the reported request ID."
		return falJobFailure(sub.Identity, sub.SpendAttempt, diagnostic, scopedArgs(override, "show", sub.Ref)), diagnostic
	}
	identity, attempt, err := p.RecoverProviderDelivery(sub.Ref)
	if err == nil {
		return providerSubmissionResult(override, identity, attempt), nil
	}
	diagnostic := client.failure("QUEUE_STORE_FAILED", "Cue saved the fal request ID locally but could not record it in the catalog.")
	diagnostic.Hint = "Run cue recover " + sub.Ref + " when the catalog is available."
	return falJobFailure(sub.Identity, sub.SpendAttempt, diagnostic, scopedArgs(override, "recover", sub.Ref)), diagnostic
}

func pollCommand(override string, args []string, getenv func(string) string, transport http.RoundTripper) (any, *commandError) {
	if len(args) != 1 || !strings.HasPrefix(args[0], project.JobPrefix) {
		return nil, &commandError{Code: "USAGE", Message: "Poll requires one provider job reference.", Hint: pollUsage}
	}
	p, diagnostic := resolveProject(override)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer p.Close()
	sub, err := p.PrepareFalPoll(args[0])
	if err != nil {
		return nil, projectCommandError(err)
	}
	if sub.Status == "ready" {
		return providerJobDetail(override, sub.Identity, sub.SpendAttempt, nil), nil
	}
	if sub.Status == "failed" {
		return terminalFalPoll(override, sub.Identity, sub.SpendAttempt)
	}
	key, diagnostic := providerAccess("fal", getenv, transport)
	if diagnostic != nil {
		return nil, diagnostic
	}
	client := falQueueClient{transport, key, sub.Ref}
	ctx, cancel := context.WithTimeout(context.Background(), speechDeadline)
	defer cancel()
	path := falRequestsPath + sub.RequestID
	fields, _, diagnostic := client.queueJSON(ctx, http.MethodGet, path+"/status", nil)
	if diagnostic != nil {
		return nil, diagnostic
	}
	if falStringField(fields, "request_id") != sub.RequestID {
		return nil, client.failure("INVALID_STATUS", "The fal status response did not identify the retained request.")
	}
	switch falStringField(fields, "status") {
	case "IN_QUEUE", "IN_PROGRESS":
		return providerSubmissionResult(override, sub.Identity, sub.SpendAttempt), nil
	case "COMPLETED":
		return finishFalPoll(ctx, p, override, sub, client, path)
	default:
		return nil, client.failure("INVALID_STATUS", "fal returned an unrecognized queue state.")
	}
}

func finishFalPoll(ctx context.Context, p *project.Project, override string, sub project.ProviderSubmission, client falQueueClient, path string) (any, *commandError) {
	destination, status, diagnostic := client.resultURL(ctx, path, sub.RequestID)
	if diagnostic != nil {
		return failFalPoll(p, override, sub, status, diagnostic)
	}
	// The signed media URL is sufficient for download. Queue credentials stay on the queue origin.
	resp, diagnostic := client.request(ctx, http.MethodGet, destination, "", nil)
	if diagnostic != nil {
		return nil, diagnostic
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Range") != "" {
		return nil, client.failure("INVALID_AUDIO", "fal did not return the complete MP3 in one response.")
	}
	data, diagnostic := readProviderMP3(ctx, resp, "fal", client.failure)
	if diagnostic != nil {
		return nil, diagnostic
	}
	identity, attempt, err := p.AcceptProviderDelivery(sub, data, nil)
	switch {
	case errors.Is(err, project.ErrSubmissionAudio):
		return nil, client.failure("INVALID_AUDIO", "fal did not deliver a complete, nonsilent MP3.")
	case err != nil:
		return nil, client.failure("RECORDING_STORE_FAILED", "Cue could not retain the verified fal recording.")
	default:
		return providerJobDetail(override, identity, attempt, nil), nil
	}
}

func failFalPoll(p *project.Project, override string, sub project.ProviderSubmission, status *int, diagnostic *commandError) (any, *commandError) {
	if status == nil {
		return nil, diagnostic
	}
	identity, attempt, err := p.RecordFalResultFailure(sub, diagnostic.Code, *status)
	if err != nil {
		storeError := projectCommandError(err)
		storeError.Subject = sub.Ref
		return nil, storeError
	}
	switch attempt.Status {
	case "ready":
		return providerJobDetail(override, identity, attempt, nil), nil
	case "failed":
		return terminalFalPoll(override, identity, attempt)
	default:
		return falJobFailure(identity, attempt, diagnostic, scopedArgs(override, "poll", attempt.Ref)), diagnostic
	}
}

func terminalFalPoll(override string, identity project.Identity, attempt project.SpendAttempt) (any, *commandError) {
	diagnostic := &commandError{Code: attempt.FailureCode, Subject: attempt.Ref,
		Message: fmt.Sprintf("The completed fal request returned HTTP %d from its result endpoint.", *attempt.HTTPStatus),
		Hint:    "Inspect the failed attempt with cue show " + attempt.Ref + "."}
	next := scopedArgs(override, "show", attempt.Ref)
	if attempt.ChargeMicros == nil {
		diagnostic.Hint = "Confirm the charge with fal, then record it with cue charge " + attempt.Ref + "."
		next = cliargs.BillingNextArgs(override, attempt)
	}
	return falJobFailure(identity, attempt, diagnostic, next), diagnostic
}

func falJobFailure(identity project.Identity, attempt project.SpendAttempt, diagnostic *commandError, next []string) any {
	return struct {
		projectResult
		project.SpendAttempt
		Error *commandError `json:"error"`
	}{projectResult{identity, next}, attempt, diagnostic}
}

func (c falQueueClient) resultURL(ctx context.Context, path, requestID string) (string, *int, *commandError) {
	fields, status, diagnostic := c.queueJSON(ctx, http.MethodGet, path, nil)
	if diagnostic != nil {
		return "", status, diagnostic
	}
	if _, present := fields["request_id"]; present && falStringField(fields, "request_id") != requestID {
		return "", status, c.failure("INVALID_RESPONSE", "The fal result identifies a different request.")
	}
	if _, present := fields["status"]; present && falStringField(fields, "status") != "COMPLETED" {
		return "", status, c.failure("INVALID_STATUS", "The fal result disagrees with the completed queue state.")
	}
	audio, err := decodeFalObject(fields["audio"])
	if err != nil {
		return "", status, c.failure("INVALID_RESPONSE", "The fal result needs an audio object with a media URL.")
	}
	destination := falStringField(audio, "url")
	if !validFalMediaURL(destination) {
		return "", status, c.failure("INVALID_MEDIA_URL", "The fal result needs an HTTPS audio URL on fal.media or one of its subdomains, without credentials or a port.")
	}
	return destination, status, nil
}

func validFalMediaURL(destination string) bool {
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() {
		return false
	}
	host := strings.ToLower(u.Host)
	if len(host) > 253 || (host != "fal.media" && !strings.HasSuffix(host, ".fal.media")) {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !falMediaLabel.MatchString(label) {
			return false
		}
	}
	return true
}

type falQueueClient struct {
	transport http.RoundTripper
	key       string
	ref       string
}

func (c falQueueClient) failure(code, message string) *commandError {
	return &commandError{Code: "FAL_" + code, Message: message, Subject: c.ref,
		Hint: "Inspect the retained job with cue show " + c.ref + " and retry cue poll " + c.ref + " when the provider response is available."}
}

func (c falQueueClient) queueJSON(ctx context.Context, method, path string, body []byte) (map[string]json.RawMessage, *int, *commandError) {
	resp, diagnostic := c.request(ctx, method, falQueueOrigin+path, "Key "+c.key, body)
	var status *int
	if resp != nil {
		status = &resp.StatusCode
	}
	if diagnostic != nil {
		return nil, status, diagnostic
	}
	defer resp.Body.Close()
	if resp.ContentLength > falJSONLimit {
		return nil, status, c.failure("RESPONSE_TOO_LARGE", "The fal queue response exceeds 1 MiB.")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, falJSONLimit+1))
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return nil, status, c.failure("TIMEOUT", "Reading the fal queue response timed out.")
	case len(data) > falJSONLimit:
		return nil, status, c.failure("RESPONSE_TOO_LARGE", "The fal queue response exceeds 1 MiB.")
	case err != nil || resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength:
		return nil, status, c.failure("INTERRUPTED", "Cue could not read the complete fal queue response.")
	}
	fields, err := decodeFalObject(data)
	if err != nil {
		return nil, status, c.failure("INVALID_RESPONSE", "fal did not return an unambiguous JSON object.")
	}
	return fields, status, nil
}

func (c falQueueClient) request(ctx context.Context, method, destination, auth string, body []byte) (*http.Response, *commandError) {
	var input io.Reader
	if body != nil {
		input = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, destination, input)
	if err != nil {
		return nil, c.failure("UNAVAILABLE", "Cue could not prepare the fal request.")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	// A direct round trip never follows a redirect.
	resp, err := c.transport.RoundTrip(req)
	var diagnostic *commandError
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		diagnostic = c.failure("TIMEOUT", "The fal request timed out.")
	case err != nil || resp == nil:
		diagnostic = c.failure("UNAVAILABLE", "Cue could not complete the fal request.")
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		diagnostic = c.failure("REDIRECT", "The fal response redirected the request.")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		diagnostic = c.failure("RESPONSE_FAILED", fmt.Sprintf("The fal request returned HTTP %d.", resp.StatusCode))
	case resp.Body == nil:
		diagnostic = c.failure("INVALID_RESPONSE", "The fal response body is missing.")
	}
	if diagnostic != nil && resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	return resp, diagnostic
}

func decodeFalObject(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, errors.New("expected a JSON object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, errors.New("invalid or repeated JSON field")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[name] = value
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, errors.New("expected the end of the JSON object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON object")
	}
	return fields, nil
}

func falStringField(fields map[string]json.RawMessage, name string) string {
	var value string
	if json.Unmarshal(fields[name], &value) != nil {
		return ""
	}
	return value
}
