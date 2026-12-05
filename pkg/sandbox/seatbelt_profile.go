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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const (
	seatbeltBin        = "sandbox-exec"
	seatbeltWorkDirKey = "WORK_DIR"
)

// seatbeltProfile is a macOS Seatbelt (SBPL) profile that denies operations by
// default, permits process execution, file reads, outbound network access, and
// basic system queries needed by kubectl and standard CLI tools, and restricts
// filesystem writes to WORK_DIR, /tmp, /private/tmp, and /dev/null.
const seatbeltProfile = `(version 1)
(deny default)

(allow process-exec)
(allow process-fork)
(allow signal (target same-sandbox))
(allow process-info* (target same-sandbox))

(allow sysctl-read)
(allow mach-lookup)

(allow file-read*)
(allow file-map-executable)

(allow network-outbound)

(allow file-write*
    (subpath (param "WORK_DIR"))
    (subpath "/tmp")
    (subpath "/private/tmp")
    (literal "/dev/null"))
`

// buildSeatbeltCommand creates an exec.Cmd that invokes sandbox-exec directly
// with the restrictive Seatbelt profile and no outer shell.
func buildSeatbeltCommand(ctx context.Context, command string, env []string, workDir string) (*exec.Cmd, error) {
	args, err := buildSeatbeltArgs(command, workDir)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, seatbeltBin, args...)
	cmd.Dir = workDir
	cmd.Env = env
	return cmd, nil
}

// buildSeatbeltArgs constructs the arguments for invoking sandbox-exec directly
// without an outer shell.
func buildSeatbeltArgs(command, workDir string) ([]string, error) {
	resolvedWorkDir, err := resolveSeatbeltWorkDir(workDir)
	if err != nil {
		return nil, err
	}

	return []string{
		"-p", seatbeltProfile,
		"-D", seatbeltWorkDirKey + "=" + resolvedWorkDir,
		defaultBashBin, "-c", command,
	}, nil
}

// resolveSeatbeltWorkDir returns an absolute, symlink-resolved path for workDir
// so Seatbelt subpath rules match canonical paths (e.g. macOS /var -> /private/var).
func resolveSeatbeltWorkDir(workDir string) (string, error) {
	if workDir == "" {
		var err error
		workDir, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("failed to determine working directory: %w", err)
		}
	}

	absDir, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve working directory %q: %w", workDir, err)
	}

	return evalSymlinksBestEffort(absDir), nil
}

// evalSymlinksBestEffort resolves symlinks in path. If path does not exist, it
// resolves the deepest existing ancestor and re-appends the remaining segments.
func evalSymlinksBestEffort(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}

	var suffix []string
	cur := path
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return path
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved
		}
	}
}
