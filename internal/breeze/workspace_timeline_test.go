package breeze

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceUsesActiveDraftyTimeline(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")

	if err := os.Mkdir(filepath.Join(dir, ".drafty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".drafty", "config.json"), []byte("{\n  \"latest_id\": 0,\n  \"current_timeline\": \"staging\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("APP_ENV = base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.staging"), []byte("APP_ENV = staging\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("APP_ENV: string\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	workspace, err := resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace returned an error: %v", err)
	}
	if !workspace.drafty || workspace.workspaceName != "staging" {
		t.Fatalf("unexpected workspace context: %+v", workspace)
	}
	values, err := loadWorkspaceValues(workspace)
	if err != nil {
		t.Fatalf("loadWorkspaceValues returned an error: %v", err)
	}
	if values["APP_ENV"] != "staging" {
		t.Fatalf("APP_ENV = %q, want the active timeline overlay", values["APP_ENV"])
	}
}

func TestWorkspaceSelectionPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")

	if err := os.Mkdir(filepath.Join(dir, ".drafty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".drafty", "config.json"), []byte("{\n  \"latest_id\": 0,\n  \"current_timeline\": \"staging\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".breeze", ".breeze.staging", ".breeze.env", ".breeze.flag"} {
		content := "APP_ENV = " + name + "\n"
		if name == ".breeze" {
			content = "APP_ENV = base\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	workspace, err := resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace returned an error: %v", err)
	}
	if workspace.workspaceName != "staging" {
		t.Fatalf("active timeline workspace = %q, want staging", workspace.workspaceName)
	}

	t.Setenv("BREEZE_WORKSPACE", "env")
	workspace, err = resolveWorkspace()
	if err != nil {
		t.Fatalf("resolveWorkspace with environment returned an error: %v", err)
	}
	if workspace.workspaceName != "env" {
		t.Fatalf("environment workspace = %q, want env", workspace.workspaceName)
	}

	workspace, err = resolveWorkspaceWith(workspaceSelection{name: "flag", explicit: true})
	if err != nil {
		t.Fatalf("resolveWorkspaceWith explicit selection returned an error: %v", err)
	}
	if workspace.workspaceName != "flag" {
		t.Fatalf("explicit workspace = %q, want flag", workspace.workspaceName)
	}
}

func TestWorkspaceFlagIsRemovedBeforeRunChild(t *testing.T) {
	selection, rest, err := splitGlobalArgs([]string{"run", "--workspace", "dev", "--", "app", "--workspace", "child"})
	if err != nil {
		t.Fatalf("splitGlobalArgs returned an error: %v", err)
	}
	if !selection.explicit || selection.name != "dev" {
		t.Fatalf("unexpected selection: %+v", selection)
	}
	want := []string{"run", "--", "app", "--workspace", "child"}
	if len(rest) != len(want) {
		t.Fatalf("rest = %#v, want %#v", rest, want)
	}
	for index := range want {
		if rest[index] != want[index] {
			t.Fatalf("rest = %#v, want %#v", rest, want)
		}
	}
}
