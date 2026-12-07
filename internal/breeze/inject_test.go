package breeze

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestRunChildHelper(t *testing.T) {
	if os.Getenv("BREEZE_CHILD_HELPER") != "1" {
		return
	}
	if exitText := os.Getenv("BREEZE_CHILD_EXIT"); exitText != "" {
		exitCode, err := strconv.Atoi(exitText)
		if err != nil {
			os.Exit(125)
		}
		os.Exit(exitCode)
	}
	fmt.Printf(
		"CHILD_ENV|%s|%s|%s|%s|%s\n",
		os.Getenv("API_TOKEN"),
		os.Getenv("PORT"),
		os.Getenv("APP_ENV"),
		os.Getenv("PARENT_SETTING"),
		os.Getenv(masterKeyEnv),
	)
}

func TestRunInjectsDecryptedValuesWithoutWritingPlaintext(t *testing.T) {
	t.Chdir(t.TempDir())
	key := []byte(strings.Repeat("d", aes256KeySize))
	t.Setenv(masterKeyEnv, fmt.Sprintf("%x", key))
	t.Setenv("BREEZE_CHILD_HELPER", "1")
	t.Setenv("PORT", "9090")
	t.Setenv("PARENT_SETTING", "from-parent")

	plaintext := "in-memory-secret"
	encrypted, err := encryptValue(key, "API_TOKEN", plaintext)
	if err != nil {
		t.Fatal(err)
	}
	config := "API_TOKEN = " + encrypted + "\nPORT = 8080\nAPP_ENV = development\n"
	if err := os.WriteFile(".breeze", []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".breeze.schema", []byte(
		"API_TOKEN: secret\nPORT: int\nAPP_ENV: string\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(".breeze")
	if err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"run", "--", os.Args[0], "-test.run=^TestRunChildHelper$"})
	})
	if code != 0 {
		t.Fatalf("breeze run exited with code %d: %s", code, output)
	}
	for _, expected := range []string{
		"CHILD_ENV|" + plaintext + "|9090|development|from-parent|\n",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("child output %q does not contain %q", output, expected)
		}
	}
	after, err := os.ReadFile(".breeze")
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("breeze run changed .breeze on disk")
	}
	if strings.Contains(string(after), plaintext) {
		t.Fatal("plaintext secret was written to .breeze")
	}
}

func TestRunReturnsChildExitCode(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BREEZE_CHILD_HELPER", "1")
	t.Setenv("BREEZE_CHILD_EXIT", "23")
	if err := os.WriteFile(".breeze", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".breeze.schema", nil, 0o644); err != nil {
		t.Fatal(err)
	}

	code := Run([]string{"run", "--", os.Args[0], "-test.run=^TestRunChildHelper$"})
	if code != 23 {
		t.Fatalf("breeze run returned %d, want child exit code 23", code)
	}
}

func captureRunOutput(t *testing.T, run func() int) (int, string) {
	t.Helper()

	original := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating output pipe: %v", err)
	}
	os.Stdout = writer
	code := run()
	if err := writer.Close(); err != nil {
		t.Fatalf("closing output pipe: %v", err)
	}
	os.Stdout = original

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading output pipe: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("closing output reader: %v", err)
	}
	return code, string(output)
}
