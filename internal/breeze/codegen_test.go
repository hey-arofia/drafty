package breeze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codegenSchema = "APP_ENV: string\nPORT: int\nENABLED: bool\nDATABASE_URL: url\nAPI_TOKEN: secret\n"

func TestCodegenTypeScript(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte(codegenSchema), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"codegen", "--lang", "ts"})
	})
	if code != 0 {
		t.Fatalf("codegen ts exited with code %d: %s", code, output)
	}
	for _, want := range []string{
		"export interface EnvConfig",
		"APP_ENV: string;",
		"PORT: number;",
		"ENABLED: boolean;",
		"DATABASE_URL: string;",
		"API_TOKEN: string;",
		"export function loadEnv",
		"Number.parseInt(source.PORT",
		"source.ENABLED ?? \"false\"",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("TypeScript output does not contain %q:\n%s", want, output)
		}
	}
}

func TestCodegenGo(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte(codegenSchema), 0o644); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(dir, "config.go")
	code, output := captureRunOutput(t, func() int {
		return Run([]string{"codegen", "--lang=go", "--package", "config", "--out", outputPath})
	})
	if code != 0 {
		t.Fatalf("codegen go exited with code %d: %s", code, output)
	}
	if !strings.HasPrefix(output, "Wrote ") || !strings.HasSuffix(strings.TrimSpace(output), "config.go.") {
		t.Fatalf("unexpected codegen output %q", output)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	generated := string(data)
	for _, want := range []string{
		"package config",
		"import \"net/url\"",
		"type Config struct",
		"AppEnv string",
		"Port int",
		"Enabled bool",
		"DatabaseUrl *url.URL",
		"ApiToken string",
	} {
		if !strings.Contains(generated, want) {
			t.Fatalf("Go output does not contain %q:\n%s", want, generated)
		}
	}
}

func TestCodegenPython(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte(codegenSchema), 0o644); err != nil {
		t.Fatal(err)
	}

	code, output := captureRunOutput(t, func() int {
		return Run([]string{"codegen", "--lang", "py"})
	})
	if code != 0 {
		t.Fatalf("codegen py exited with code %d: %s", code, output)
	}
	for _, want := range []string{
		"from typing import TypedDict",
		"class EnvConfig(TypedDict):",
		"APP_ENV: str",
		"PORT: int",
		"ENABLED: bool",
		"DATABASE_URL: str",
		"def load_env(source: dict[str, str]) -> EnvConfig:",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("Python output does not contain %q:\n%s", want, output)
		}
	}
}

func TestCodegenRejectsInvalidArguments(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	clearEnvironment(t, "BREEZE_WORKSPACE")
	if err := os.WriteFile(filepath.Join(dir, ".breeze.schema"), []byte(codegenSchema), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := [][]string{
		{},
		{"--lang", "rust"},
		{"--lang"},
		{"--lang", "go", "--package", "func"},
		{"--lang", "ts", "--missing"},
	}
	for _, args := range tests {
		if code := Run(append([]string{"codegen"}, args...)); code == 0 {
			t.Fatalf("codegen accepted invalid arguments: %v", args)
		}
	}
}
