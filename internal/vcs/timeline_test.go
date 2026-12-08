package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTimelineMigrationFromLegacyHistory(t *testing.T) {
	newSandbox(t)

	writeTestFile(t, ".drafty/config.json", "{\n  \"latest_id\": 1\n}\n")
	writeTestFile(t, ".drafty/history.json", "[\n  {\n    \"id\": 1,\n    \"message\": \"legacy\",\n    \"timestamp\": \"2024-01-01T00:00:00Z\",\n    \"files\": []\n  }\n]\n")

	history, err := loadHistory()
	if err != nil {
		t.Fatalf("loading migrated history: %v", err)
	}
	if len(history) != 1 || history[0].Message != "legacy" {
		t.Fatalf("unexpected migrated history: %+v", history)
	}

	if _, err := os.Stat(timelinePath("main")); err != nil {
		t.Fatalf("expected timelines/main.json to exist: %v", err)
	}
	if _, err := os.Stat(legacyHistoryPath()); !os.IsNotExist(err) {
		t.Fatalf("expected legacy history.json to be removed")
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.CurrentTimeline != "main" {
		t.Fatalf("current timeline = %q, want main", cfg.CurrentTimeline)
	}

	data, err := os.ReadFile(configPath())
	if err != nil {
		t.Fatalf("reading config file: %v", err)
	}
	if !strings.Contains(string(data), "\"current_timeline\": \"main\"") {
		t.Fatalf("config was not migrated with current_timeline: %s", data)
	}
}

func TestSplitAndSwitchTimelines(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "two\n")
	if code := runSnap([]string{"-m", "second"}); code != 0 {
		t.Fatalf("second snapshot exited with code %d", code)
	}

	code, out := captureOutput(t, func() int {
		return RunRepoCommand("split", []string{"feature"})
	})
	if code != 0 {
		t.Fatalf("split exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "Split timeline \"feature\" from \"main\" at snapshot #2") {
		t.Fatalf("unexpected split output %q", out)
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.CurrentTimeline != "feature" || cfg.LatestID != 2 {
		t.Fatalf("after split config = %+v, want feature at #2", cfg)
	}
	assertTimelineMessages(t, "main", []string{"first", "second"})
	assertTimelineMessages(t, "feature", []string{"first", "second"})

	writeTestFile(t, "a.txt", "three\n")
	if code := runSnap([]string{"-m", "third"}); code != 0 {
		t.Fatalf("third snapshot exited with code %d", code)
	}
	assertTimelineMessages(t, "main", []string{"first", "second"})
	assertTimelineMessages(t, "feature", []string{"first", "second", "third"})

	code, out = captureOutput(t, func() int {
		return RunRepoCommand("switch", []string{"main"})
	})
	if code != 0 {
		t.Fatalf("switch main exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "Switched to timeline \"main\" (snapshot #2)") {
		t.Fatalf("unexpected switch output %q", out)
	}
	if got := readTestFile(t, "a.txt"); got != "two\n" {
		t.Fatalf("main timeline restored %q, want %q", got, "two\n")
	}
	cfg, err = loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.CurrentTimeline != "main" || cfg.LatestID != 2 {
		t.Fatalf("after switching to main config = %+v, want main at #2", cfg)
	}

	code, out = captureOutput(t, func() int {
		return RunRepoCommand("switch", []string{"feature"})
	})
	if code != 0 {
		t.Fatalf("switch feature exited with code %d: %s", code, out)
	}
	if got := readTestFile(t, "a.txt"); got != "three\n" {
		t.Fatalf("feature timeline restored %q, want %q", got, "three\n")
	}
	cfg, err = loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.CurrentTimeline != "feature" || cfg.LatestID != 3 {
		t.Fatalf("after switching to feature config = %+v, want feature at #3", cfg)
	}

	code, out = captureOutput(t, func() int {
		return RunRepoCommand("timelines", nil)
	})
	if code != 0 {
		t.Fatalf("timelines exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "* feature") || !strings.Contains(out, "  main") {
		t.Fatalf("timelines did not mark the active timeline: %q", out)
	}
}

func TestSwitchSavesDirtyTimelineChanges(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	if code := RunRepoCommand("split", []string{"feature"}); code != 0 {
		t.Fatalf("split exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "two\n")
	if code := runSnap([]string{"-m", "second"}); code != 0 {
		t.Fatalf("second snapshot exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "three\n")

	code, out := captureOutput(t, func() int {
		return RunRepoCommand("switch", []string{"main"})
	})
	if code != 0 {
		t.Fatalf("switch main exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "Safety snapshot #3 saved.") {
		t.Fatalf("switch did not save a safety snapshot: %q", out)
	}
	if got := readTestFile(t, "a.txt"); got != "one\n" {
		t.Fatalf("main timeline restored %q, want %q", got, "one\n")
	}
	assertTimelineMessages(t, "feature", []string{"first", "second", "auto: before drafty switch to main"})

	code, out = captureOutput(t, func() int {
		return RunRepoCommand("switch", []string{"feature"})
	})
	if code != 0 {
		t.Fatalf("switch feature exited with code %d: %s", code, out)
	}
	if got := readTestFile(t, "a.txt"); got != "three\n" {
		t.Fatalf("feature timeline restored %q, want %q", got, "three\n")
	}
}

func TestTimelineGCKeepsInactiveTimelineObjects(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	if code := RunRepoCommand("split", []string{"feature"}); code != 0 {
		t.Fatalf("split exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "two\n")
	if code := runSnap([]string{"-m", "second"}); code != 0 {
		t.Fatalf("second snapshot exited with code %d", code)
	}
	if code := RunRepoCommand("switch", []string{"main"}); code != 0 {
		t.Fatalf("switch main exited with code %d", code)
	}

	featureHash := sha256Hex([]byte("two\n"))
	if _, err := os.Stat(objectPath(featureHash)); err != nil {
		t.Fatalf("feature object missing before gc: %v", err)
	}

	code, out := captureOutput(t, func() int {
		return RunRepoCommand("gc", nil)
	})
	if code != 0 {
		t.Fatalf("gc exited with code %d: %s", code, out)
	}
	if _, err := os.Stat(objectPath(featureHash)); err != nil {
		t.Fatalf("gc removed an object referenced by an inactive timeline: %v", err)
	}

	if code := RunRepoCommand("switch", []string{"feature"}); code != 0 {
		t.Fatalf("switch feature after gc exited with code %d", code)
	}
	if got := readTestFile(t, "a.txt"); got != "two\n" {
		t.Fatalf("feature timeline restored %q after gc, want %q", got, "two\n")
	}
}

func TestDroppingSharedSnapshotKeepsOtherTimelineUsable(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	if code := RunRepoCommand("split", []string{"feature"}); code != 0 {
		t.Fatalf("split exited with code %d", code)
	}
	if code := RunRepoCommand("drop", []string{"1", "-y"}); code != 0 {
		t.Fatalf("drop exited with code %d", code)
	}
	if _, err := os.Stat(snapshotPath(1)); err != nil {
		t.Fatalf("drop removed a snapshot still used by main: %v", err)
	}

	if code := RunRepoCommand("switch", []string{"main"}); code != 0 {
		t.Fatalf("switch main exited with code %d", code)
	}
	if got := readTestFile(t, "a.txt"); got != "one\n" {
		t.Fatalf("main timeline restored %q, want %q", got, "one\n")
	}
}

func TestTimelineValidation(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	if code := RunRepoCommand("split", []string{"feature"}); code == 0 {
		t.Fatal("split succeeded without any snapshots")
	}

	writeTestFile(t, "a.txt", "one\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	if code := RunRepoCommand("split", []string{"feature"}); code != 0 {
		t.Fatalf("split exited with code %d", code)
	}
	if code := RunRepoCommand("split", []string{"feature"}); code == 0 {
		t.Fatal("split created a duplicate timeline")
	}
	if code := RunRepoCommand("split", []string{"../escape"}); code == 0 {
		t.Fatal("split accepted an invalid timeline name")
	}
	if code := RunRepoCommand("switch", []string{"missing"}); code == 0 {
		t.Fatal("switch accepted an unknown timeline")
	}
	if code := RunRepoCommand("switch", []string{"../escape"}); code == 0 {
		t.Fatal("switch accepted an invalid timeline name")
	}
}

func TestCurrentTimelineHelpers(t *testing.T) {
	newSandbox(t)

	if _, err := os.Stat(filepath.Join(".drafty")); os.IsNotExist(err) {
		if err := os.Mkdir(filepath.Join(".drafty"), 0o755); err != nil {
			t.Fatalf("creating .drafty: %v", err)
		}
	}

	writeTestFile(t, ".drafty/config.json", "{\n  \"latest_id\": 2,\n  \"current_timeline\": \"staging\"\n}\n")
	name, err := CurrentTimeline()
	if err != nil {
		t.Fatalf("CurrentTimeline returned an error: %v", err)
	}
	if name != "staging" {
		t.Fatalf("CurrentTimeline = %q, want staging", name)
	}
	name, err = CurrentTimelineAt(".")
	if err != nil {
		t.Fatalf("CurrentTimelineAt returned an error: %v", err)
	}
	if name != "staging" {
		t.Fatalf("CurrentTimelineAt = %q, want staging", name)
	}

	if err := os.Remove(filepath.Join(".drafty", "config.json")); err != nil {
		t.Fatalf("removing config.json: %v", err)
	}
	name, err = CurrentTimeline()
	if err != nil {
		t.Fatalf("CurrentTimeline without config returned an error: %v", err)
	}
	if name != "main" {
		t.Fatalf("CurrentTimeline without config = %q, want main", name)
	}
}

func assertTimelineMessages(t *testing.T, name string, want []string) {
	t.Helper()

	history, err := loadTimelineHistory(name)
	if err != nil {
		t.Fatalf("loading timeline %q: %v", name, err)
	}
	if len(history) != len(want) {
		t.Fatalf("timeline %q has %d snapshots, want %d", name, len(history), len(want))
	}
	for i, message := range want {
		if history[i].Message != message {
			t.Fatalf("timeline %q snapshot %d message = %q, want %q", name, i, history[i].Message, message)
		}
	}
}

func readTestFile(t *testing.T, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return string(data)
}
