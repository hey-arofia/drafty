package breeze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetEncryptsSecretAndGetDecrypts(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	t.Setenv(masterKeyEnv, strings.Repeat("k", aes256KeySize))

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("APP_ENV = development\nAPI_TOKEN = old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("APP_ENV: string\nAPI_TOKEN: secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"set", "API_TOKEN=new-secret"})
	})
	if code != 0 {
		t.Fatalf("set exited with code %d: %s", code, output)
	}
	if !strings.Contains(output, "Set API_TOKEN (encrypted).") {
		t.Fatalf("unexpected set output %q", output)
	}

	configData, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(configData), "new-secret") {
		t.Fatal("set wrote a plaintext secret")
	}
	if !strings.Contains(string(configData), encryptedValueV1) {
		t.Fatalf("set did not encrypt the secret: %s", configData)
	}

	code, output = captureRunOutput(t, func() int {
		return Run([]string{"get", "API_TOKEN"})
	})
	if code != 0 {
		t.Fatalf("get exited with code %d: %s", code, output)
	}
	if strings.TrimSpace(output) != "new-secret" {
		t.Fatalf("get output = %q, want new-secret", output)
	}
}

func TestSetUpdatesActiveWorkspaceOverlay(t *testing.T) {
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

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"set", "APP_ENV=custom"})
	})
	if code != 0 {
		t.Fatalf("set exited with code %d: %s", code, output)
	}

	baseData, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	overlayData, err := os.ReadFile(filepath.Join(dir, ".breeze.staging"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(baseData), "custom") {
		t.Fatalf("set updated the base file instead of the active overlay: %s", baseData)
	}
	if !strings.Contains(string(overlayData), "APP_ENV = custom") {
		t.Fatalf("set did not update the active overlay: %s", overlayData)
	}
}

func TestSetSecretRequiresMasterKey(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("API_TOKEN = old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("API_TOKEN: secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Run([]string{"set", "API_TOKEN=new-secret"}); code == 0 {
		t.Fatal("set encrypted a secret without a master key")
	}
}

func TestGetRejectsMissingKeysAndInvalidArguments(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("APP_ENV = development\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("APP_ENV: string\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{}, {"APP_ENV", "EXTRA"}, {"MISSING"}} {
		if code := Run(append([]string{"get"}, args...)); code == 0 {
			t.Fatalf("get accepted invalid arguments: %v", args)
		}
	}
}
