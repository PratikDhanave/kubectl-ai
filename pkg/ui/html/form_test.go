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
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestParseForm_FormEncoded(t *testing.T) {
	type sampleForm struct {
		Query    string  `json:"q"`
		Choice   int     `json:"choice,omitempty"`
		OptInt   *int    `json:"opt_int"`
		Missing  *int    `json:"missing"`
		Enabled  bool    `json:"enabled"`
		Count    uint    `json:"count"`
		Ratio    float64 `json:"ratio"`
		Untagged string
		Ignored  string `json:"-"`
		private  string
	}

	values := url.Values{
		"q":        {"get pods"},
		"choice":   {"2"},
		"opt_int":  {"42"},
		"enabled":  {"true"},
		"count":    {"7"},
		"ratio":    {"3.5"},
		"Untagged": {"fallback"},
		"Ignored":  {"should-not-set"},
		"private":  {"should-not-set"},
	}

	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var got sampleForm
	if err := ParseForm(req, &got); err != nil {
		t.Fatalf("ParseForm returned unexpected error: %v", err)
	}

	if got.Query != "get pods" {
		t.Errorf("Query = %q, want %q", got.Query, "get pods")
	}
	if got.Choice != 2 {
		t.Errorf("Choice = %d, want 2", got.Choice)
	}
	if got.OptInt == nil || *got.OptInt != 42 {
		t.Errorf("OptInt = %v, want 42", got.OptInt)
	}
	if got.Missing != nil {
		t.Errorf("Missing = %v, want nil", got.Missing)
	}
	if !got.Enabled {
		t.Errorf("Enabled = false, want true")
	}
	if got.Count != 7 {
		t.Errorf("Count = %d, want 7", got.Count)
	}
	if got.Ratio != 3.5 {
		t.Errorf("Ratio = %v, want 3.5", got.Ratio)
	}
	if got.Untagged != "fallback" {
		t.Errorf("Untagged = %q, want %q", got.Untagged, "fallback")
	}
	if got.Ignored != "" {
		t.Errorf("Ignored = %q, want empty", got.Ignored)
	}
	if got.private != "" {
		t.Errorf("private = %q, want empty", got.private)
	}
}

func TestParseForm_JSON(t *testing.T) {
	type jsonForm struct {
		Query  string `json:"q"`
		Choice *int   `json:"choice"`
	}

	tests := []struct {
		name        string
		contentType string
		body        string
		wantQuery   string
		wantChoice  int
		wantErr     bool
	}{
		{
			name:        "valid application/json",
			contentType: "application/json",
			body:        `{"q":"list nodes","choice":3}`,
			wantQuery:   "list nodes",
			wantChoice:  3,
		},
		{
			name:        "valid application/json with charset",
			contentType: "application/json; charset=utf-8",
			body:        `{"q":"describe pod","choice":1}`,
			wantQuery:   "describe pod",
			wantChoice:  1,
		},
		{
			name:        "invalid json syntax",
			contentType: "application/json",
			body:        `{"q":`,
			wantErr:     true,
		},
		{
			name:        "wrong field type in json",
			contentType: "application/json",
			body:        `{"choice":"not-an-int"}`,
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)

			var got jsonForm
			err := ParseForm(req, &got)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Query != tc.wantQuery {
				t.Errorf("Query = %q, want %q", got.Query, tc.wantQuery)
			}
			if got.Choice == nil || *got.Choice != tc.wantChoice {
				t.Errorf("Choice = %v, want %d", got.Choice, tc.wantChoice)
			}
		})
	}
}

func TestParseForm_InvalidValues(t *testing.T) {
	type typedForm struct {
		Choice  int     `json:"choice"`
		Small   int8    `json:"small"`
		Enabled bool    `json:"enabled"`
		Count   uint    `json:"count"`
		Ratio   float64 `json:"ratio"`
		OptInt  *int    `json:"opt_int"`
	}

	tests := []struct {
		name string
		body string
	}{
		{name: "non-numeric int", body: "choice=abc"},
		{name: "empty int", body: "choice="},
		{name: "int8 overflow", body: "small=999"},
		{name: "invalid bool", body: "enabled=maybe"},
		{name: "negative uint", body: "count=-1"},
		{name: "invalid float", body: "ratio=not-a-float"},
		{name: "invalid pointer int", body: "opt_int=xyz"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			var got typedForm
			if err := ParseForm(req, &got); err == nil {
				t.Fatalf("expected error for %q, got nil (parsed %+v)", tc.body, got)
			}
		})
	}
}

func TestParseForm_Errors(t *testing.T) {
	t.Run("nil dst", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("q=hi"))
		if err := ParseForm(req, nil); err == nil {
			t.Fatal("expected error for nil dst")
		}
	})

	t.Run("non-pointer dst", func(t *testing.T) {
		var dst struct {
			Q string `json:"q"`
		}
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("q=hi"))
		if err := ParseForm(req, dst); err == nil {
			t.Fatal("expected error for non-pointer dst")
		}
	})

	t.Run("pointer to non-struct", func(t *testing.T) {
		s := ""
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("q=hi"))
		if err := ParseForm(req, &s); err == nil {
			t.Fatal("expected error for pointer to non-struct")
		}
	})

	t.Run("unsupported field type", func(t *testing.T) {
		var dst struct {
			Tags []string `json:"tags"`
		}
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("tags=a"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := ParseForm(req, &dst); err == nil {
			t.Fatal("expected error for unsupported field type")
		}
	})

	t.Run("malformed content-type", func(t *testing.T) {
		var dst struct {
			Q string `json:"q"`
		}
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("q=hi"))
		req.Header.Set("Content-Type", "application/json; invalid==")
		if err := ParseForm(req, &dst); err == nil {
			t.Fatal("expected error for malformed Content-Type")
		}
	})
}
