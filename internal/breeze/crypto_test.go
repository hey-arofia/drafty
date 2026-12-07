package breeze

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeygenCreatesProtectedKeyAndIgnoreEntries(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir(".drafty", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(".drafty", ".draftignore"), []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Keygen(); err != nil {
		t.Fatalf("Keygen returned an error: %v", err)
	}
	key, err := os.ReadFile(masterKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != aes256KeySize {
		t.Fatalf("generated key has %d bytes, want %d", len(key), aes256KeySize)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(masterKeyFile)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("key file permissions = %o, want 600", info.Mode().Perm())
		}
	}
	for _, path := range []string{".gitignore", filepath.Join(".drafty", ".draftignore")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), masterKeyFile) {
			t.Errorf("%s does not ignore %s", path, masterKeyFile)
		}
	}
}

func TestKeygenUsesEnvironmentKeyWithoutWritingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(masterKeyEnv, strings.Repeat("a", aes256KeySize*2))

	if err := Keygen(); err != nil {
		t.Fatalf("Keygen returned an error: %v", err)
	}
	if _, err := os.Stat(masterKeyFile); !os.IsNotExist(err) {
		t.Fatalf("key file exists when using %s", masterKeyEnv)
	}
	if _, err := os.Stat(".gitignore"); err != nil {
		t.Fatalf("key file is not protected by a new .gitignore: %v", err)
	}
}

func TestParseEnvironmentKeyAcceptsHexBase64AndRaw(t *testing.T) {
	want := []byte(strings.Repeat("k", aes256KeySize))
	tests := []struct {
		name  string
		value string
	}{
		{name: "hex", value: hex.EncodeToString(want)},
		{name: "base64", value: base64.StdEncoding.EncodeToString(want)},
		{name: "raw", value: string(want)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseEnvironmentKey(test.value)
			if err != nil {
				t.Fatalf("parseEnvironmentKey returned an error: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("parsed key differs from input key")
			}
		})
	}
}

func TestEncryptDecryptOnlySecretValues(t *testing.T) {
	t.Chdir(t.TempDir())
	key := []byte(strings.Repeat("b", aes256KeySize))
	t.Setenv(masterKeyEnv, hex.EncodeToString(key))
	secret := "first line\nsecond line with \"quotes\", \\slashes, and # data"
	values := map[string]string{
		"API_TOKEN": secret,
		"PORT":      "8080",
		"APP_ENV":   "production",
	}
	var config strings.Builder
	for name, value := range values {
		config.WriteString(name + " = " + formatConfigValue(value) + "\n")
	}
	if err := os.WriteFile(".breeze", []byte(config.String()), 0o644); err != nil {
		t.Fatalf("writing config: %v", err)
	}
	if err := os.WriteFile(".breeze.schema", []byte(
		"API_TOKEN: secret\nPORT: int\nAPP_ENV: string\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := Encrypt()
	if err != nil {
		t.Fatalf("Encrypt returned an error: %v", err)
	}
	if changed != 1 {
		t.Fatalf("Encrypt changed %d values, want 1", changed)
	}
	encrypted, err := readBreezeFile(".breeze")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(strings.NewReader(encrypted))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(parsed["API_TOKEN"], encryptedValueV1) {
		t.Fatalf("API_TOKEN is not encrypted: %q", parsed["API_TOKEN"])
	}
	if parsed["PORT"] != values["PORT"] || parsed["APP_ENV"] != values["APP_ENV"] {
		t.Fatalf("non-secret values changed: %#v", parsed)
	}

	changed, err = Encrypt()
	if err != nil {
		t.Fatalf("second Encrypt returned an error: %v", err)
	}
	if changed != 0 {
		t.Fatalf("second Encrypt changed %d values, want 0", changed)
	}

	changed, err = Decrypt()
	if err != nil {
		t.Fatalf("Decrypt returned an error: %v", err)
	}
	if changed != 1 {
		t.Fatalf("Decrypt changed %d values, want 1", changed)
	}
	decrypted, err := readBreezeFile(".breeze")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = Parse(strings.NewReader(decrypted))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range values {
		if parsed[key] != want {
			t.Errorf("%s = %q, want %q", key, parsed[key], want)
		}
	}
}

func TestDecryptRejectsTamperedCiphertextWithoutWriting(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(masterKeyEnv, strings.Repeat("c", aes256KeySize))
	if err := os.WriteFile(".breeze", []byte("TOKEN = secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".breeze.schema", []byte("TOKEN: secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Encrypt(); err != nil {
		t.Fatalf("Encrypt returned an error: %v", err)
	}

	values, err := Parse(strings.NewReader(mustReadFile(t, ".breeze")))
	if err != nil {
		t.Fatal(err)
	}
	encrypted := values["TOKEN"]
	index := len(encryptedValueV1)
	if encrypted[index] == 'A' {
		encrypted = encrypted[:index] + "B" + encrypted[index+1:]
	} else {
		encrypted = encrypted[:index] + "A" + encrypted[index+1:]
	}
	values["TOKEN"] = encrypted
	if err := writeConfig(".breeze", values); err != nil {
		t.Fatal(err)
	}
	before := mustReadFile(t, ".breeze")
	if _, err := Decrypt(); err == nil {
		t.Fatal("Decrypt accepted tampered ciphertext")
	}
	after := mustReadFile(t, ".breeze")
	if after != before {
		t.Fatal("Decrypt modified .breeze after authentication failure")
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
