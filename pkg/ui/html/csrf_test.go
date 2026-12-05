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

package html

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGenerateCSRFToken(t *testing.T) {
	tok1, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("generateCSRFToken failed: %v", err)
	}
	if len(tok1) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars (32 bytes)", len(tok1))
	}

	tok2, err := generateCSRFToken()
	if err != nil {
		t.Fatalf("second generateCSRFToken failed: %v", err)
	}
	if tok1 == tok2 {
		t.Fatal("expected two generated CSRF tokens to differ")
	}
}

func TestCSRFMiddleware(t *testing.T) {
	const validToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := CSRFMiddleware(validToken, okHandler)

	tests := []struct {
		name         string
		method       string
		headerToken  string
		formToken    string
		secFetchSite string
		wantStatus   int
	}{
		{
			name:       "GET allowed without token",
			method:     http.MethodGet,
			wantStatus: http.StatusOK,
		},
		{
			name:       "HEAD allowed without token",
			method:     http.MethodHead,
			wantStatus: http.StatusOK,
		},
		{
			name:       "OPTIONS allowed without token",
			method:     http.MethodOptions,
			wantStatus: http.StatusOK,
		},
		{
			name:         "GET allowed with cross-site navigation",
			method:       http.MethodGet,
			secFetchSite: "cross-site",
			wantStatus:   http.StatusOK,
		},
		{
			name:       "POST rejected without token",
			method:     http.MethodPost,
			wantStatus: http.StatusForbidden,
		},
		{
			name:        "POST rejected with wrong header token",
			method:      http.MethodPost,
			headerToken: "wrong-token",
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "POST accepted with valid header token",
			method:      http.MethodPost,
			headerToken: validToken,
			wantStatus:  http.StatusOK,
		},
		{
			name:       "POST accepted with valid csrf_token form field",
			method:     http.MethodPost,
			formToken:  validToken,
			wantStatus: http.StatusOK,
		},
		{
			name:       "POST rejected with wrong csrf_token form field",
			method:     http.MethodPost,
			formToken:  "wrong-token",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "DELETE rejected without token",
			method:     http.MethodDelete,
			wantStatus: http.StatusForbidden,
		},
		{
			name:        "DELETE rejected with wrong token",
			method:      http.MethodDelete,
			headerToken: "wrong-token",
			wantStatus:  http.StatusForbidden,
		},
		{
			name:        "DELETE accepted with valid header token",
			method:      http.MethodDelete,
			headerToken: validToken,
			wantStatus:  http.StatusOK,
		},
		{
			name:         "POST rejected when Sec-Fetch-Site is cross-site",
			method:       http.MethodPost,
			headerToken:  validToken,
			secFetchSite: "cross-site",
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "POST rejected when Sec-Fetch-Site is same-site",
			method:       http.MethodPost,
			headerToken:  validToken,
			secFetchSite: "same-site",
			wantStatus:   http.StatusForbidden,
		},
		{
			name:         "POST accepted when Sec-Fetch-Site is same-origin",
			method:       http.MethodPost,
			headerToken:  validToken,
			secFetchSite: "same-origin",
			wantStatus:   http.StatusOK,
		},
		{
			name:         "POST accepted when Sec-Fetch-Site is none",
			method:       http.MethodPost,
			headerToken:  validToken,
			secFetchSite: "none",
			wantStatus:   http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body *strings.Reader
			if tc.formToken != "" {
				vals := url.Values{csrfFormField: {tc.formToken}}
				body = strings.NewReader(vals.Encode())
			} else {
				body = strings.NewReader("")
			}

			req := httptest.NewRequest(tc.method, "/api/sessions", body)
			if tc.formToken != "" {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			if tc.headerToken != "" {
				req.Header.Set(csrfHeaderName, tc.headerToken)
			}
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d (body: %q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestCSRFMiddleware_PreservesBodyForParseForm(t *testing.T) {
	const token = "secret-token-123"

	t.Run("form-encoded with csrf_token field", func(t *testing.T) {
		var parsed struct {
			Query string `json:"q"`
		}
		h := CSRFMiddleware(token, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if err := ParseForm(req, &parsed); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))

		vals := url.Values{
			csrfFormField: {token},
			"q":           {"show pods"},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/1/send-message", strings.NewReader(vals.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %q)", rec.Code, rec.Body.String())
		}
		if parsed.Query != "show pods" {
			t.Errorf("Query = %q, want %q", parsed.Query, "show pods")
		}
	})

	t.Run("json with X-CSRF-Token header", func(t *testing.T) {
		var parsed struct {
			Choice *int `json:"choice"`
		}
		h := CSRFMiddleware(token, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if err := ParseForm(req, &parsed); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))

		req := httptest.NewRequest(http.MethodPost, "/api/sessions/1/choose-option", strings.NewReader(`{"choice":2}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(csrfHeaderName, token)

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %q)", rec.Code, rec.Body.String())
		}
		if parsed.Choice == nil || *parsed.Choice != 2 {
			t.Errorf("Choice = %v, want 2", parsed.Choice)
		}
	})
}

func TestHTMLUserInterface_HandlerCSRFAndIndex(t *testing.T) {
	const token = "deadbeefcafebabe0123456789abcdef"
	u := &HTMLUserInterface{
		csrfToken: token,
	}
	h := u.handler()

	t.Run("GET / embeds csrf token meta tag", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		body := rec.Body.String()
		wantMeta := fmt.Sprintf(`<meta name="csrf-token" content="%s">`, token)
		if !strings.Contains(body, wantMeta) {
			t.Errorf("index.html response missing %q", wantMeta)
		}
		if strings.Contains(body, csrfTokenPlaceholder) {
			t.Errorf("index.html response still contains placeholder %q", csrfTokenPlaceholder)
		}
	})

	t.Run("POST choose-option rejects missing token with 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/choose-option", strings.NewReader("choice=1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("POST choose-option rejects invalid choice with 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/choose-option", strings.NewReader("choice=not-a-number"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(csrfHeaderName, token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("POST choose-option rejects missing choice with 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/choose-option", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(csrfHeaderName, token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("POST send-message rejects missing query with 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/send-message", strings.NewReader(""))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(csrfHeaderName, token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})
}
