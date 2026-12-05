package main

import (
	"fmt"
	"os"
	"time"
)

func runLog(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		fmt.Println("Usage: drafty log")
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

	fmt.Println("Snapshot history:")
	for i := len(history) - 1; i >= 0; i-- {
		snapshot := history[i]
		fmt.Printf("  #%-3d  %s  %s\n", snapshot.ID, formatTimestamp(snapshot.Timestamp), snapshot.Message)
	}
	return 0
}

func formatTimestamp(raw string) string {
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return parsed.Local().Format("2006-01-02 15:04:05")
}
