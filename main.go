package main

import (
	"fmt"
	"os"
)

const version = "v1.0.0"

func main() {
	cleanupOldBinary()

	if len(os.Args) < 2 {
		printHelp()
		return
	}

	command := os.Args[1]
	args := os.Args[2:]

	switch command {
	case "version", "--version", "-v":
		fmt.Printf("drafty %s\n", version)
		os.Exit(0)
	case "init":
		os.Exit(runInit())
	case "update":
		os.Exit(runUpdate(args))
	case "snap", "log", "status", "diff", "go", "undo", "amend", "drop", "gc":
		if err := enterRepo(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(runRepoCommand(command, args))
	case "save":
		if len(args) == 0 {
			fmt.Println("Usage: drafty save \"your message\"")
			return
		}
		fmt.Printf("Saving snapshot: %s\n", args[0])
	default:
		fmt.Printf("Unknown command: %s\n", command)
		printHelp()
	}
}

func runRepoCommand(command string, args []string) int {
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
	case "gc":
		return runGC(args)
	}
	return 1
}

func printHelp() {
	fmt.Println("drafty - Simple Version Control")
	fmt.Println("\nUsage:")
	fmt.Println("  drafty init              Start tracking this folder")
	fmt.Println("  drafty snap -m \"msg\"      Save a snapshot of your project")
	fmt.Println("  drafty snap [paths...] -m \"msg\"  Save selected files or folders")
	fmt.Println("  drafty log               View your save history")
	fmt.Println("  drafty status            List files changed since the last snapshot")
	fmt.Println("  drafty diff [file]        Show line changes since the last snapshot")
	fmt.Println("  drafty diff <id> [id]    Show snapshot or two-snapshot changes")
	fmt.Println("  drafty go <id>           Restore your project to a snapshot")
	fmt.Println("  drafty undo [file]       Discard changes since the last snapshot")
	fmt.Println("  drafty amend -m \"msg\"    Rewrite the message of the latest snapshot")
	fmt.Println("  drafty drop <id>         Remove a snapshot from history")
	fmt.Println("  drafty gc                Delete objects no snapshot needs")
	fmt.Println("  drafty update [--check]  Update drafty to the latest release")
	fmt.Println("  drafty version           Show the drafty release you are running")
}
