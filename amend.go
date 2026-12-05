package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

const amendUsage = "Usage: drafty amend -m \"new message\""

func runAmend(args []string) int {
	message, err := parseMessageArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(amendUsage)
		return 1
	}

	if strings.TrimSpace(message) == "" {
		fmt.Println("Snapshot message cannot be blank.")
		fmt.Println(amendUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty amend failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Println("No snapshots yet, nothing to amend.")
		return 1
	}

	history, err := loadHistory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty amend failed: %v\n", err)
		return 1
	}

	index := -1
	for i, entry := range history {
		if entry.ID == cfg.LatestID {
			index = i
		}
	}
	if index < 0 {
		fmt.Fprintf(os.Stderr, "Snapshot #%d is missing from history.\n", cfg.LatestID)
		return 1
	}

	manifest, err := loadSnapshotManifest(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty amend failed: %v\n", err)
		return 1
	}

	history[index].Message = message
	if err := saveHistory(history); err != nil {
		fmt.Fprintf(os.Stderr, "drafty amend failed: %v\n", err)
		return 1
	}

	manifest.Message = message
	if err := saveSnapshotManifest(manifest); err != nil {
		fmt.Fprintf(os.Stderr, "drafty amend failed: %v\n", err)
		return 1
	}

	fmt.Printf("Snapshot #%d message updated: %s\n", cfg.LatestID, message)
	return 0
}

func parseMessageArgs(args []string) (string, error) {
	message := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-m" || arg == "--message":
			if i+1 >= len(args) {
				return "", errors.New("missing value for -m")
			}
			i++
			message = args[i]
		case strings.HasPrefix(arg, "-m="):
			message = strings.TrimPrefix(arg, "-m=")
		case strings.HasPrefix(arg, "--message="):
			message = strings.TrimPrefix(arg, "--message=")
		case strings.HasPrefix(arg, "-") && arg != "-":
			return "", fmt.Errorf("unknown option: %s", arg)
		default:
			if message != "" {
				return "", fmt.Errorf("unexpected argument: %s", arg)
			}
			message = arg
		}
	}

	return message, nil
}
