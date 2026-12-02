// Command supportgen expands a customer-support pack into Fabricate
// scenarios, timelines and the gym's answer key, next to the pack:
//
//	go run ./cmd/supportgen worlds/ledgerly/pack.yaml
//
// Output is deterministic for a pack and its seed.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dumbmachine/fabricate/internal/supportgen"
	"github.com/dumbmachine/fabricate/resources/all"
)

func main() {
	out := flag.String("out", "", "output directory (default: the pack's directory)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: supportgen [-out dir] pack.yaml")
		os.Exit(2)
	}
	pack, err := supportgen.LoadPack(flag.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "supportgen: %v\n", err)
		os.Exit(1)
	}
	world, err := supportgen.Build(pack)
	if err != nil {
		fmt.Fprintf(os.Stderr, "supportgen: %v\n", err)
		os.Exit(1)
	}
	dir := *out
	if dir == "" {
		dir = filepath.Dir(flag.Arg(0))
	}
	if err := supportgen.Generate(context.Background(), world, all.Registry(), dir); err != nil {
		fmt.Fprintf(os.Stderr, "supportgen: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "supportgen: %s: %d customers, %d history tickets, %d feed tickets -> %s\n",
		pack.ID, len(world.Customers), len(world.History), len(world.Feed), dir)
}
