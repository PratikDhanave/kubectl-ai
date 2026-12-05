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

func TestDetectKubectlStreaming(t *testing.T) {
	tests := []struct {
		command    string
		streaming  bool
		streamType string
	}{
		{"kubectl get pods -w", true, "watch"},
		{"kubectl get pods --watch", true, "watch"},
		{"kubectl get pods --watch-only", true, "watch"},
		{"kubectl get pods -n default --watch=true", true, "watch"},
		{"kubectl logs my-pod -f", true, "logs"},
		{"kubectl logs my-pod --follow", true, "logs"},
		{"kubectl logs deployment/my-app --follow=true --tail=10", true, "logs"},
		{"kubectl attach my-pod -c main", true, "attach"},
		{"kubectl get pods", false, ""},
		{"kubectl get pods -o wide", false, ""},
		{"kubectl logs my-pod --tail=10", false, ""},
		{"kubectl describe pod my-pod", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			streaming, streamType := DetectKubectlStreaming(tt.command)
			if streaming != tt.streaming || streamType != tt.streamType {
				t.Errorf("DetectKubectlStreaming(%q) = (%v, %q), want (%v, %q)",
					tt.command, streaming, streamType, tt.streaming, tt.streamType)
			}
		})
	}
}

// deadlineRecordingExecutor records whether Execute was called with a
// context that carries a deadline.
type deadlineRecordingExecutor struct {
	hadDeadline bool
}

func (e *deadlineRecordingExecutor) Execute(ctx context.Context, command string, env []string, workDir string) (*sandbox.ExecResult, error) {
	_, e.hadDeadline = ctx.Deadline()
	return &sandbox.ExecResult{Command: command}, nil
}

func (e *deadlineRecordingExecutor) Close(ctx context.Context) error { return nil }

// A watch or follow command never exits on its own, so it must run with a
// timeout regardless of whether the short or long flag form is used.
func TestExecuteWithStreamingHandling_LongFlagsGetTimeout(t *testing.T) {
	for _, command := range []string{
		"kubectl get pods --watch",
		"kubectl logs my-pod --follow",
	} {
		t.Run(command, func(t *testing.T) {
			executor := &deadlineRecordingExecutor{}
			if _, err := ExecuteWithStreamingHandling(context.Background(), executor, command, "", nil, DetectKubectlStreaming); err != nil {
				t.Fatalf("ExecuteWithStreamingHandling returned error: %v", err)
			}
			if !executor.hadDeadline {
				t.Errorf("command %q ran without a timeout", command)
			}
		})
	}
}
