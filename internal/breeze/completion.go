package breeze

import (
	"fmt"
	"os"
	"strings"
)

const completionUsage = "Usage: breeze completion <bash|zsh|powershell>"

var breezeCompletionCommands = []string{
	"init",
	"list",
	"check",
	"keygen",
	"encrypt",
	"decrypt",
	"scan",
	"run",
	"import",
	"set",
	"get",
	"codegen",
	"rotate-key",
	"completion",
	"version",
	"help",
}

var breezeCompletionFlags = []string{
	"--workspace",
	"-w",
	"--lang",
	"-l",
	"--out",
	"-o",
	"--package",
	"--encrypt",
	"-e",
	"--force",
	"-f",
	"--help",
	"-h",
	"--version",
	"-v",
}

const bashCompletionTemplate = `_breeze_completions()
{
    local cur="${COMP_WORDS[COMP_CWORD]}"
    local words="%s"
    COMPREPLY=( $(compgen -W "$words" -- "$cur") )
}
complete -F _breeze_completions breeze
`

const zshCompletionTemplate = `_breeze()
{
    local -a words
    words=(%s)
    compadd -- "${words[@]}"
}
compdef _breeze breeze
`

const powershellCompletionTemplate = `Register-ArgumentCompleter -Native -CommandName breeze -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $words = @('%s')
    $words | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`

func runCompletion(args []string) int {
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
	words := make([]string, 0, len(breezeCompletionCommands)+len(breezeCompletionFlags))
	words = append(words, breezeCompletionCommands...)
	words = append(words, breezeCompletionFlags...)
	return words
}
