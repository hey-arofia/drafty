package breeze

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
)

type valueType struct {
	name    string
	options []string
}

type declaration struct {
	key      string
	value    valueType
	required bool
	defaultV *string
}

func parseSchema(input io.Reader) (map[string]declaration, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, fmt.Errorf("reading schema: %w", err)
	}

	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	declarations := make(map[string]declaration)
	for lineIndex, rawLine := range lines {
		lineNumber := lineIndex + 1
		line := strings.TrimSpace(stripSchemaComment(rawLine))
		if line == "" {
			continue
		}

		separator := strings.IndexByte(line, ':')
		if separator < 0 {
			return nil, fmt.Errorf("line %d: expected KEY: type", lineNumber)
		}
		key := strings.TrimSpace(line[:separator])
		required := true
		if strings.HasSuffix(key, "?") {
			required = false
			key = strings.TrimSpace(strings.TrimSuffix(key, "?"))
		}
		if !validKey(key) {
			return nil, fmt.Errorf("line %d: invalid key %q", lineNumber, key)
		}
		if _, exists := declarations[key]; exists {
			return nil, fmt.Errorf("line %d: duplicate declaration for %s", lineNumber, key)
		}

		typeExpression, defaultExpression, hasDefault := splitSchemaDefault(strings.TrimSpace(line[separator+1:]))
		typeExpression = strings.TrimSpace(typeExpression)
		if strings.HasSuffix(typeExpression, "?") {
			required = false
			typeExpression = strings.TrimSpace(strings.TrimSuffix(typeExpression, "?"))
		}
		parsedType, err := parseValueType(typeExpression)
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", lineNumber, key, err)
		}

		var defaultValue *string
		if hasDefault {
			value, err := parseSchemaScalar(defaultExpression)
			if err != nil {
				return nil, fmt.Errorf("line %d: %s default: %w", lineNumber, key, err)
			}
			if !(strings.TrimSpace(value) == "" && !required) {
				if err := validateValue(value, parsedType); err != nil {
					return nil, fmt.Errorf("line %d: invalid default for %s: %w", lineNumber, key, err)
				}
			}
			defaultValue = &value
		}

		declarations[key] = declaration{
			key:      key,
			value:    parsedType,
			required: required,
			defaultV: defaultValue,
		}
	}
	return declarations, nil
}

func Check(configPath, schemaPath string) error {
	values, declarations, err := loadConfigAndSchema(configPath, schemaPath)
	if err != nil {
		return err
	}
	return validateValues(values, declarations)
}

func loadConfigAndSchema(configPath, schemaPath string) (map[string]string, map[string]declaration, error) {
	configData, err := readBreezeFile(configPath)
	if err != nil {
		return nil, nil, err
	}
	values, err := Parse(strings.NewReader(configData))
	if err != nil {
		return nil, nil, fmt.Errorf("parsing %s: %w", configPath, err)
	}

	schemaData, err := readBreezeFile(schemaPath)
	if err != nil {
		return nil, nil, err
	}
	declarations, err := parseSchema(strings.NewReader(schemaData))
	if err != nil {
		return nil, nil, fmt.Errorf("parsing %s: %w", schemaPath, err)
	}
	return values, declarations, nil
}

func readBreezeFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	return string(data), nil
}

func validateValues(values map[string]string, declarations map[string]declaration) error {
	var failures []string
	valueKeys := make([]string, 0, len(values))
	for key := range values {
		valueKeys = append(valueKeys, key)
	}
	sort.Strings(valueKeys)
	for _, key := range valueKeys {
		if _, exists := declarations[key]; !exists {
			failures = append(failures, fmt.Sprintf("%s: not declared in .breeze.schema", key))
		}
	}

	declarationKeys := make([]string, 0, len(declarations))
	for key := range declarations {
		declarationKeys = append(declarationKeys, key)
	}
	sort.Strings(declarationKeys)
	for _, key := range declarationKeys {
		entry := declarations[key]
		value, exists := values[key]
		if !exists {
			if entry.required && entry.defaultV == nil {
				failures = append(failures, fmt.Sprintf("%s: required key is missing", key))
			}
			continue
		}
		if strings.TrimSpace(value) == "" && !entry.required {
			continue
		}
		if err := validateValue(value, entry.value); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", key, err))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(failures, "\n"))
}

func validateValue(value string, kind valueType) error {
	switch kind.name {
	case "string", "secret":
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("must not be empty")
		}
	case "int":
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("must be a valid integer")
		}
	case "bool":
		if _, err := strconv.ParseBool(value); err != nil {
			return fmt.Errorf("must be a valid boolean")
		}
	case "url":
		parsed, err := url.ParseRequestURI(value)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return fmt.Errorf("must be a valid URL with a scheme and host")
		}
	default:
		for _, option := range kind.options {
			if value == option {
				return nil
			}
		}
		return fmt.Errorf("must be one of: %s", strings.Join(kind.options, ", "))
	}
	return nil
}

func parseValueType(expression string) (valueType, error) {
	parts, isEnum, err := splitEnumOptions(expression)
	if err != nil {
		return valueType{}, err
	}
	if isEnum {
		return valueType{name: "enum", options: parts}, nil
	}
	switch expression {
	case "string", "int", "bool", "url", "secret":
		return valueType{name: expression}, nil
	default:
		return valueType{}, fmt.Errorf("unsupported type %q", expression)
	}
}

func splitEnumOptions(expression string) ([]string, bool, error) {
	var parts []string
	start := 0
	var quote byte
	escaped := false
	hasPipe := false
	for i := 0; i < len(expression); i++ {
		char := expression[i]
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			}
			continue
		}
		if char == '"' || char == '\'' {
			quote = char
			continue
		}
		if char == '|' {
			hasPipe = true
			part, err := parseEnumOption(expression[start:i])
			if err != nil {
				return nil, true, err
			}
			parts = append(parts, part)
			start = i + 1
		}
	}
	if quote != 0 {
		return nil, hasPipe, fmt.Errorf("unterminated enum value")
	}
	if !hasPipe {
		return nil, false, nil
	}
	part, err := parseEnumOption(expression[start:])
	if err != nil {
		return nil, true, err
	}
	parts = append(parts, part)
	return parts, true, nil
}

func parseEnumOption(expression string) (string, error) {
	value, err := parseSchemaScalar(expression)
	if err != nil {
		return "", fmt.Errorf("invalid enum value: %w", err)
	}
	return value, nil
}

func parseSchemaScalar(expression string) (string, error) {
	expression = strings.TrimSpace(expression)
	if expression == "" {
		return "", nil
	}
	if expression[0] != '"' && expression[0] != '\'' {
		return expression, nil
	}
	end := closingQuote(expression[1:], expression[0])
	if end < 0 {
		return "", fmt.Errorf("unterminated quoted value")
	}
	if strings.TrimSpace(expression[end+2:]) != "" {
		return "", fmt.Errorf("unexpected content after quoted value")
	}
	return expression[1 : end+1], nil
}

func splitSchemaDefault(expression string) (string, string, bool) {
	var quote byte
	escaped := false
	for i := 0; i < len(expression); i++ {
		char := expression[i]
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			}
			continue
		}
		if char == '"' || char == '\'' {
			quote = char
			continue
		}
		if char == '=' {
			return expression[:i], expression[i+1:], true
		}
	}
	return expression, "", false
}

func stripSchemaComment(line string) string {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		char := line[i]
		if escaped {
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if char == quote {
				quote = 0
			}
			continue
		}
		if char == '"' || char == '\'' {
			quote = char
			continue
		}
		if char == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return line[:i]
		}
	}
	return line
}
