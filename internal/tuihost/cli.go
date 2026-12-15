package tuihost

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/VintlGvard/paku/internal/pacman"
)

func parseCLIArgs(args []string) (cfg Config, passthrough []string, shouldProxy bool) {
	var query []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--demo", "--test":
			cfg.TestMode = true
		case "--check":
			cfg.CheckOnly = true
		case "--tui":
		case "--socket":
			if i+1 < len(args) {
				i++
				cfg.SocketPath = args[i]
			}
		case "--updates", "--installed", "--orphans":
			cfg.InitialMode = arg[2:]
		case "--":
			query = append(query, args[i+1:]...)
			i = len(args)
		default:
			if i == 0 && strings.HasPrefix(arg, "-") {
				return cfg, args, true
			}
			query = append(query, arg)
		}
	}
	cfg.InitialQuery = strings.Join(query, " ")
	return cfg, nil, false
}

func RunCLI(args []string) {
	if len(args) > 0 {
		switch args[0] {
		case "--paku-version":
			fmt.Fprintln(os.Stdout, "PAKU", appVersion)
			return
		case "--paku-help":
			fmt.Fprintln(os.Stdout, "paku [query] | --installed | --updates | --orphans | --owns FILE | --demo | --check | --tui [query]")
			fmt.Fprintln(os.Stdout, helpCheatsheetText)
			return
		case "--owns":
			if len(args) != 2 {
				log.Fatal("usage: paku --owns FILE")
			}
			name, err := pacman.Owner(context.Background(), args[1])
			if err != nil {
				log.Fatal(err)
			}
			args = []string{"--tui", "--", name}
		}
	}
	cfg, passthrough, shouldProxy := parseCLIArgs(args)
	if shouldProxy {
		cmd := exec.Command("yay", passthrough...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				os.Exit(exitErr.ExitCode())
			}
			log.Fatal(err)
		}
		return
	}

	runner := NewRunner(cfg)
	if err := runner.Run(); err != nil {
		log.Fatalf("paku runtime error: %v", err)
	}
}
