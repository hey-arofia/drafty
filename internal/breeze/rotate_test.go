package breeze

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateKeyReencryptsAllWorkspaceSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	oldKey := []byte(strings.Repeat("a", aes256KeySize))
	if err := os.WriteFile(filepath.Join(dir, masterKeyFile), oldKey, 0o600); err != nil {
		t.Fatal(err)
	}
	baseSecret, err := encryptValue(oldKey, "API_TOKEN", "base-secret")
	if err != nil {
		t.Fatal(err)
	}
	overlaySecret, err := encryptValue(oldKey, "DB_PASSWORD", "overlay-secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("APP_ENV = base\nAPI_TOKEN = "+baseSecret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.staging"), []byte("DB_PASSWORD = "+overlaySecret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte("APP_ENV: string\nAPI_TOKEN: secret\nDB_PASSWORD: secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".drafty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".drafty", "config.json"), []byte("{\n  \"latest_id\": 0,\n  \"current_timeline\": \"staging\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"rotate-key"})
	})
	if code != 0 {
		t.Fatalf("rotate-key exited with code %d: %s", code, output)
	}
	if !strings.Contains(output, "Rotated 2 secret value(s) across 2 file(s).") {
		t.Fatalf("unexpected rotate-key output %q", output)
	}

	newKey, err := os.ReadFile(filepath.Join(dir, masterKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(newKey) != aes256KeySize {
		t.Fatalf("new key has %d bytes, want %d", len(newKey), aes256KeySize)
	}
	if bytes.Equal(newKey, oldKey) {
		t.Fatal("rotate-key reused the old key")
	}

	tests := []struct {
		path string
		key  string
		want string
	}{
		{path: ".breeze", key: "API_TOKEN", want: "base-secret"},
		{path: ".breeze.staging", key: "DB_PASSWORD", want: "overlay-secret"},
	}
	for _, test := range tests {
		data, err := os.ReadFile(filepath.Join(dir, test.path))
		if err != nil {
			t.Fatal(err)
		}
		values, err := Parse(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		value := values[test.key]
		if !strings.HasPrefix(value, encryptedValueV1) {
			t.Fatalf("%s %s was not encrypted: %q", test.path, test.key, value)
		}
		plaintext, err := decryptValue(newKey, test.key, value)
		if err != nil {
			t.Fatalf("decrypting %s %s with the new key: %v", test.path, test.key, err)
		}
		if plaintext != test.want {
			t.Fatalf("%s %s = %q, want %q", test.path, test.key, plaintext, test.want)
		}
		if _, err := decryptValue(oldKey, test.key, value); err == nil {
			t.Fatalf("%s %s still decrypts with the old key", test.path, test.key)
		}
	}

	for _, path := range []string{".breeze", ".breeze.staging"} {
		data, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "base-secret") || strings.Contains(string(data), "overlay-secret") {
			t.Fatalf("%s contains a plaintext secret", path)
		}
	}
}

func TestRotateKeyWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	oldKey := []byte(strings.Repeat("b", aes256KeySize))
	if err := os.WriteFile(filepath.Join(dir, masterKeyFile), oldKey, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("APP_ENV = development\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"rotate-key"})
	})
	if code != 0 {
		t.Fatalf("rotate-key exited with code %d: %s", code, output)
	}
	if !strings.Contains(output, "no encrypted values were present") {
		t.Fatalf("unexpected rotate-key output %q", output)
	}
	newKey, err := os.ReadFile(filepath.Join(dir, masterKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(newKey, oldKey) {
		t.Fatal("rotate-key reused the old key")
	}
}

func TestRotateKeyRejectsEnvironmentKey(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	t.Setenv(masterKeyEnv, strings.Repeat("c", aes256KeySize))

	if code := Run([]string{"rotate-key"}); code == 0 {
		t.Fatal("rotate-key succeeded while BREEZE_MASTER_KEY was set")
	}
}
