package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/KogenAI/kogen-shaping/intentscore"
)

func main() {
	flags := flag.NewFlagSet("kogen-intent-score", flag.ContinueOnError)
	root := flags.String("project", "", "checkout")
	slug := flags.String("slug", "", "intent slug")
	if err := flags.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *root == "" || *slug == "" || flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "--project and --slug are required")
		os.Exit(2)
	}
	misses, err := intentscore.Score(*root, *slug, os.Getenv("KOGEN_NODE"), os.Getenv("KOGEN_QUINT"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	json.NewEncoder(os.Stdout).Encode(struct {
		Misses []intentscore.Miss `json:"misses"`
	}{misses})
	if len(misses) > 0 {
		os.Exit(1)
	}
}
