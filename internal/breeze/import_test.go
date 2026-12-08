package breeze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportInfersTypesAndSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	source := "# local values\nexport APP_ENV=\"development\"\nPORT=8080\nENABLED=true\nDATABASE_URL=postgres://user:pass@localhost:5432/db\nAPI_TOKEN='supersecret'\nEMPTY=\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"import", ".env"})
	})
	if code != 0 {
		t.Fatalf("import exited with code %d: %s", code, output)
	}
	for _, want := range []string{"Imported 6 variable(s) from .env.", "Detected 1 secret(s)"} {
		if !strings.Contains(output, want) {
			t.Fatalf("import output %q does not contain %q", output, want)
		}
	}

	schemaData, err := os.ReadFile(filepath.Join(dir, ".breeze.schema"))
	if err != nil {
		t.Fatal(err)
	}
	schema := string(schemaData)
	for _, want := range []string{
		"API_TOKEN: secret",
		"APP_ENV: string",
		"DATABASE_URL: url",
		"EMPTY?: string",
		"ENABLED: bool",
		"PORT: int",
	} {
		if !strings.Contains(schema, want) {
			t.Fatalf("schema %q does not contain %q", schema, want)
		}
	}

	configData, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	config := string(configData)
	for _, want := range []string{
		"API_TOKEN = supersecret",
		"APP_ENV = development",
		"DATABASE_URL = postgres://user:pass@localhost:5432/db",
		"EMPTY = \"\"",
		"ENABLED = true",
		"PORT = 8080",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config %q does not contain %q", config, want)
		}
	}

	values, declarations, err := loadConfigAndSchema(filepath.Join(dir, ".breeze"), filepath.Join(dir, ".breeze.schema"))
	if err != nil {
		t.Fatalf("loading imported configuration: %v", err)
	}
	if err := validateValues(values, declarations); err != nil {
		t.Fatalf("imported configuration failed validation: %v", err)
	}
}

func TestImportEncryptsSecretsWhenRequested(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("API_TOKEN=supersecret\nAPP_ENV=production\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"import", "--encrypt"})
	})
	if code != 0 {
		t.Fatalf("import --encrypt exited with code %d: %s", code, output)
	}
	if !strings.Contains(output, "Generated .breeze.key.") || !strings.Contains(output, "Encrypted 1 secret value(s).") {
		t.Fatalf("unexpected import output %q", output)
	}

	key, err := os.ReadFile(filepath.Join(dir, masterKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != aes256KeySize {
		t.Fatalf("generated key has %d bytes, want %d", len(key), aes256KeySize)
	}

	configData, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(configData), "supersecret") {
		t.Fatal("import wrote a plaintext secret")
	}
	if !strings.Contains(string(configData), encryptedValueV1) {
		t.Fatalf("import did not write ciphertext: %s", configData)
	}

	values, declarations, err := loadConfigAndSchema(filepath.Join(dir, ".breeze"), filepath.Join(dir, ".breeze.schema"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptSecretValuesAt(values, declarations, dir); err != nil {
		t.Fatalf("decrypting imported secrets: %v", err)
	}
	if values["API_TOKEN"] != "supersecret" {
		t.Fatalf("decrypted API_TOKEN = %q, want supersecret", values["API_TOKEN"])
	}
}

func TestImportDoesNotCreateKeyBeforeOverwriteCheck(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("KEEP = yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("API_TOKEN=supersecret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Run([]string{"import", "--encrypt"}); code == 0 {
		t.Fatal("import replaced an existing .breeze without --force")
	}
	if _, err := os.Stat(filepath.Join(dir, masterKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("import created %s before the overwrite check: %v", masterKeyFile, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "KEEP = yes\n" {
		t.Fatalf("import modified .breeze despite failing: %q", data)
	}
}

func TestImportRequiresForceToReplaceFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	clearEnvironment(t, masterKeyEnv)

	if err := os.WriteFile(filepath.Join(dir, ".breeze"), []byte("KEEP = yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("NEW = value\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Run([]string{"import", ".env"}); code == 0 {
		t.Fatal("import replaced an existing .breeze without --force")
	}
	code, output := captureRunOutput(t, func() int {
		return Run([]string{"import", ".env", "--force"})
	})
	if code != 0 {
		t.Fatalf("import --force exited with code %d: %s", code, output)
	}
	configData, err := os.ReadFile(filepath.Join(dir, ".breeze"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(configData), "KEEP") || !strings.Contains(string(configData), "NEW = value") {
		t.Fatalf("import --force did not replace .breeze: %s", configData)
	}
}
