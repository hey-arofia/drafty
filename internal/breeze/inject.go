package breeze

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"syscall"
)

func runCommand(args []string, selection workspaceSelection) int {
	if len(args) < 2 || args[0] != "--" || args[1] == "" {
		fmt.Fprintln(os.Stderr, "Usage: breeze run -- <command> [args...]")
		return 2
	}

	workspace, err := resolveWorkspaceWith(selection)
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze run failed: %v\n", err)
		return 1
	}
	values, declarations, err := loadWorkspaceConfig(workspace)
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze run failed: %v\n", err)
		return 1
	}
	if err := validateValues(values, declarations); err != nil {
		fmt.Fprintf(os.Stderr, "breeze run failed: validating workspace configuration: %v\n", err)
		return 1
	}
	if _, err := decryptSecretValuesAt(values, declarations, workspace.root); err != nil {
		fmt.Fprintf(os.Stderr, "breeze run failed: %v\n", err)
		return 1
	}

	command := exec.Command(args[1], args[2:]...)
	command.Env = mergeChildEnvironment(os.Environ(), values)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := command.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "breeze run: starting %s: %v\n", args[1], err)
		if errors.Is(err, exec.ErrNotFound) {
			return 127
		}
		return 126
	}

	waitResult := make(chan error, 1)
	go func() {
		waitResult <- command.Wait()
	}()
	var receivedSignal os.Signal
	for {
		select {
		case receivedSignal = <-signals:
			if err := forwardChildSignal(command.Process, receivedSignal); err != nil && !errors.Is(err, os.ErrProcessDone) {
				fmt.Fprintf(os.Stderr, "breeze run: forwarding %s to child: %v\n", receivedSignal, err)
			}
		case err := <-waitResult:
			return processExitCode(err, receivedSignal)
		}
	}
}

func forwardChildSignal(process *os.Process, sig os.Signal) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	return process.Signal(sig)
}

func mergeChildEnvironment(parent []string, values map[string]string) []string {
	type environmentValue struct {
		name  string
		value string
	}
	environment := make(map[string]environmentValue, len(parent)+len(values))
	var special []string
	for _, entry := range parent {
		name, value, found := strings.Cut(entry, "=")
		if !found || name == "" {
			special = append(special, entry)
			continue
		}
		key := normalizeEnvironmentKey(name)
		if key == normalizeEnvironmentKey(masterKeyEnv) {
			continue
		}
		environment[key] = environmentValue{name: name, value: value}
	}
	for name, value := range values {
		key := normalizeEnvironmentKey(name)
		if key == normalizeEnvironmentKey(masterKeyEnv) {
			continue
		}
		if _, exists := environment[key]; exists {
			continue
		}
		environment[key] = environmentValue{name: name, value: value}
	}

	keys := make([]string, 0, len(environment))
	for key := range environment {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := append([]string(nil), special...)
	for _, key := range keys {
		value := environment[key]
		result = append(result, value.name+"="+value.value)
	}
	return result
}

func normalizeEnvironmentKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func processExitCode(err error, receivedSignal os.Signal) int {
	if err == nil {
		return 0
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		fmt.Fprintf(os.Stderr, "breeze run: waiting for child: %v\n", err)
		return 1
	}
	if code := exitError.ExitCode(); code >= 0 {
		return code
	}
	switch receivedSignal {
	case os.Interrupt:
		return 128 + int(syscall.SIGINT)
	case syscall.SIGTERM:
		return 128 + int(syscall.SIGTERM)
	default:
		return 1
	}
}
