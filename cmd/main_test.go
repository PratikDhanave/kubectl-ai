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

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/journal"
)

func TestOptionsInitDefaultsModel(t *testing.T) {
	var options Options
	options.InitDefaults()

	if options.ModelID != "gemini-3.8-flash" {
		t.Errorf("ModelID = %q, want %q", options.ModelID, "gemini-3.8-flash")
	}
}

func TestOptionsInitDefaultsTracePath(t *testing.T) {
	t.Run("uses home directory when available", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("home", home)

		var options Options
		options.InitDefaults()

		want := filepath.Join(home, ".local", "kubectl-ai", "trace.txt")
		if options.TracePath != want {
			t.Errorf("TracePath = %q, want %q", options.TracePath, want)
		}
	})

	t.Run("leaves TracePath empty when home directory is unavailable", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		t.Setenv("home", "")

		options := Options{TracePath: "/some/previous/path"}
		options.InitDefaults()

		if options.TracePath != "" {
			t.Errorf("TracePath = %q, want empty string", options.TracePath)
		}
	})
}

func TestNewTraceRecorder(t *testing.T) {
	t.Run("empty trace path returns LogRecorder", func(t *testing.T) {
		recorder, err := newTraceRecorder("")
		if err != nil {
			t.Fatalf("newTraceRecorder(\"\") failed: %v", err)
		}
		defer recorder.Close()

		if _, ok := recorder.(*journal.LogRecorder); !ok {
			t.Errorf("recorder type = %T, want *journal.LogRecorder", recorder)
		}
	})

	t.Run("creates missing parent directories with mode 0700", func(t *testing.T) {
		base := t.TempDir()
		traceDir := filepath.Join(base, ".local", "kubectl-ai")
		tracePath := filepath.Join(traceDir, "trace.txt")

		recorder, err := newTraceRecorder(tracePath)
		if err != nil {
			t.Fatalf("newTraceRecorder(%q) failed: %v", tracePath, err)
		}
		defer recorder.Close()

		if _, ok := recorder.(*journal.FileRecorder); !ok {
			t.Errorf("recorder type = %T, want *journal.FileRecorder", recorder)
		}

		info, err := os.Stat(traceDir)
		if err != nil {
			t.Fatalf("stat trace directory %q: %v", traceDir, err)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", traceDir)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Errorf("trace directory permissions = %04o, want 0700", info.Mode().Perm())
		}

		if _, err := os.Stat(tracePath); err != nil {
			t.Fatalf("stat trace file %q: %v", tracePath, err)
		}
	})

	t.Run("succeeds when parent directory already exists", func(t *testing.T) {
		traceDir := t.TempDir()
		tracePath := filepath.Join(traceDir, "trace.txt")

		recorder, err := newTraceRecorder(tracePath)
		if err != nil {
			t.Fatalf("newTraceRecorder(%q) failed: %v", tracePath, err)
		}
		defer recorder.Close()

		if _, err := os.Stat(tracePath); err != nil {
			t.Fatalf("stat trace file %q: %v", tracePath, err)
		}
	})
}
