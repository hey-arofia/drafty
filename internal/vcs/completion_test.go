package vcs

import (
	"strings"
	"testing"
)

func TestCompletionScriptsCoverCommandsAndFlags(t *testing.T) {
	requiredCommands := []string{
		"init", "snap", "status", "diff", "log", "go", "undo", "amend",
		"drop", "gc", "split", "switch", "timelines", "export", "update", "version",
	}
	requiredFlags := []string{"-m", "--force", "-y", "--no-color", "--grep", "-n", "--check"}

	for _, shell := range []string{"bash", "zsh", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			code, out := captureOutput(t, func() int {
				return RunCompletion([]string{shell})
			})
			if code != 0 {
				t.Fatalf("completion %s exited with code %d: %s", shell, code, out)
			}
			for _, command := range requiredCommands {
				if !strings.Contains(out, command) {
					t.Fatalf("%s completion missing command %q: %s", shell, command, out)
				}
			}
			for _, flag := range requiredFlags {
				if !strings.Contains(out, flag) {
					t.Fatalf("%s completion missing flag %q: %s", shell, flag, out)
				}
			}
		})
	}
}

func TestCompletionRejectsInvalidShell(t *testing.T) {
	tests := [][]string{
		{},
		{"fish"},
		{"bash", "zsh"},
	}
	for _, args := range tests {
		if code := RunCompletion(args); code == 0 {
			t.Fatalf("completion accepted invalid arguments: %v", args)
		}
	}
}
