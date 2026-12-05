// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gollm

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"

	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/journal"

	"k8s.io/klog/v2"
)

const redactedValue = "[REDACTED]"

var sensitiveHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"x-api-key":           true,
	"x-goog-api-key":      true,
	"api-key":             true,
	"cookie":              true,
}

func redactRequest(req *http.Request) {
	for k := range req.Header {
		if sensitiveHeaders[strings.ToLower(k)] {
			req.Header[k] = []string{redactedValue}
		}
	}

	if req.URL != nil {
		if req.URL.User != nil {
			req.URL.User = nil
			if req.Header == nil {
				req.Header = make(http.Header)
			}
			req.Header.Set("Authorization", redactedValue)
		}

		if req.URL.RawQuery != "" {
			q := req.URL.Query()
			redacted := false
			for k := range q {
				if strings.EqualFold(k, "key") {
					q.Set(k, redactedValue)
					redacted = true
				}
			}
			if redacted {
				req.URL.RawQuery = q.Encode()
			}
		}
	}
}

// dumpRedactedRequest returns a wire-format dump of req with sensitive headers
// and query parameters redacted. When req.Body had to be drained (because
// req.GetBody was unavailable), it returns a fresh ReadCloser in liveBody for
// the downstream RoundTripper.
func dumpRedactedRequest(req *http.Request) ([]byte, io.ReadCloser, error) {
	cloned := req.Clone(req.Context())
	redactRequest(cloned)

	var liveBody io.ReadCloser
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody != nil {
			if bodyCopy, err := req.GetBody(); err == nil {
				cloned.Body = bodyCopy
				reqBytes, err := httputil.DumpRequestOut(cloned, true)
				return reqBytes, nil, err
			}
		}

		bodyBytes, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, nil, err
		}
		_ = req.Body.Close()
		liveBody = io.NopCloser(bytes.NewReader(bodyBytes))
		cloned.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	reqBytes, err := httputil.DumpRequestOut(cloned, true)
	return reqBytes, liveBody, err
}

// journalingRoundTripper wraps an existing http.RoundTripper to record requests and responses.
type journalingRoundTripper struct {
	next http.RoundTripper // The actual transport that does the network call
}

// RoundTrip satisfies the http.RoundTripper interface. It intercepts an HTTP request,
// logs it, passes it to the next handler, and then logs the response.
// It includes special handling to correctly parse and summarize streaming responses.
func (jrt *journalingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	recorder := journal.RecorderFromContext(req.Context())

	// Log the outgoing request with sensitive headers and query parameters redacted.
	reqBytes, liveBody, err := dumpRedactedRequest(req)
	if err == nil {
		err = recorder.Write(req.Context(), &journal.Event{
			Action:  journal.ActionHTTPRequest,
			Payload: map[string]any{"request": string(reqBytes)},
		})
		if err != nil {
			klog.Errorf("Error writing outgoing request to journal: %v", err)
		}
	}

	outReq := req
	if liveBody != nil {
		outReq = req.WithContext(req.Context())
		outReq.Body = liveBody
	}

	// Pass the request to the next RoundTripper to make the actual network call.
	resp, err := jrt.next.RoundTrip(outReq)
	if err != nil {
		writeErr := recorder.Write(req.Context(), &journal.Event{
			Action:  journal.ActionHTTPError,
			Payload: map[string]any{"error": "http transport failed", "detail": err.Error()},
		})
		if writeErr != nil {
			klog.Errorf("Error writing RoundTripper error to journal: %v", writeErr)
		}
		klog.Errorf("RoundTripper error: %v", err)
		return nil, err
	}

	// Read the entire response body so we can log it and then pass it along.
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		// handle error
		klog.Errorf("Error reading response body (for logging): %v", err)
		return nil, err
	}
	resp.Body.Close() // Close the original body

	// Default payload is the raw body, for non-streaming responses.
	logPayload := map[string]any{
		"status":  resp.Status,
		"headers": resp.Header,
		"body":    string(bodyBytes),
	}

	// Write the final event to the journal.
	err = recorder.Write(req.Context(), &journal.Event{
		Action:  journal.ActionHTTPResponse,
		Payload: logPayload,
	})
	if err != nil {
		// Log the error and continue
		klog.Errorf("Error writing to journal: %v", err)
	}

	// IMPORTANT: Return the original, untouched body to the client.
	resp.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
	return resp, nil
}

// withJournaling is a decorator function that wraps an http.Client's transport
// with the journalingRoundTripper, but only if a recorder is found in the context.
func withJournaling(client *http.Client) *http.Client {
	// wrap the transport
	client.Transport = &journalingRoundTripper{
		next: client.Transport,
	}

	return client
}
