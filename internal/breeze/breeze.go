package breeze

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maskedValue = "********"
const Version = "v1.1.0"

const starterBreeze = `APP_ENV = development
`

const starterSchema = `APP_ENV: string
`

func Run(args []string) int {
	selection, rest, err := splitGlobalArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze: %v\n", err)
		return 2
	}
	if len(rest) == 0 {
		printHelp(os.Stdout)
		return 2
	}

	command := rest[0]
	commandArgs := rest[1:]

	switch command {
	case "-h", "--help", "help":
		if len(commandArgs) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", commandArgs[0])
			return 2
		}
		printHelp(os.Stdout)
		return 0
	case "-v", "--version", "version":
		if len(commandArgs) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", commandArgs[0])
			return 2
		}
		fmt.Printf("breeze %s\n", Version)
		return 0
	case "run":
		return runCommand(commandArgs, selection)
	case "completion":
		return runCompletion(commandArgs)
	}

	if !isWorkspaceCommand(command) {
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", command)
		return 2
	}

	workspace, err := resolveWorkspaceWith(selection)
	if err != nil {
		fmt.Fprintf(os.Stderr, "breeze %s failed: %v\n", command, err)
		return 1
	}
	return runWorkspaceCommand(workspace, command, commandArgs)
}

func runWorkspaceCommand(workspace workspaceContext, command string, args []string) int {
	switch command {
	case "import":
		return runImport(workspace, args)
	case "set":
		return runSet(workspace, args)
	case "get":
		return runGet(workspace, args)
	case "codegen":
		return runCodegen(workspace, args)
	case "rotate-key":
		if !requireNoArgs(command, args) {
			return 2
		}
		return runRotateKey(workspace)
	}

	if !requireNoArgs(command, args) {
		return 2
	}

	switch command {
	case "init":
		if err := initAt(workspace.root); err != nil {
			return commandFailure(command, err)
		}
	case "list":
		values, err := loadWorkspaceValues(workspace)
		if err != nil {
			return commandFailure(command, err)
		}
		if err := listValues(os.Stdout, values); err != nil {
			return commandFailure(command, err)
		}
	case "check":
		values, declarations, err := loadWorkspaceConfig(workspace)
		if err != nil {
			return commandFailure(command, err)
		}
		if err := validateValues(values, declarations); err != nil {
			return commandFailure(command, err)
		}
		fmt.Println("Breeze configuration is valid.")
	case "keygen":
		if err := KeygenAt(workspace.root); err != nil {
			return commandFailure(command, err)
		}
		if _, exists := os.LookupEnv(masterKeyEnv); exists {
			fmt.Printf("%s is configured; no local key file was created.\n", masterKeyEnv)
		} else {
			fmt.Println("Generated .breeze.key.")
		}
	case "encrypt":
		changed, err := transformWorkspaceSecrets(workspace, true)
		if err != nil {
			return commandFailure(command, err)
		}
		fmt.Printf("Encrypted %d secret value(s).\n", changed)
	case "decrypt":
		changed, err := transformWorkspaceSecrets(workspace, false)
		if err != nil {
			return commandFailure(command, err)
		}
		fmt.Printf("Decrypted %d secret value(s).\n", changed)
	case "scan":
		count, err := scanWorkspace(workspace)
		if err != nil {
			return commandFailure(command, err)
		}
		if count == 0 {
			fmt.Println("No staged Breeze configuration files to scan.")
		} else {
			fmt.Printf("Scanned %d Breeze configuration file(s); no plaintext secrets found.\n", count)
		}
	}
	return 0
}

func isWorkspaceCommand(command string) bool {
	switch command {
	case "init", "list", "check", "keygen", "encrypt", "decrypt", "scan",
		"import", "set", "get", "codegen", "rotate-key":
		return true
	}
	return false
}

func requireNoArgs(command string, args []string) bool {
	if len(args) == 0 {
		return true
	}
	fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
	fmt.Fprintf(os.Stderr, "Usage: breeze %s\n", command)
	return false
}

func commandFailure(command string, err error) int {
	fmt.Fprintf(os.Stderr, "breeze %s failed: %v\n", command, err)
	return 1
}

func splitGlobalArgs(args []string) (workspaceSelection, []string, error) {
	var selection workspaceSelection
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest = append(rest, args[i:]...)
			return selection, rest, nil
		}
		switch {
		case arg == "-w" || arg == "--workspace":
			if i+1 >= len(args) {
				return workspaceSelection{}, nil, fmt.Errorf("missing value for %s", arg)
			}
			i++
			selection = workspaceSelection{name: args[i], explicit: true}
		case strings.HasPrefix(arg, "--workspace="):
			selection = workspaceSelection{name: strings.TrimPrefix(arg, "--workspace="), explicit: true}
		case strings.HasPrefix(arg, "-w="):
			selection = workspaceSelection{name: strings.TrimPrefix(arg, "-w="), explicit: true}
		default:
			rest = append(rest, arg)
		}
	}
	return selection, rest, nil
}

func printHelp(output io.Writer) {
	fmt.Fprintln(output, "breeze - Typed environment configuration")
	fmt.Fprintln(output, "\nUsage:")
	fmt.Fprintln(output, "  breeze [--workspace <name>] [--help] [--version]")
	fmt.Fprintln(output, "  breeze init")
	fmt.Fprintln(output, "  breeze list")
	fmt.Fprintln(output, "  breeze check")
	fmt.Fprintln(output, "  breeze keygen")
	fmt.Fprintln(output, "  breeze encrypt")
	fmt.Fprintln(output, "  breeze decrypt")
	fmt.Fprintln(output, "  breeze scan")
	fmt.Fprintln(output, "  breeze run -- <command> [args...]")
	fmt.Fprintln(output, "  breeze import [file] [--encrypt] [--force]")
	fmt.Fprintln(output, "  breeze set KEY=value")
	fmt.Fprintln(output, "  breeze get KEY")
	fmt.Fprintln(output, "  breeze codegen --lang <ts|go|py> [--out <path>]")
	fmt.Fprintln(output, "  breeze rotate-key")
	fmt.Fprintln(output, "  breeze completion <bash|zsh|powershell>")
	fmt.Fprintln(output, "\nWorkspace precedence: --workspace, BREEZE_WORKSPACE, active Drafty timeline, Git branch, base .breeze.")
	fmt.Fprintln(output, "Set BREEZE_WORKSPACE to load .breeze.<name> over .breeze.")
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
