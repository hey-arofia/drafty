package breeze

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

const maskedValue = "********"
const Version = "v1.0.0"

const starterBreeze = `APP_ENV = development
`

const starterSchema = `APP_ENV: string
`

func Run(args []string) int {
	if len(args) > 0 && args[0] == "run" {
		return runCommand(args[1:])
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printHelp(os.Stdout)
		return 0
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v" || args[0] == "version") {
		fmt.Printf("breeze %s\n", Version)
		return 0
	}
	if len(args) == 0 {
		printHelp(os.Stdout)
		return 2
	}
	if len(args) != 1 {
		printHelp(os.Stdout)
		return 2
	}
	switch args[0] {
	case "init", "list", "check", "keygen", "encrypt", "decrypt", "scan":
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", args[0])
		return 2
	}

	workspace, err := resolveWorkspace()
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze %s failed: %v\n", args[0], err)
		return 1
	}

	var changed int
	switch args[0] {
	case "init":
		err = initAt(workspace.root)
	case "list":
		var values map[string]string
		values, err = loadWorkspaceValues(workspace)
		if err == nil {
			err = listValues(os.Stdout, values)
		}
	case "check":
		var values map[string]string
		var declarations map[string]declaration
		values, declarations, err = loadWorkspaceConfig(workspace)
		if err == nil {
			err = validateValues(values, declarations)
		}
	case "keygen":
		err = KeygenAt(workspace.root)
	case "encrypt":
		changed, err = transformWorkspaceSecrets(workspace, true)
	case "decrypt":
		changed, err = transformWorkspaceSecrets(workspace, false)
	case "scan":
		var count int
		count, err = scanWorkspace(workspace)
		changed = count
		if err == nil && count == 0 {
			fmt.Println("No staged Breeze configuration files to scan.")
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze %s failed: %v\n", args[0], err)
		return 1
	}
	switch args[0] {
	case "check":
		fmt.Println("Breeze configuration is valid.")
	case "keygen":
		if _, exists := os.LookupEnv(masterKeyEnv); exists {
			fmt.Printf("%s is configured; no local key file was created.\n", masterKeyEnv)
		} else {
			fmt.Println("Generated .breeze.key.")
		}
	case "encrypt":
		fmt.Printf("Encrypted %d secret value(s).\n", changed)
	case "decrypt":
		fmt.Printf("Decrypted %d secret value(s).\n", changed)
	case "scan":
		if changed > 0 {
			fmt.Printf("Scanned %d Breeze configuration file(s); no plaintext secrets found.\n", changed)
		}
	}
	return 0
}

func printHelp(output io.Writer) {
	fmt.Fprintln(output, "breeze - Typed environment configuration")
	fmt.Fprintln(output, "\nUsage:")
	fmt.Fprintln(output, "  breeze [--help] [--version]")
	fmt.Fprintln(output, "  breeze init")
	fmt.Fprintln(output, "  breeze list")
	fmt.Fprintln(output, "  breeze check")
	fmt.Fprintln(output, "  breeze keygen")
	fmt.Fprintln(output, "  breeze encrypt")
	fmt.Fprintln(output, "  breeze decrypt")
	fmt.Fprintln(output, "  breeze run -- <command> [args...]")
	fmt.Fprintln(output, "  breeze scan")
	fmt.Fprintln(output, "\nSet BREEZE_WORKSPACE to load .breeze.<name> over .breeze.")
	fmt.Fprintln(output, "Git branches are used as the workspace name when BREEZE_WORKSPACE is unset.")
}

func Init() error {
	return initAt(".")
}

func initAt(root string) error {
	files := []struct {
		path    string
		content string
	}{
		{path: filepath.Join(root, ".breeze"), content: starterBreeze},
		{path: filepath.Join(root, ".breeze.schema"), content: starterSchema},
	}
	for _, file := range files {
		_, err := os.Stat(file.path)
		if err == nil {
			return fmt.Errorf("%s already exists", file.path)
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("checking %s: %w", file.path, err)
		}
	}

	if err := writeNewFile(files[0].path, files[0].content); err != nil {
		return err
	}
	if err := writeNewFile(files[1].path, files[1].content); err != nil {
		if removeErr := os.Remove(files[0].path); removeErr != nil {
			return fmt.Errorf("creating %s: %v; removing partial %s failed: %w", files[1].path, err, files[0].path, removeErr)
		}
		return err
	}
	return nil
}

func writeNewFile(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	if _, err := io.WriteString(file, content); err != nil {
		closeErr := file.Close()
		removeErr := os.Remove(path)
		if closeErr != nil {
			err = fmt.Errorf("%w (closing file: %v)", err, closeErr)
		}
		if removeErr != nil {
			return fmt.Errorf("writing %s: %v; removing incomplete file: %w", path, err, removeErr)
		}
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		if removeErr := os.Remove(path); removeErr != nil {
			return fmt.Errorf("closing %s: %v; removing incomplete file: %w", path, err, removeErr)
		}
		return fmt.Errorf("closing %s: %w", path, err)
	}
	return nil
}

func List(output io.Writer, path string) error {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}
	values, err := Parse(file)
	closeErr := file.Close()
	if err != nil {
		if closeErr != nil {
			return fmt.Errorf("parsing %s: %v; closing file: %w", path, err, closeErr)
		}
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	if closeErr != nil {
		return fmt.Errorf("closing %s: %w", path, closeErr)
	}
	return listValues(output, values)
}

func listValues(output io.Writer, values map[string]string) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, err := fmt.Fprintf(output, "%s = %s\n", key, maskedValue); err != nil {
			return fmt.Errorf("writing key %s: %w", key, err)
		}
	}
	return nil
}
