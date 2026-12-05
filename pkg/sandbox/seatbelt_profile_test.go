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

package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestBuildSeatbeltCommandDirectInvocation(t *testing.T) {
	workDir := t.TempDir()
	resolvedWorkDir, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", workDir, err)
	}

	command := `kubectl get pods -n "default" && echo 'hello $USER' > out.txt`
	env := []string{"PATH=/usr/bin:/bin", "KUBECONFIG=/tmp/kubeconfig"}

	cmd, err := buildSeatbeltCommand(context.Background(), command, env, workDir)
	if err != nil {
		t.Fatalf("buildSeatbeltCommand returned error: %v", err)
	}

	expectedArgs := []string{
		seatbeltBin,
		"-p", seatbeltProfile,
		"-D", "WORK_DIR=" + resolvedWorkDir,
		"/bin/bash", "-c", command,
	}
	if !reflect.DeepEqual(cmd.Args, expectedArgs) {
		t.Fatalf("cmd.Args mismatch:\ngot:  %#v\nwant: %#v", cmd.Args, expectedArgs)
	}

	if cmd.Args[0] != "sandbox-exec" {
		t.Errorf("expected direct sandbox-exec invocation, got %q", cmd.Args[0])
	}
	if cmd.Dir != workDir {
		t.Errorf("cmd.Dir = %q, want %q", cmd.Dir, workDir)
	}
	if !reflect.DeepEqual(cmd.Env, env) {
		t.Errorf("cmd.Env = %#v, want %#v", cmd.Env, env)
	}
}

func TestBuildSeatbeltArgsResolvesSymlinks(t *testing.T) {
	baseDir := t.TempDir()
	realDir := filepath.Join(baseDir, "private", "var", "work")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	realDirResolved, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", realDir, err)
	}

	linkDir := filepath.Join(baseDir, "var-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("Symlink: %v", err)
	}

	t.Run("existing symlinked workDir", func(t *testing.T) {
		args, err := buildSeatbeltArgs("pwd", linkDir)
		if err != nil {
			t.Fatalf("buildSeatbeltArgs returned error: %v", err)
		}
		if got, want := args[3], "WORK_DIR="+realDirResolved; got != want {
			t.Errorf("WORK_DIR param = %q, want %q", got, want)
		}
	})

	t.Run("non-existent child under symlinked ancestor", func(t *testing.T) {
		nested := filepath.Join(linkDir, "sub", "dir")
		args, err := buildSeatbeltArgs("pwd", nested)
		if err != nil {
			t.Fatalf("buildSeatbeltArgs returned error: %v", err)
		}
		want := "WORK_DIR=" + filepath.Join(realDirResolved, "sub", "dir")
		if got := args[3]; got != want {
			t.Errorf("WORK_DIR param = %q, want %q", got, want)
		}
	})

	t.Run("empty workDir falls back to current working directory", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		resolvedCwd, err := filepath.EvalSymlinks(cwd)
		if err != nil {
			resolvedCwd = cwd
		}

		args, err := buildSeatbeltArgs("pwd", "")
		if err != nil {
			t.Fatalf("buildSeatbeltArgs returned error: %v", err)
		}
		if got, want := args[3], "WORK_DIR="+resolvedCwd; got != want {
			t.Errorf("WORK_DIR param = %q, want %q", got, want)
		}
	})

	t.Run("workDir with spaces and quotes is passed via -D without profile interpolation", func(t *testing.T) {
		trickyDir := filepath.Join(realDirResolved, `dir with "quotes" (and) spaces`)
		args, err := buildSeatbeltArgs("ls", trickyDir)
		if err != nil {
			t.Fatalf("buildSeatbeltArgs returned error: %v", err)
		}
		if got, want := args[3], "WORK_DIR="+trickyDir; got != want {
			t.Errorf("WORK_DIR param = %q, want %q", got, want)
		}
		if strings.Contains(args[1], trickyDir) {
			t.Errorf("workDir must not be interpolated directly into Seatbelt profile")
		}
	})
}

func TestSeatbeltProfileRestrictsWrites(t *testing.T) {
	if strings.Contains(seatbeltProfile, "(allow default)") {
		t.Fatal("seatbeltProfile must not contain permissive (allow default)")
	}
	if !strings.Contains(seatbeltProfile, "(version 1)") {
		t.Error("seatbeltProfile must declare (version 1)")
	}
	if !strings.Contains(seatbeltProfile, "(deny default)") {
		t.Error("seatbeltProfile must use (deny default)")
	}

	requiredRules := []string{
		"(allow process-exec)",
		"(allow process-fork)",
		"(allow file-read*)",
		"(allow network-outbound)",
		"(allow sysctl-read)",
		"(allow mach-lookup)",
		`(subpath (param "WORK_DIR"))`,
		`(subpath "/tmp")`,
		`(subpath "/private/tmp")`,
		`(literal "/dev/null")`,
	}
	for _, rule := range requiredRules {
		if !strings.Contains(seatbeltProfile, rule) {
			t.Errorf("seatbeltProfile missing required rule %q", rule)
		}
	}

	// Verify file-write* is never allowed unconditionally.
	if strings.Contains(seatbeltProfile, "(allow file-write*)") {
		t.Error("seatbeltProfile must not allow unconditional (allow file-write*)")
	}

	// Verify balanced parentheses in the SBPL profile.
	depth := 0
	for i, ch := range seatbeltProfile {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				t.Fatalf("unbalanced closing parenthesis at index %d", i)
			}
		}
	}
	if depth != 0 {
		t.Fatalf("unbalanced parentheses in seatbeltProfile: remaining depth %d", depth)
	}
}

func TestSeatbeltExecutorUnsupportedPlatform(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("darwin supports seatbelt")
	}

	exec := NewSeatbeltExecutor()
	if _, err := exec.Execute(context.Background(), "echo hi", nil, ""); err == nil {
		t.Fatal("expected error when running Seatbelt executor on non-darwin")
	}
	if err := exec.Close(context.Background()); err != nil {
		t.Fatalf("Close returned unexpected error: %v", err)
	}
}
