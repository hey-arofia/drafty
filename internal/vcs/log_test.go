package vcs

import (
	"fmt"
	"strings"
	"testing"
)

func TestLogLimitAndGrep(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	messages := []string{"initial auth", "docs update", "fix AUTH token", "release 42"}
	for i, message := range messages {
		writeTestFile(t, "a.txt", fmt.Sprintf("version %d\n", i))
		if code := runSnap([]string{"-m", message}); code != 0 {
			t.Fatalf("snapshot %q exited with code %d", message, code)
		}
	}

	tests := []struct {
		name    string
		args    []string
		want    []string
		notWant []string
	}{
		{name: "limit", args: []string{"-n", "2"}, want: []string{"#4", "#3"}, notWant: []string{"#2", "#1"}},
		{name: "limit equals", args: []string{"-n=2"}, want: []string{"#4", "#3"}, notWant: []string{"#2", "#1"}},
		{name: "grep", args: []string{"--grep", "auth"}, want: []string{"fix AUTH token", "initial auth"}, notWant: []string{"docs update", "release 42"}},
		{name: "grep equals", args: []string{"--grep=auth"}, want: []string{"fix AUTH token", "initial auth"}, notWant: []string{"docs update"}},
		{name: "combined", args: []string{"--grep", "auth", "-n", "1"}, want: []string{"fix AUTH token"}, notWant: []string{"initial auth", "docs update"}},
		{name: "grep id", args: []string{"--grep", "3"}, want: []string{"fix AUTH token"}, notWant: []string{"initial auth", "docs update"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			code, out := captureOutput(t, func() int {
				return runLog(test.args)
			})
			if code != 0 {
				t.Fatalf("log exited with code %d: %s", code, out)
			}
			for _, want := range test.want {
				if !strings.Contains(out, want) {
					t.Fatalf("log output missing %q: %s", want, out)
				}
			}
			for _, notWant := range test.notWant {
				if strings.Contains(out, notWant) {
					t.Fatalf("log output unexpectedly contains %q: %s", notWant, out)
				}
			}
		})
	}
}

func TestLogReportsNoMatches(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("snapshot exited with code %d", code)
	}

	code, out := captureOutput(t, func() int {
		return runLog([]string{"--grep", "missing"})
	})
	if code != 0 {
		t.Fatalf("log exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "No snapshots matched.") {
		t.Fatalf("log did not report a missing match: %s", out)
	}
}

func TestLogRejectsInvalidArguments(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	tests := [][]string{
		{"-n", "0"},
		{"-n", "abc"},
		{"-n"},
		{"--grep"},
		{"--missing"},
		{"extra"},
	}

	for _, args := range tests {
		if code := runLog(args); code == 0 {
			t.Fatalf("log accepted invalid arguments: %v", args)
		}
	}
}
