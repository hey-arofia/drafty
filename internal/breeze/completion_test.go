package breeze

import (
	"strings"
	"testing"
)

func TestBreezeCompletionScriptsCoverCommandsAndFlags(t *testing.T) {
	commands := []string{
		"init", "list", "check", "keygen", "encrypt", "decrypt", "scan", "run",
		"import", "set", "get", "codegen", "rotate-key", "completion", "version", "help",
	}
	flags := []string{
		"--workspace", "-w", "--lang", "-l", "--out", "-o", "--package",
		"--encrypt", "-e", "--force", "-f", "--help", "-h", "--version", "-v",
	}

	for _, shell := range []string{"bash", "zsh", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			code, output := captureRunOutput(t, func() int {
				return Run([]string{"completion", shell})
			})
			if code != 0 {
				t.Fatalf("completion %s exited with code %d: %s", shell, code, output)
			}
			for _, command := range commands {
				if !strings.Contains(output, command) {
					t.Fatalf("%s completion missing command %q: %s", shell, command, output)
				}
			}
			for _, flag := range flags {
				if !strings.Contains(output, flag) {
					t.Fatalf("%s completion missing flag %q: %s", shell, flag, output)
				}
			}
		})
	}
}

func TestBreezeCompletionRejectsInvalidShell(t *testing.T) {
	tests := [][]string{
		{},
		{"fish"},
		{"bash", "zsh"},
	}
	for _, args := range tests {
		if code := Run(append([]string{"completion"}, args...)); code == 0 {
			t.Fatalf("completion accepted invalid arguments: %v", args)
		}
	}
}
