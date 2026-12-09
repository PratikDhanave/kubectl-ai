// Copyright 2025 Google LLC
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

package tools

import (
	"context"
	"testing"

	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/sandbox"
)

// TestBashToolRunInvalidCommand checks that a missing, null or non-string
// "command" argument is reported as a tool error instead of panicking. The
// MCP server passes client-supplied arguments straight to Run, so a panic
// here takes down the whole server process.
func TestBashToolRunInvalidCommand(t *testing.T) {
	ctx := context.WithValue(context.Background(), KubeconfigKey, "")
	ctx = context.WithValue(ctx, WorkDirKey, t.TempDir())

	tests := []struct {
		name string
		args map[string]any
	}{
		{name: "missing", args: map[string]any{}},
		{name: "nil", args: map[string]any{"command": nil}},
		{name: "not a string", args: map[string]any{"command": 42}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := NewBashTool(nil).Run(ctx, tt.args)
			if err != nil {
				t.Fatalf("Run returned error %v, want an ExecResult carrying the error", err)
			}
			execResult, ok := result.(*sandbox.ExecResult)
			if !ok {
				t.Fatalf("Run returned %T, want *sandbox.ExecResult", result)
			}
			if execResult.Error == "" {
				t.Errorf("ExecResult.Error is empty, want a message about the invalid command")
			}
		})
	}
}

// TestToolCallDescriptionNonStringCommand checks that describing a tool call
// whose "command" argument is null or not a string does not panic.
func TestToolCallDescriptionNonStringCommand(t *testing.T) {
	for _, command := range []any{nil, 42} {
		call := &ToolCall{
			tool:      NewBashTool(nil),
			name:      "bash",
			arguments: map[string]any{"command": command},
		}
		if got := call.Description(); got == "" {
			t.Errorf("Description() with command %v returned an empty string", command)
		}
	}
}
