package vcs

func RunRepoCommand(command string, args []string) int {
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
