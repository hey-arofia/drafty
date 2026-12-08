package breeze

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const codegenUsage = "Usage: breeze codegen --lang <ts|go|py> [--out <path>] [--package <name>]"

type codegenOptions struct {
	lang string
	out  string
	pkg  string
}

func runCodegen(workspace workspaceContext, args []string) int {
	options, err := parseCodegenArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(codegenUsage)
		return 2
	}

	declarations, err := loadSchemaDeclarations(workspace)
	if err != nil {
		return commandFailure("codegen", err)
	}
	content, err := generateCode(options.lang, options.pkg, declarations)
	if err != nil {
		return commandFailure("codegen", err)
	}

	if options.out == "" {
		if _, err := os.Stdout.WriteString(content); err != nil {
			return commandFailure("codegen", err)
		}
		return 0
	}
	if dir := filepath.Dir(options.out); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return commandFailure("codegen", err)
		}
	}
	if err := os.WriteFile(options.out, []byte(content), 0o644); err != nil {
		return commandFailure("codegen", err)
	}
	fmt.Printf("Wrote %s.\n", options.out)
	return 0
}

func parseCodegenArgs(args []string) (codegenOptions, error) {
	options := codegenOptions{pkg: "config"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--lang" || arg == "-l":
			if i+1 >= len(args) {
				return codegenOptions{}, fmt.Errorf("missing value for %s", arg)
			}
			i++
			options.lang = args[i]
		case strings.HasPrefix(arg, "--lang="):
			options.lang = strings.TrimPrefix(arg, "--lang=")
		case strings.HasPrefix(arg, "-l="):
			options.lang = strings.TrimPrefix(arg, "-l=")
		case arg == "--out" || arg == "-o":
			if i+1 >= len(args) {
				return codegenOptions{}, fmt.Errorf("missing value for %s", arg)
			}
			i++
			options.out = args[i]
		case strings.HasPrefix(arg, "--out="):
			options.out = strings.TrimPrefix(arg, "--out=")
		case strings.HasPrefix(arg, "-o="):
			options.out = strings.TrimPrefix(arg, "-o=")
		case arg == "--package":
			if i+1 >= len(args) {
				return codegenOptions{}, fmt.Errorf("missing value for %s", arg)
			}
			i++
			options.pkg = args[i]
		case strings.HasPrefix(arg, "--package="):
			options.pkg = strings.TrimPrefix(arg, "--package=")
		default:
			return codegenOptions{}, fmt.Errorf("unexpected argument: %s", arg)
		}
	}

	switch options.lang {
	case "ts", "go", "py":
	default:
		return codegenOptions{}, fmt.Errorf("unsupported language %q: use ts, go, or py", options.lang)
	}
	if options.out != "" && strings.TrimSpace(options.out) == "" {
		return codegenOptions{}, fmt.Errorf("output path cannot be blank")
	}
	if options.lang == "go" {
		if err := validPackageName(options.pkg); err != nil {
			return codegenOptions{}, err
		}
	}
	return options, nil
}

