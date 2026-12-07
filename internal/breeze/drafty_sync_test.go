package breeze

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraftyWorkspaceLoadsOverlayAndScansSnapshotFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	if err := os.Mkdir(filepath.Join(dir, ".drafty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".drafty", ".draftignore"), []byte(".breeze.key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("API_TOKEN = base-token\nAPP_ENV = base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.dev"), []byte("API_TOKEN = dev-token\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.prod"), []byte("API_TOKEN = prod-token\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("API_TOKEN: secret\nAPP_ENV: string\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, masterKeyFile), []byte(strings.Repeat("k", aes256KeySize)), 0o600); err != nil {
		t.Fatal(err)
	}
	nestedDir := filepath.Join(dir, "nested")
	if err := os.Mkdir(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nestedDir)
	t.Setenv("BREEZE_WORKSPACE", "dev")
	t.Setenv(masterKeyEnv, strings.Repeat("x", aes256KeySize))

	workspace, err := resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace returned an error: %v", err)
	}
	if !workspace.drafty || workspace.root != dir || workspace.workspaceName != "dev" {
		t.Fatalf("unexpected workspace context: %+v", workspace)
	}
	values, err := loadWorkspaceValues(workspace)
	if err != nil {
		t.Fatalf("loadWorkspaceValues returned an error: %v", err)
	}
	if values["API_TOKEN"] != "dev-token" || values["APP_ENV"] != "base" {
		t.Fatalf("workspace values = %#v", values)
	}
	_, scanErr := scanWorkspace(workspace)
	if scanErr == nil || !strings.Contains(scanErr.Error(), "API_TOKEN") {
		t.Fatalf("scanWorkspace error = %v, want plaintext secret error", scanErr)
	}
	if strings.Contains(scanErr.Error(), "dev-token") {
		t.Fatal("scanWorkspace exposed a plaintext secret")
	}

	changed, err := transformWorkspaceSecrets(workspace, true)
	if err != nil {
		t.Fatalf("transformWorkspaceSecrets returned an error: %v", err)
	}
	if changed != 3 {
		t.Fatalf("transformWorkspaceSecrets changed %d values, want 3", changed)
	}
	count, err := scanWorkspace(workspace)
	if err != nil {
		t.Fatalf("scanWorkspace rejected encrypted values: %v", err)
	}
	if count != 3 {
		t.Fatalf("scanWorkspace scanned %d files, want 3", count)
	}
}

func TestGitBranchOverlayAndStagedLeakScan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git is not installed")
	}
	dir := t.TempDir()
	clearEnvironment(t, "BREEZE_WORKSPACE")
	runGitTest(t, dir, "init")
	runGitTest(t, dir, "config", "user.email", "breeze-test@example.invalid")
	runGitTest(t, dir, "config", "user.name", "Breeze Test")
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("API_TOKEN = committed\nAPP_ENV = test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("API_TOKEN: secret\nAPP_ENV: string\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".breeze", ".breeze.schema")
	runGitTest(t, dir, "commit", "-m", "initial")
	runGitTest(t, dir, "checkout", "-b", "dev")
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("API_TOKEN = base-token\nAPP_ENV = base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.dev"), []byte("API_TOKEN = dev-token\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".breeze", ".breeze.dev")
	t.Chdir(dir)

	workspace, err := resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace returned an error: %v", err)
	}
	if workspace.workspaceName != "dev" || workspace.gitRoot == "" {
		t.Fatalf("Git branch was not detected: %+v", workspace)
	}
	values, err := loadWorkspaceValues(workspace)
	if err != nil {
		t.Fatalf("loadWorkspaceValues returned an error: %v", err)
	}
	if values["API_TOKEN"] != "dev-token" {
		t.Fatalf("API_TOKEN = %q, want branch override", values["API_TOKEN"])
	}
	_, scanErr := scanWorkspace(workspace)
	if scanErr == nil || !strings.Contains(scanErr.Error(), "API_TOKEN") {
		t.Fatalf("scanWorkspace error = %v, want staged plaintext secret error", scanErr)
	}
	if strings.Contains(scanErr.Error(), "base-token") || strings.Contains(scanErr.Error(), "dev-token") {
		t.Fatal("scanWorkspace exposed a plaintext secret")
	}

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("API_TOKEN = enc:v1:base\nAPP_ENV = base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.dev"), []byte("API_TOKEN = enc:v1:dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", ".breeze", ".breeze.dev")
	count, err := scanWorkspace(workspace)
	if err != nil {
		t.Fatalf("scanWorkspace rejected encrypted staged values: %v", err)
	}
	if count != 2 {
		t.Fatalf("scanWorkspace scanned %d files, want 2", count)
	}

	if err := os.WriteFile(filepath.Join(dir, masterKeyFile), []byte(strings.Repeat("k", aes256KeySize)), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, dir, "add", masterKeyFile)
	if _, err := scanWorkspace(workspace); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("scanWorkspace error = %v, want staged master key error", err)
	}

	t.Setenv("BREEZE_WORKSPACE", "release")
	workspace, err = resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace with explicit workspace returned an error: %v", err)
	}
	if workspace.workspaceName != "release" {
		t.Fatalf("explicit workspace = %q, want release", workspace.workspaceName)
	}
}

func TestVersionAndHelpOutput(t *testing.T) {
	code, versionOutput := captureRunOutput(t, func() int {
		return Run([]string{"--version"})
	})
	if code != 0 || !strings.Contains(versionOutput, "breeze "+Version) {
		t.Fatalf("version output = %q, exit code %d", versionOutput, code)
	}

	code, helpOutput := captureRunOutput(t, func() int {
		return Run([]string{"--help"})
	})
	if code != 0 || !strings.Contains(helpOutput, "breeze scan") || !strings.Contains(helpOutput, "BREEZE_WORKSPACE") {
		t.Fatalf("help output = %q, exit code %d", helpOutput, code)
	}
}

func TestWorkspaceNameValidationAndBranchNormalization(t *testing.T) {
	for _, invalid := range []string{"", ".", "..", "../outside", `..\outside`, "with space"} {
		if _, err := validateWorkspaceName(invalid); err == nil {
			t.Errorf("validateWorkspaceName(%q) succeeded, want an error", invalid)
		}
	}
	if got := normalizeBranchName("feature/dev"); got != "feature-dev" {
		t.Fatalf("normalizeBranchName returned %q, want feature-dev", got)
	}
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	commandArgs := append([]string{"-C", dir}, args...)
	output, err := exec.Command("git", commandArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}

func clearEnvironment(t *testing.T, name string) {
	t.Helper()
	value, exists := os.LookupEnv(name)
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if exists {
			_ = os.Setenv(name, value)
		} else {
			_ = os.Unsetenv(name)
		}
	})
}
