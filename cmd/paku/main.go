package main

import (
	"os"

	"github.com/VintlGvard/paku/internal/tuihost"
)

func main() {
	tuihost.RunCLI(os.Args[1:])
}
