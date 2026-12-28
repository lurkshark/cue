package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	falQueueOrigin  = "https://queue.fal.run/"
	falRequestsPath = "bytedance/seed-audio-1.5/requests/"
)

var (
	falRequestID  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	falMediaLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

func ValidFalRequestID(id string) bool {
	return falRequestID.MatchString(id)
}

func (c *Client) EnqueueFal(ctx context.Context, path string, body []byte) (string, *Failure) {
	if failure := c.falAccess(); failure != nil {
		return "", failure
	}
	relative, err := url.Parse(path)
	if err != nil || relative.IsAbs() || relative.Host != "" || relative.Path == "" ||
		strings.HasPrefix(path, "/") || relative.ForceQuery || relative.RawQuery != "" || strings.Contains(path, "#") {
		return "", falFailure(nil, "UNAVAILABLE", "Cue could not prepare the fal request.")
	}
	ctx, cancel := context.WithTimeout(ctx, speechDeadline)
	defer cancel()
	fields, response, failure := c.queueJSON(ctx, http.MethodPost, path, body, "")
	if failure != nil {
		return "", failure
	}
	id := jsonString(fields["request_id"])
	if !ValidFalRequestID(id) || strings.Contains(id, c.key) {
		return "", falFailure(response, "INVALID_RESPONSE", "fal did not return a valid request ID.")
	}
	return id, nil
}

func (c *Client) PollFal(ctx context.Context, requestID string) ([]byte, bool, *Failure) {
	if failure := c.falAccess(); failure != nil {
		return nil, false, failure
	}
	if !ValidFalRequestID(requestID) || strings.Contains(requestID, c.key) {
		return nil, false, falFailure(nil, "INVALID_STATUS", "The fal request ID is invalid.")
	}
	ctx, cancel := context.WithTimeout(ctx, speechDeadline)
	defer cancel()
	path := falRequestsPath + requestID
	fields, response, failure := c.queueJSON(ctx, http.MethodGet, path+"/status", nil, "")
	if failure != nil {
		return nil, false, failure
	}
	if jsonString(fields["request_id"]) != requestID {
		return nil, false, falFailure(response, "INVALID_STATUS", "The fal status response did not identify the retained request.")
	}
	switch jsonString(fields["status"]) {
	case "IN_QUEUE", "IN_PROGRESS":
		return nil, true, nil
	case "COMPLETED":
		destination, failure := c.falResultURL(ctx, path, requestID)
		if failure != nil {
			return nil, false, failure
		}
		data, failure := c.downloadFalMedia(ctx, destination)
		return data, false, failure
	default:
		return nil, false, falFailure(response, "INVALID_STATUS", "fal returned an unrecognized queue state.")
	}
}

func (c *Client) falResultURL(ctx context.Context, path, requestID string) (string, *Failure) {
	fields, response, failure := c.queueJSON(ctx, http.MethodGet, path, nil, "audio")
	if failure == nil {
		var destination string
		destination, failure = c.readFalResult(fields, response, requestID)
		if failure == nil {
			return destination, nil
		}
	}
	failure.JobCompleted = response != nil
	return "", failure
}

func (c *Client) readFalResult(fields map[string]json.RawMessage, resp *http.Response, requestID string) (string, *Failure) {
	if id, present := fields["request_id"]; present && jsonString(id) != requestID {
		return "", falFailure(resp, "INVALID_RESPONSE", "The fal result identifies a different request.")
	}
	if state, present := fields["status"]; present && jsonString(state) != "COMPLETED" {
		return "", falFailure(resp, "INVALID_STATUS", "The fal result disagrees with the completed queue state.")
	}
	audio, ok := decodeJSONObject(fields["audio"], "")
	if !ok {
		return "", falFailure(resp, "INVALID_RESPONSE", "The fal result needs an audio object with a media URL.")
	}
	destination := jsonString(audio["url"])
	if !validFalMediaURL(destination, c.key) {
		return "", falFailure(resp, "INVALID_MEDIA_URL", "The fal result needs an HTTPS audio URL on fal.media or one of its subdomains, without credentials or a port.")
	}
	return destination, nil
}

func validFalMediaURL(destination, key string) bool {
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
	query, err := url.QueryUnescape(u.RawQuery)
	return err == nil && !strings.Contains(u.Path, key) && !strings.Contains(query, key) &&
		!strings.Contains(strings.TrimSuffix(host, "fal.media"), strings.ToLower(key))
}

func (c *Client) downloadFalMedia(ctx context.Context, destination string) ([]byte, *Failure) {
	// The media URL is sufficient for download. Queue credentials stay on the API.
	resp, failure := c.falRequest(ctx, http.MethodGet, destination, "", nil)
	if failure != nil {
		return nil, failure
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Range") != "" {
		return nil, falFailure(resp, "INVALID_AUDIO", "fal did not return the complete MP3 in one response.")
	}
	return readProviderMP3(ctx, resp, fal, "FAL_")
}

func (c *Client) falAccess() *Failure {
	if !c.hasKeyFor(fal) {
		return falFailure(nil, "AUTH_REQUIRED", "fal requires a valid API key.")
	}
	if c.transport == nil {
		return falFailure(nil, "UNAVAILABLE", "fal needs an HTTP transport.")
	}
	return nil
}

func falFailure(resp *http.Response, code, message string) *Failure {
	return responseFailure(resp, "FAL_"+code, message)
}

func (c *Client) queueJSON(ctx context.Context, method, path string, body []byte, deferredField string) (map[string]json.RawMessage, *http.Response, *Failure) {
	resp, failure := c.falRequest(ctx, method, falQueueOrigin+path, "Key "+c.key, body)
	if failure != nil {
		return nil, resp, failure
	}
	defer resp.Body.Close()
	data, err := readBoundedBody(ctx, resp, jsonBodyLimit)
	switch {
	case timedOut(ctx, err):
		return nil, resp, falFailure(resp, "TIMEOUT", "Reading the fal queue response timed out.")
	case err == errBodyTooLarge:
		return nil, resp, falFailure(resp, "RESPONSE_TOO_LARGE", "The fal queue response exceeds 1 MiB.")
	case err != nil:
		return nil, resp, falFailure(resp, "INTERRUPTED", "Cue could not read the complete fal queue response.")
	}
	fields, ok := decodeJSONObject(data, deferredField)
	if !ok {
		return nil, resp, falFailure(resp, "INVALID_RESPONSE", "fal did not return an unambiguous JSON object.")
	}
	return fields, resp, nil
}

func (c *Client) falRequest(ctx context.Context, method, destination, auth string, body []byte) (*http.Response, *Failure) {
	req, err := jsonRequest(ctx, method, destination, body)
	if err != nil {
		return nil, falFailure(nil, "UNAVAILABLE", "Cue could not prepare the fal request.")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.roundTrip(req)
	var failure *Failure
	switch {
	case timedOut(ctx, err):
		failure = falFailure(resp, "TIMEOUT", "The fal request timed out.")
	case err != nil || resp == nil:
		failure = falFailure(resp, "UNAVAILABLE", "Cue could not complete the fal request.")
	case redirect(resp.StatusCode):
		failure = falFailure(resp, "REDIRECT", "The fal response redirected the request.")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		failure = falFailure(resp, "RESPONSE_FAILED", fmt.Sprintf("The fal request returned HTTP %d.", resp.StatusCode))
	case resp.Body == nil:
		failure = falFailure(resp, "INVALID_RESPONSE", "The fal response body is missing.")
	}
	if failure != nil && resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	return resp, failure
}
