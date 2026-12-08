package breeze

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const importUsage = "Usage: breeze import [file] [--encrypt] [--force]"

func runImport(workspace workspaceContext, args []string) int {
	source, encrypt, force, err := parseImportArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(importUsage)
		return 2
	}

	data, err := os.ReadFile(source)
	if err != nil {
		return commandFailure("import", fmt.Errorf("reading %s: %w", source, err))
	}
	values, err := parseDotenv(data)
	if err != nil {
		return commandFailure("import", fmt.Errorf("parsing %s: %w", source, err))
	}
	if len(values) == 0 {
		return commandFailure("import", fmt.Errorf("%s does not contain any variables", source))
	}

	keys := sortedKeys(values)
	type importedVariable struct {
		key      string
		kind     string
		required bool
	}
	variables := make([]importedVariable, 0, len(keys))
	secrets := 0
	for _, key := range keys {
		value := values[key]
		kind := inferValueType(key, value)
		variables = append(variables, importedVariable{key: key, kind: kind, required: value != ""})
		if kind == "secret" {
			secrets++
		}
	}

	if err := checkImportTargets(workspace.root, force); err != nil {
		return commandFailure("import", err)
	}

	encryptedCount := 0
	if encrypt && secrets > 0 {
		if !masterKeyConfigured(workspace.root) {
			if err := KeygenAt(workspace.root); err != nil {
				return commandFailure("import", err)
			}
			fmt.Println("Generated .breeze.key.")
		}
		masterKey, err := loadMasterKeyAt(workspace.root)
		if err != nil {
			return commandFailure("import", err)
		}
		for _, variable := range variables {
			if variable.kind != "secret" {
				continue
			}
			value := values[variable.key]
			if value == "" || strings.HasPrefix(value, encryptedValueV1) {
				continue
			}
			encrypted, err := encryptValue(masterKey, variable.key, value)
			if err != nil {
				return commandFailure("import", fmt.Errorf("encrypting %s: %w", variable.key, err))
			}
			values[variable.key] = encrypted
			encryptedCount++
		}
	}

	var schema strings.Builder
	var config strings.Builder
	for _, variable := range variables {
		if variable.required {
			fmt.Fprintf(&schema, "%s: %s\n", variable.key, variable.kind)
		} else {
			fmt.Fprintf(&schema, "%s?: %s\n", variable.key, variable.kind)
		}
		fmt.Fprintf(&config, "%s = %s\n", variable.key, formatConfigValue(values[variable.key]))
	}

	if err := writeImportFiles(workspace.root, config.String(), schema.String(), force); err != nil {
		return commandFailure("import", err)
	}
	fmt.Printf("Imported %d variable(s) from %s.\n", len(keys), source)

	if secrets == 0 {
		return 0
	}
	if !encrypt {
		fmt.Printf("Detected %d secret(s); run breeze encrypt to protect them.\n", secrets)
		return 0
	}
	if encryptedCount > 0 {
		fmt.Printf("Encrypted %d secret value(s).\n", encryptedCount)
	}
	return 0
}

func parseImportArgs(args []string) (string, bool, bool, error) {
	source := ".env"
	hasSource := false
	encrypt := false
	force := false
	for _, arg := range args {
		switch {
		case arg == "--encrypt" || arg == "-e":
			encrypt = true
		case arg == "--force" || arg == "-f":
			force = true
		case strings.HasPrefix(arg, "-"):
			return "", false, false, fmt.Errorf("unknown option: %s", arg)
		default:
			if hasSource {
				return "", false, false, fmt.Errorf("unexpected argument: %s", arg)
			}
			source = arg
			hasSource = true
		}
	}
	if strings.TrimSpace(source) == "" {
		return "", false, false, errors.New("source path cannot be blank")
	}
	return source, encrypt, force, nil
}

func parseDotenv(data []byte) (map[string]string, error) {
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	var builder strings.Builder
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "export") {
			rest := trimmed[len("export"):]
			if rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
				trimmed = strings.TrimLeft(rest, " \t")
			}
		}
		builder.WriteString(trimmed)
		builder.WriteByte('\n')
	}
	return Parse(strings.NewReader(builder.String()))
}

func inferValueType(key, value string) string {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"KEY", "SECRET", "TOKEN", "PASSWORD"} {
		if strings.Contains(upper, marker) {
			return "secret"
		}
	}
	if value == "" {
		return "string"
	}
	if _, err := strconv.Atoi(value); err == nil {
		return "int"
	}
	if _, err := strconv.ParseBool(value); err == nil {
		return "bool"
	}
	if parsed, err := url.Parse(value); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		return "url"
	}
	return "string"
}

func masterKeyConfigured(root string) bool {
	if _, exists := os.LookupEnv(masterKeyEnv); exists {
		return true
	}
	info, err := os.Stat(filepath.Join(root, masterKeyFile))
	return err == nil && info.Mode().IsRegular()
}

type importOriginal struct {
	path    string
	data    []byte
	mode    os.FileMode
	existed bool
}

func checkImportTargets(root string, force bool) error {
	for _, name := range []string{".breeze", ".breeze.schema"} {
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("checking %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		if !force {
			return fmt.Errorf("%s already exists; rerun with --force to replace it", path)
		}
	}
	return nil
}

func writeImportFiles(root, configContent, schemaContent string, force bool) error {
	files := []struct {
		path    string
		content string
	}{
		{path: filepath.Join(root, ".breeze"), content: configContent},
		{path: filepath.Join(root, ".breeze.schema"), content: schemaContent},
	}

	originals := make([]importOriginal, 0, len(files))
	for _, file := range files {
		info, err := os.Lstat(file.path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("checking %s: %w", file.path, err)
			}
			originals = append(originals, importOriginal{path: file.path})
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", file.path)
		}
		if !force {
			return fmt.Errorf("%s already exists; rerun with --force to replace it", file.path)
		}
		data, err := os.ReadFile(file.path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", file.path, err)
		}
		originals = append(originals, importOriginal{
			path:    file.path,
			data:    data,
			mode:    info.Mode().Perm(),
			existed: true,
		})
	}

	for index, file := range files {
		if err := writeAtomicFile(file.path, []byte(file.content)); err != nil {
			restoreImportedFiles(originals[:index])
			return err
		}
		if originals[index].existed {
			if err := os.Chmod(file.path, originals[index].mode); err != nil {
				restoreImportedFiles(originals[:index+1])
				return fmt.Errorf("setting permissions on %s: %w", file.path, err)
			}
		}
	}
	return nil
}

func restoreImportedFiles(originals []importOriginal) {
	for _, original := range originals {
		if original.existed {
			_ = os.WriteFile(original.path, original.data, original.mode)
			continue
		}
		_ = os.Remove(original.path)
	}
}

func writeAtomicFile(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".breeze-import-*.tmp")
	if err != nil {
		return fmt.Errorf("creating temporary file for %s: %w", path, err)
	}
	tempPath := temp.Name()
	success := false
	defer func() {
		if !success {
			temp.Close()
			os.Remove(tempPath)
		}
	}()

	written, err := temp.Write(data)
	if err != nil || written != len(data) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return fmt.Errorf("writing temporary file for %s: %w", path, err)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("syncing temporary file for %s: %w", path, err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("closing temporary file for %s: %w", path, err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	success = true
	return nil
}
