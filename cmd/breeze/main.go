package main

import (
	"os"

	"drafty/internal/breeze"
)

func main() {
	os.Exit(breeze.Run(os.Args[1:]))
}
