package vcs

import (
	"fmt"
	"os"
)

func RunRepoCommand(command string, args []string) int {
	if err := ensureTimelineStorage(); err != nil {
		fmt.Fprintf(os.Stderr, "drafty %s failed: %v\n", command, err)
		return 1
	}

	switch command {
	case "snap":
		return runSnap(args)
	case "log":
		return runLog(args)
	case "status":
		return runStatus(args)
	case "diff":
		return runDiff(args)
	case "go":
		return runGo(args)
	case "undo":
		return runUndo(args)
	case "amend":
		return runAmend(args)
	case "drop":
		return runDrop(args)
	case "split":
		return runSplit(args)
	case "switch":
		return runSwitch(args)
	case "timelines":
		return runTimelines(args)
	case "export":
		return runExport(args)
	case "gc":
		return runGC(args)
	}
	return 1
}
