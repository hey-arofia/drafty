package vcs

import (
	"fmt"
	"os"
	"strings"
)

const completionUsage = "Usage: drafty completion <bash|zsh|powershell>"

var draftyCompletionCommands = []string{
	"init",
	"snap",
	"status",
	"diff",
	"log",
	"go",
	"undo",
	"amend",
	"drop",
	"gc",
	"split",
	"switch",
	"timelines",
	"export",
	"completion",
	"update",
	"version",
}

var draftyCompletionFlags = []string{
	"-m",
	"--message",
	"--force",
	"-f",
	"-y",
	"--yes",
	"--no-color",
	"--grep",
	"-n",
	"--number",
	"--check",
}

const bashCompletionTemplate = `_drafty_completions()
{
    local cur="${COMP_WORDS[COMP_CWORD]}"
    local words="%s"
    COMPREPLY=( $(compgen -W "$words" -- "$cur") )
}
complete -F _drafty_completions drafty
`

const zshCompletionTemplate = `_drafty()
{
    local -a words
    words=(%s)
    compadd -- "${words[@]}"
}
compdef _drafty drafty
`

const powershellCompletionTemplate = `Register-ArgumentCompleter -Native -CommandName drafty -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $words = @('%s')
    $words | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`

func RunCompletion(args []string) int {
	if len(args) != 1 {
		fmt.Println(completionUsage)
		return 1
	}

	words := completionWords()
	switch args[0] {
	case "bash":
		fmt.Printf(bashCompletionTemplate, strings.Join(words, " "))
	case "zsh":
		fmt.Printf(zshCompletionTemplate, strings.Join(words, " "))
	case "powershell":
		fmt.Printf(powershellCompletionTemplate, strings.Join(words, "','"))
	default:
		fmt.Fprintf(os.Stderr, "unsupported shell: %s\n", args[0])
		fmt.Println(completionUsage)
		return 1
	}
	return 0
}

func completionWords() []string {
	words := make([]string, 0, len(draftyCompletionCommands)+len(draftyCompletionFlags))
	words = append(words, draftyCompletionCommands...)
	words = append(words, draftyCompletionFlags...)
	return words
}
