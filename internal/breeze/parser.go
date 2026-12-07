package breeze

import (
	"fmt"
	"io"
	"strings"
)

func Parse(input io.Reader) (map[string]string, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, fmt.Errorf("reading input: %w", err)
	}

	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	values := make(map[string]string)
	for i := 0; i < len(lines); i++ {
		lineNumber := i + 1
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		separator := strings.IndexByte(line, '=')
		if separator < 0 {
			return nil, fmt.Errorf("line %d: expected KEY = value", lineNumber)
		}
		key := strings.TrimSpace(line[:separator])
		if !validKey(key) {
			return nil, fmt.Errorf("line %d: invalid key %q", lineNumber, key)
		}

		rawValue := strings.TrimSpace(line[separator+1:])
		value := ""
		if len(rawValue) > 0 && (rawValue[0] == '"' || rawValue[0] == '\'') {
			quote := rawValue[0]
			content := rawValue[1:]
			end := closingQuote(content, quote)
			for end < 0 && i+1 < len(lines) {
				i++
				content += "\n" + lines[i]
				end = closingQuote(content, quote)
			}
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated quoted value", lineNumber)
			}
			value = unescapeQuotedValue(content[:end], quote)
			trailing := strings.TrimSpace(content[end+1:])
			if trailing != "" && !strings.HasPrefix(trailing, "#") {
				return nil, fmt.Errorf("line %d: unexpected content after quoted value", lineNumber)
			}
		} else {
			value = strings.TrimSpace(stripInlineComment(rawValue))
		}
		values[key] = value
	}
	return values, nil
}

func validKey(key string) bool {
	if key == "" {
		return false
	}
	for i, char := range key {
		if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || char == '_' ||
			(i > 0 && char >= '0' && char <= '9') {
			continue
		}
		return false
	}
	return true
}

func closingQuote(value string, quote byte) int {
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == quote {
			return i
		}
	}
	return -1
}

func unescapeQuotedValue(value string, quote byte) string {
	var result strings.Builder
	result.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) && (value[i+1] == quote || value[i+1] == '\\') {
			i++
		}
		result.WriteByte(value[i])
	}
	return result.String()
}

func stripInlineComment(value string) string {
	for i := 0; i < len(value); i++ {
		if value[i] == '#' && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
			return value[:i]
		}
	}
	return value
}
