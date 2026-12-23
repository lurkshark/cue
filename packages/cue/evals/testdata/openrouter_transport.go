package main

import (
	"errors"
	"net/http"
	"os"
)

func init() {
	http.DefaultTransport = offlineOpenRouterTransport{}
}

// This transport records exchanges as HTTP messages and never opens a connection.
type offlineOpenRouterTransport struct{}

func (offlineOpenRouterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	capture, err := os.OpenFile(os.Getenv("CUE_EVAL_OPENROUTER_CAPTURE"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(req.WriteProxy(capture), capture.Close()); err != nil {
		return nil, err
	}
	relay, err := os.Open(os.Getenv("CUE_EVAL_OPENROUTER_RELAY"))
	if err != nil {
		return nil, err
	}
	header := make(http.Header)
	header.Set("Content-Type", "audio/mpeg")
	header.Set("X-Generation-Id", "fixture-binary-generation")
	return &http.Response{
		StatusCode: http.StatusOK, Header: header, Body: relay, ContentLength: -1,
	}, nil
}
