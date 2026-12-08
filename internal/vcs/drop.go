package vcs

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const dropUsage = "Usage: drafty drop <id> [-y|--yes]"

func runDrop(args []string) int {
	yes := false
	idArg := ""

	for _, arg := range args {
		switch {
		case arg == "-y" || arg == "-yes" || arg == "--yes":
			yes = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			fmt.Fprintf(os.Stderr, "unknown option: %s\n", arg)
			fmt.Println(dropUsage)
			return 1
		default:
			if idArg != "" {
				fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", arg)
				fmt.Println(dropUsage)
				return 1
			}
			idArg = arg
		}
	}

	if idArg == "" {
		fmt.Println(dropUsage)
		return 1
	}

	id, err := strconv.Atoi(idArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %q: it must be a whole number\n", idArg)
		fmt.Println(dropUsage)
		return 1
	}
	if id < 1 {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %d: it must be 1 or greater\n", id)
		fmt.Println(dropUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
		return 1
	}

	history, err := loadHistory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
		return 1
	}

	index := -1
	for i, entry := range history {
		if entry.ID == id {
			index = i
		}
	}
	if index < 0 {
		fmt.Fprintf(os.Stderr, "Snapshot #%d does not exist (latest is #%d)\n", id, cfg.LatestID)
		return 1
	}

	if !yes {
		prompt := fmt.Sprintf("Drop snapshot #%d (%q)? (y/N) ", id, history[index].Message)
		if !askYesNo(prompt) {
			fmt.Println("Aborted, nothing was dropped.")
			return 1
		}
	}

	history = append(history[:index], history[index+1:]...)
	if err := saveHistory(history); err != nil {
		fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
		return 1
	}

	keepManifest, err := snapshotReferencedByOtherTimeline(id, currentTimelineName(cfg))
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
		return 1
	}
	if !keepManifest {
		if err := os.Remove(snapshotPath(id)); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
			return 1
		}
	}

	if cfg.LatestID == id {
		newLatest := 0
		for _, entry := range history {
			if entry.ID > newLatest {
				newLatest = entry.ID
			}
		}
		cfg.LatestID = newLatest
		if err := saveConfig(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "drafty drop failed: %v\n", err)
			return 1
		}
		fmt.Printf("Snapshot #%d dropped, latest is now #%d. Run drafty gc to free its objects.\n", id, cfg.LatestID)
		return 0
	}

	fmt.Printf("Snapshot #%d dropped. Run drafty gc to free its objects.\n", id)
	return 0
}
