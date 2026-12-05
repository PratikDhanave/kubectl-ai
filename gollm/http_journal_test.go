// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gollm

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/journal"
)

type memoryRecorder struct {
	events []*journal.Event
}

func (r *memoryRecorder) Write(_ context.Context, event *journal.Event) error {
	r.events = append(r.events, event)
	return nil
}

func (r *memoryRecorder) Close() error {
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestJournalingRoundTripperRedactsAuthAndPreservesRequest(t *testing.T) {
	tests := []struct {
		name               string
		method             string
		rawURL             string
		makeBody           func() io.Reader
		wantBody           string
		wantNilGetBody     bool
		wantQueryPreserved string
		headers            map[string]string
	}{
		{
			name:   "POST with GetBody and all sensitive headers plus key query param",
			method: http.MethodPost,
			rawURL: "https://generativelanguage.googleapis.com/v1beta/models/gemini:generateContent?alt=sse&key=secret-query-key",
			makeBody: func() io.Reader {
				return strings.NewReader(`{"prompt":"hello world"}`)
			},
			wantBody:           `{"prompt":"hello world"}`,
			wantQueryPreserved: "alt=sse",
			headers: map[string]string{
				"Authorization":       "Bearer secret-bearer-token",
				"Proxy-Authorization": "Basic secret-proxy-creds",
				"X-Api-Key":           "secret-anthropic-key",
				"X-Goog-Api-Key":      "secret-google-key",
				"Api-Key":             "secret-azure-key",
				"Cookie":              "session=secret-cookie-val",
				"Content-Type":        "application/json",
				"X-Custom-Header":     "keep-this-value",
			},
		},
		{
			name:   "POST without GetBody preserves live body for downstream transport",
			method: http.MethodPost,
			rawURL: "https://api.example.com/v1/chat?Key=secret-mixedcase-key&mode=fast",
			makeBody: func() io.Reader {
				// Wrapping in io.NopCloser ensures http.NewRequest leaves req.GetBody == nil.
				return io.NopCloser(strings.NewReader(`{"stream":true}`))
			},
			wantBody:           `{"stream":true}`,
			wantNilGetBody:     true,
			wantQueryPreserved: "mode=fast",
			headers: map[string]string{
				"authorization":  "Bearer secret-noncanonical-auth",
				"X-API-KEY":      "secret-uppercase-key",
				"Content-Type":   "application/json",
				"X-Trace-Marker": "visible-marker",
			},
		},
		{
			name:               "GET with nil body and sensitive query param",
			method:             http.MethodGet,
			rawURL:             "https://api.example.com/v1/models?key=secret-get-key&page=2",
			makeBody:           func() io.Reader { return nil },
			wantBody:           "",
			wantQueryPreserved: "page=2",
			headers: map[string]string{
				"Authorization": "Bearer secret-get-token",
				"Accept":        "application/json",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &memoryRecorder{}
			ctx := journal.ContextWithRecorder(context.Background(), rec)

			var body io.Reader
			if tt.makeBody != nil {
				body = tt.makeBody()
			}
			req, err := http.NewRequestWithContext(ctx, tt.method, tt.rawURL, body)
			if err != nil {
				t.Fatalf("NewRequestWithContext() error = %v", err)
			}
			if tt.wantNilGetBody && req.GetBody != nil {
				t.Fatalf("expected req.GetBody to be nil for test case %q", tt.name)
			}
			for k, v := range tt.headers {
				// Assign directly to preserve non-canonical keys in test cases.
				req.Header[k] = []string{v}
			}

			var downstreamURL string
			var downstreamHeaders http.Header
			var downstreamBody string

			jrt := &journalingRoundTripper{
				next: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					downstreamURL = r.URL.String()
					downstreamHeaders = r.Header.Clone()
					if r.Body != nil {
						b, readErr := io.ReadAll(r.Body)
						if readErr != nil {
							t.Errorf("reading downstream body: %v", readErr)
						}
						downstreamBody = string(b)
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Status:     "200 OK",
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
					}, nil
				}),
			}

			resp, err := jrt.RoundTrip(req)
			if err != nil {
				t.Fatalf("RoundTrip() error = %v", err)
			}
			defer resp.Body.Close()

			// Downstream RoundTripper must receive the original unredacted request.
			if downstreamURL != tt.rawURL {
				t.Errorf("downstream URL = %q, want %q", downstreamURL, tt.rawURL)
			}
			if downstreamBody != tt.wantBody {
				t.Errorf("downstream body = %q, want %q", downstreamBody, tt.wantBody)
			}
			for k, wantVal := range tt.headers {
				if got := downstreamHeaders[k]; len(got) != 1 || got[0] != wantVal {
					t.Errorf("downstream header %q = %v, want [%q]", k, got, wantVal)
				}
			}

			// Original req headers and URL must not be mutated.
			if req.URL.String() != tt.rawURL {
				t.Errorf("original req.URL mutated: got %q, want %q", req.URL.String(), tt.rawURL)
			}
			for k, wantVal := range tt.headers {
				if got := req.Header[k]; len(got) != 1 || got[0] != wantVal {
					t.Errorf("original req.Header[%q] mutated: got %v, want [%q]", k, got, wantVal)
				}
			}

			// Verify journaled HTTP request event has secrets redacted and non-secrets preserved.
			var dumpedReq string
			for _, ev := range rec.events {
				if ev.Action == journal.ActionHTTPRequest {
					if s, ok := ev.GetString("request"); ok {
						dumpedReq = s
						break
					}
				}
			}
			if dumpedReq == "" {
				t.Fatalf("expected non-empty %q journal event", journal.ActionHTTPRequest)
			}

			// Sensitive header values must not appear; redacted marker must appear.
			for k, v := range tt.headers {
				if sensitiveHeaders[strings.ToLower(k)] {
					if strings.Contains(dumpedReq, v) {
						t.Errorf("journaled request leaked sensitive header %q value %q:\n%s", k, v, dumpedReq)
					}
					if !strings.Contains(dumpedReq, k+": "+redactedValue) {
						t.Errorf("journaled request missing redacted header %q:\n%s", k, dumpedReq)
					}
				} else {
					if !strings.Contains(dumpedReq, v) {
						t.Errorf("journaled request missing non-sensitive header %q value %q:\n%s", k, v, dumpedReq)
					}
				}
			}

			// Query param secrets must not appear, while non-sensitive query params remain.
			for _, secret := range []string{"secret-query-key", "secret-mixedcase-key", "secret-get-key"} {
				if strings.Contains(dumpedReq, secret) {
					t.Errorf("journaled request leaked query secret %q:\n%s", secret, dumpedReq)
				}
			}
			if !strings.Contains(dumpedReq, tt.wantQueryPreserved) {
				t.Errorf("journaled request missing non-sensitive query param %q:\n%s", tt.wantQueryPreserved, dumpedReq)
			}
			if !strings.Contains(dumpedReq, "%5BREDACTED%5D") {
				t.Errorf("journaled request missing redacted key query parameter:\n%s", dumpedReq)
			}
			if tt.wantBody != "" && !strings.Contains(dumpedReq, tt.wantBody) {
				t.Errorf("journaled request missing body %q:\n%s", tt.wantBody, dumpedReq)
			}
		})
	}
}
