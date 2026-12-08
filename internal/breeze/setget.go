package breeze

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
)

const setUsage = "Usage: breeze set KEY=value"
const getUsage = "Usage: breeze get KEY"

func runSet(workspace workspaceContext, args []string) int {
	if len(args) != 1 {
		if len(args) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		}
		fmt.Println(setUsage)
		return 2
	}

	key, value, err := parseSetArgument(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(setUsage)
		return 2
	}

	declarations, err := loadSchemaDeclarations(workspace)
	if err != nil {
		return commandFailure("set", err)
	}
	entry, exists := declarations[key]
	if !exists {
		return commandFailure("set", fmt.Errorf("%s is not declared in %s", key, workspace.schemaPath))
	}
	if err := validateSetting(entry, value); err != nil {
		return commandFailure("set", fmt.Errorf("%s: %w", key, err))
	}

	target, values, err := findConfigTarget(workspace, key)
	if err != nil {
		return commandFailure("set", err)
	}

	encrypted := false
	if entry.value.name == "secret" && value != "" && !strings.HasPrefix(value, encryptedValueV1) {
		masterKey, err := loadMasterKeyAt(workspace.root)
		if err != nil {
			return commandFailure("set", err)
		}
		value, err = encryptValue(masterKey, key, value)
		if err != nil {
			return commandFailure("set", fmt.Errorf("encrypting %s: %w", key, err))
		}
		encrypted = true
	}

	values[key] = value
	if err := writeConfigFile(target, values); err != nil {
		return commandFailure("set", err)
	}
	if encrypted {
		fmt.Printf("Set %s (encrypted).\n", key)
	} else {
		fmt.Printf("Set %s.\n", key)
	}
	return 0
}

func runGet(workspace workspaceContext, args []string) int {
	if len(args) != 1 {
		if len(args) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		}
		fmt.Println(getUsage)
		return 2
	}

	key := strings.TrimSpace(args[0])
	if !validKey(key) {
		fmt.Fprintf(os.Stderr, "invalid key %q\n", key)
		fmt.Println(getUsage)
		return 2
	}

	values, declarations, err := loadWorkspaceConfig(workspace)
	if err != nil {
		return commandFailure("get", err)
	}
	value, exists := values[key]
	if !exists {
		return commandFailure("get", fmt.Errorf("%s is not set", key))
	}
	if declarations[key].value.name == "secret" && strings.HasPrefix(value, encryptedValueV1) {
		masterKey, err := loadMasterKeyAt(workspace.root)
		if err != nil {
			return commandFailure("get", err)
		}
		plaintext, err := decryptValue(masterKey, key, value)
		if err != nil {
			return commandFailure("get", fmt.Errorf("decrypting %s: %w", key, err))
		}
		value = plaintext
	}
	fmt.Println(value)
	return 0
}

func parseSetArgument(arg string) (string, string, error) {
	separator := strings.IndexByte(arg, '=')
	if separator < 0 {
		return "", "", errors.New("expected KEY=value")
	}
	key := strings.TrimSpace(arg[:separator])
	if !validKey(key) {
		return "", "", fmt.Errorf("invalid key %q", key)
	}
	raw := strings.TrimSpace(arg[separator+1:])
	if len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') {
		quote := raw[0]
		content := raw[1:]
		end := closingQuote(content, quote)
		if end >= 0 && strings.TrimSpace(content[end+1:]) == "" {
			raw = unescapeQuotedValue(content[:end], quote)
		}
	}
	return key, raw, nil
}

func validateSetting(entry declaration, value string) error {
	if strings.TrimSpace(value) == "" && !entry.required {
		return nil
	}
	return validateValue(value, entry.value)
}

func loadSchemaDeclarations(workspace workspaceContext) (map[string]declaration, error) {
	data, err := os.ReadFile(workspace.schemaPath)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", workspace.schemaPath, err)
	}
	declarations, err := parseSchema(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", workspace.schemaPath, err)
	}
	return declarations, nil
}

func findConfigTarget(workspace workspaceContext, key string) (string, map[string]string, error) {
	base := workspace.configPaths[0]
	target := base
	var targetValues map[string]string

	for _, path := range workspace.configPaths {
		values, err := readConfigValuesOptional(path)
		if err != nil {
			return "", nil, err
		}
		if _, exists := values[key]; exists {
			target = path
			targetValues = values
		}
	}
	if targetValues != nil {
		return target, targetValues, nil
	}

	values, err := readConfigValuesOptional(base)
	if err != nil {
		return "", nil, err
	}
	return base, values, nil
}

func readConfigValuesOptional(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	values, err := Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return values, nil
}

func writeConfigFile(path string, values map[string]string) error {
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("checking %s: %w", path, err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			return fmt.Errorf("creating %s: %w", path, err)
		}
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return writeConfig(path, values)
}
