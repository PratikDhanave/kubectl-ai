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
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
)

const (
	csrfHeaderName       = "X-CSRF-Token"
	csrfFormField        = "csrf_token"
	csrfTokenPlaceholder = "__CSRF_TOKEN__"
)

func generateCSRFToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating csrf token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// CSRFMiddleware protects mutating HTTP requests by validating Sec-Fetch-Site
// and requiring a matching CSRF token via the X-CSRF-Token header or csrf_token form field.
func CSRFMiddleware(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, req)
			return
		}

		if sfs := req.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
			http.Error(w, "cross-site request forbidden", http.StatusForbidden)
			return
		}

		provided := req.Header.Get(csrfHeaderName)
		if provided == "" {
			provided = req.PostFormValue(csrfFormField)
		}

		if token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			http.Error(w, "invalid or missing CSRF token", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, req)
	})
}