func generateCode(lang, pkg string, declarations map[string]declaration) (string, error) {
	keys := make([]string, 0, len(declarations))
	for key := range declarations {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	switch lang {
	case "ts":
		return generateTypeScript(keys, declarations), nil
	case "go":
		return generateGo(pkg, keys, declarations)
	case "py":
		return generatePython(keys, declarations), nil
	}
	return "", fmt.Errorf("unsupported language %q", lang)
}

func generateTypeScript(keys []string, declarations map[string]declaration) string {
	var builder strings.Builder
	builder.WriteString("export interface EnvConfig {\n")
	for _, key := range keys {
		fmt.Fprintf(&builder, "  %s: %s;\n", key, typeScriptType(declarations[key].value.name))
	}
	builder.WriteString("}\n\n")
	builder.WriteString("export function loadEnv(source: Record<string, string | undefined>): EnvConfig {\n")
	builder.WriteString("  return {\n")
	for _, key := range keys {
		fmt.Fprintf(&builder, "    %s: %s,\n", key, typeScriptExpression(key, declarations[key].value.name))
	}
	builder.WriteString("  };\n")
	builder.WriteString("}\n")
	return builder.String()
}

func generateGo(pkg string, keys []string, declarations map[string]declaration) (string, error) {
	type goField struct {
		name string
		typ  string
	}
	fields := make([]goField, 0, len(keys))
	used := make(map[string]string, len(keys))
	needsURL := false
	for _, key := range keys {
		name := goFieldName(key)
		if name == "" {
			return "", fmt.Errorf("cannot generate a field name for %s", key)
		}
		if previous, exists := used[name]; exists {
			return "", fmt.Errorf("keys %s and %s both map to field %s", previous, key, name)
		}
		used[name] = key
		typ := goTypeName(declarations[key].value.name)
		if typ == "*url.URL" {
			needsURL = true
		}
		fields = append(fields, goField{name: name, typ: typ})
	}

	var builder strings.Builder
	fmt.Fprintf(&builder, "package %s\n\n", pkg)
	if needsURL {
		builder.WriteString("import \"net/url\"\n\n")
	}
	builder.WriteString("type Config struct {\n")
	for _, field := range fields {
		fmt.Fprintf(&builder, "\t%s %s\n", field.name, field.typ)
	}
	builder.WriteString("}\n")
	return builder.String(), nil
}

func generatePython(keys []string, declarations map[string]declaration) string {
	var builder strings.Builder
	builder.WriteString("from typing import TypedDict\n\n")
	builder.WriteString("class EnvConfig(TypedDict):\n")
	for _, key := range keys {
		fmt.Fprintf(&builder, "    %s: %s\n", key, pythonTypeName(declarations[key].value.name))
	}
	builder.WriteString("\n")
	builder.WriteString("def load_env(source: dict[str, str]) -> EnvConfig:\n")
	builder.WriteString("    return EnvConfig(\n")
	for _, key := range keys {
		fmt.Fprintf(&builder, "        %s=%s,\n", key, pythonExpression(key, declarations[key].value.name))
	}
	builder.WriteString("    )\n")
	return builder.String()
}

func typeScriptType(name string) string {
	switch name {
	case "int":
		return "number"
	case "bool":
		return "boolean"
	default:
		return "string"
	}
}

func typeScriptExpression(key, name string) string {
	switch name {
	case "int":
		return fmt.Sprintf("Number.parseInt(source.%s ?? \"0\", 10)", key)
	case "bool":
		return fmt.Sprintf("(source.%s ?? \"false\").toLowerCase() === \"true\"", key)
	default:
		return fmt.Sprintf("source.%s ?? \"\"", key)
	}
}

func goFieldName(key string) string {
	parts := strings.FieldsFunc(key, func(char rune) bool {
		return char == '_' || char == '-' || char == '.'
	})
	var builder strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		builder.WriteString(strings.ToUpper(part[:1]))
		if len(part) > 1 {
			builder.WriteString(strings.ToLower(part[1:]))
		}
	}
	return builder.String()
}

func goTypeName(name string) string {
	switch name {
	case "int":
		return "int"
	case "bool":
		return "bool"
	case "url":
		return "*url.URL"
	default:
		return "string"
	}
}

func pythonTypeName(name string) string {
	switch name {
	case "int":
		return "int"
	case "bool":
		return "bool"
	default:
		return "str"
	}
}

func pythonExpression(key, name string) string {
	switch name {
	case "int":
		return fmt.Sprintf("int(source.get(\"%s\", \"0\"))", key)
	case "bool":
		return fmt.Sprintf("source.get(\"%s\", \"false\").lower() == \"true\"", key)
	default:
		return fmt.Sprintf("source.get(\"%s\", \"\")", key)
	}
}

func validPackageName(name string) error {
	if name == "" {
		return fmt.Errorf("package name cannot be blank")
	}
	for index, char := range name {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || char == '_' ||
			(index > 0 && char >= '0' && char <= '9') {
			continue
		}
		return fmt.Errorf("invalid package name %q", name)
	}
	if goKeywords[name] {
		return fmt.Errorf("package name %q is a reserved word", name)
	}
	return nil
}

var goKeywords = map[string]bool{
	"break":       true,
	"case":        true,
	"chan":        true,
	"const":       true,
	"continue":    true,
	"default":     true,
	"defer":       true,
	"else":        true,
	"fallthrough": true,
	"for":         true,
	"func":        true,
	"go":          true,
	"goto":        true,
	"if":          true,
	"import":      true,
	"interface":   true,
	"map":         true,
	"package":     true,
	"range":       true,
	"return":      true,
	"select":      true,
	"struct":      true,
	"switch":      true,
	"type":        true,
	"var":         true,
}
