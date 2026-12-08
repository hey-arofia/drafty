package vcs

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const logUsage = "Usage: drafty log [-n <count>] [--grep \"query\"]"

type logOptions struct {
	limit int
	grep  string
}

func runLog(args []string) int {
	options, err := parseLogArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(logUsage)
		return 1
	}

	history, err := loadHistory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty log failed: %v\n", err)
		return 1
	}

	if len(history) == 0 {
		fmt.Println("No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 0
	}

	if options.limit == 0 {
		options.limit = len(history)
	}

	fmt.Println("Snapshot history:")
	shown := 0
	for i := len(history) - 1; i >= 0; i-- {
		snapshot := history[i]
		if !matchesLogQuery(snapshot, options.grep) {
			continue
		}
		fmt.Printf("  #%-3d  %s  %s\n", snapshot.ID, formatTimestamp(snapshot.Timestamp), snapshot.Message)
		shown++
		if shown >= options.limit {
			break
		}
	}

	if shown == 0 {
		fmt.Println("No snapshots matched.")
	}
	return 0
}

func parseLogArgs(args []string) (logOptions, error) {
	var options logOptions
	endOptions := false

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if endOptions {
			return options, fmt.Errorf("unexpected argument: %s", arg)
		}

		switch {
		case arg == "--":
			endOptions = true
		case arg == "-n" || arg == "--number":
			if i+1 >= len(args) {
				return options, fmt.Errorf("missing value for %s", arg)
			}
			i++
			count, err := parseLogLimit(args[i])
			if err != nil {
				return options, err
			}
			options.limit = count
		case strings.HasPrefix(arg, "-n="):
			count, err := parseLogLimit(strings.TrimPrefix(arg, "-n="))
			if err != nil {
				return options, err
			}
			options.limit = count
		case strings.HasPrefix(arg, "--number="):
			count, err := parseLogLimit(strings.TrimPrefix(arg, "--number="))
			if err != nil {
				return options, err
			}
			options.limit = count
		case arg == "--grep" || arg == "-g":
			if i+1 >= len(args) {
				return options, fmt.Errorf("missing value for %s", arg)
			}
			i++
			options.grep = args[i]
		case strings.HasPrefix(arg, "--grep="):
			options.grep = strings.TrimPrefix(arg, "--grep=")
		case strings.HasPrefix(arg, "-g="):
			options.grep = strings.TrimPrefix(arg, "-g=")
		case strings.HasPrefix(arg, "-") && arg != "-":
			return options, fmt.Errorf("unknown option: %s", arg)
		default:
			return options, fmt.Errorf("unexpected argument: %s", arg)
		}
	}

	return options, nil
}

func parseLogLimit(value string) (int, error) {
	count, err := strconv.Atoi(value)
	if err != nil || count < 1 {
		return 0, fmt.Errorf("invalid snapshot count %q: it must be 1 or greater", value)
	}
	return count, nil
}

func matchesLogQuery(snapshot Snapshot, query string) bool {
	if query == "" {
		return true
	}
	query = strings.ToLower(query)
	if strings.Contains(strings.ToLower(snapshot.Message), query) {
		return true
	}
	return strings.Contains(strconv.Itoa(snapshot.ID), query)
}

func formatTimestamp(raw string) string {
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return parsed.Local().Format("2006-01-02 15:04:05")
}
