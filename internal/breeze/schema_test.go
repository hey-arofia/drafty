package breeze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSchemaSupportsTypesDefaultsAndEnums(t *testing.T) {
	input := `APP_ENV: string
PORT: int = -1
ENABLED: bool = false
DATABASE_URL: url
API_TOKEN: secret
NODE_ENV: "dev" | "staging" | "prod" = "dev"
OPTIONAL_A?: string
OPTIONAL_B: int?
OPTIONAL_EMPTY?: string = ""
`

	schema, err := parseSchema(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parseSchema returned an error: %v", err)
	}
	if len(schema) != 9 {
		t.Fatalf("parseSchema returned %d declarations, want 9", len(schema))
	}
	if schema["APP_ENV"].value.name != "string" || !schema["APP_ENV"].required {
		t.Fatalf("unexpected APP_ENV declaration: %+v", schema["APP_ENV"])
	}
	if schema["PORT"].defaultV == nil || *schema["PORT"].defaultV != "-1" {
		t.Fatalf("unexpected PORT default: %+v", schema["PORT"])
	}
	if schema["OPTIONAL_A"].required || schema["OPTIONAL_B"].required {
		t.Fatal("optional declarations were marked required")
	}
	enum := schema["NODE_ENV"]
	if enum.value.name != "enum" || len(enum.value.options) != 3 || enum.defaultV == nil || *enum.defaultV != "dev" {
		t.Fatalf("unexpected enum declaration: %+v", enum)
	}
	if schema["OPTIONAL_EMPTY"].defaultV == nil || *schema["OPTIONAL_EMPTY"].defaultV != "" {
		t.Fatalf("unexpected optional empty default: %+v", schema["OPTIONAL_EMPTY"])
	}
}

func TestParseSchemaRejectsInvalidDeclarations(t *testing.T) {
	for _, input := range []string{
		"MISSING_TYPE\n",
		"BAD NAME: string\n",
		"VALUE: unsupported\n",
		"PORT: int = not-an-int\n",
		"FLAG: bool = sometimes\n",
		"ENDPOINT: url = /relative/path\n",
		"MODE: \"dev\" | \"prod\" = \"test\"\n",
		"VALUE: string\nVALUE: int\n",
	} {
		if _, err := parseSchema(strings.NewReader(input)); err == nil {
			t.Errorf("parseSchema(%q) succeeded, want an error", input)
		}
	}
}

func TestValidateValuesChecksRequiredOptionalDefaultsAndTypes(t *testing.T) {
	schema, err := parseSchema(strings.NewReader(
		"NAME: string\n" +
			"PORT: int = 8080\n" +
			"FLAG?: bool\n" +
			"ENDPOINT: url\n" +
			"SECRET: secret\n" +
			"MODE: \"dev\" | \"prod\"\n",
	))
	if err != nil {
		t.Fatalf("parseSchema returned an error: %v", err)
	}

	valid := map[string]string{
		"NAME":     "drafty",
		"ENDPOINT": "https://db.local:5432",
		"SECRET":   "sk_live",
		"MODE":     "prod",
	}
	if err := validateValues(valid, schema); err != nil {
		t.Fatalf("validateValues rejected valid values with an optional key and default: %v", err)
	}

	invalid := map[string]string{
		"NAME":     "drafty",
		"PORT":     "eight",
		"FLAG":     "sometimes",
		"ENDPOINT": "/relative/path",
		"SECRET":   "",
		"MODE":     "test",
		"EXTRA":    "value",
	}
	err = validateValues(invalid, schema)
	if err == nil {
		t.Fatal("validateValues accepted invalid values")
	}
	for _, want := range []string{
		"PORT: must be a valid integer",
		"FLAG: must be a valid boolean",
		"ENDPOINT: must be a valid URL",
		"SECRET: must not be empty",
		"MODE: must be one of",
		"EXTRA: not declared",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("validation error %q does not contain %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "value") {
		t.Fatal("validation error exposed a configured value")
	}
}

func TestValidateValuesRejectsMissingRequiredKey(t *testing.T) {
	schema, err := parseSchema(strings.NewReader("REQUIRED: string\nOPTIONAL?: string\n"))
	if err != nil {
		t.Fatalf("parseSchema returned an error: %v", err)
	}
	if err := validateValues(map[string]string{}, schema); err == nil || !strings.Contains(err.Error(), "REQUIRED: required key is missing") {
		t.Fatalf("validateValues error = %v, want missing required key", err)
	}
}

func TestCheckReadsConfigAndSchemaFiles(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, ".breeze")
	schemaPath := filepath.Join(dir, ".breeze.schema")
	if err := os.WriteFile(configPath, []byte("PORT = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schemaPath, []byte("PORT: int = 9000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Check(configPath, schemaPath); err != nil {
		t.Fatalf("Check returned an error for valid config: %v", err)
	}

	if err := os.WriteFile(configPath, []byte("PORT = invalid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Check(configPath, schemaPath); err == nil || !strings.Contains(err.Error(), "PORT: must be a valid integer") {
		t.Fatalf("Check error = %v, want invalid integer", err)
	}
}
