// Command genbloom builds the embedded common-password Bloom filter (AUTH-03) from one or more newline-separated
// password lists: go run ./internal/genbloom -out common_passwords.bloom list1.txt list2.txt ...
// It never touches the network; see scripts/update-common-passwords.sh to fetch the SecLists source.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

func main() {
	out := flag.String("out", "common_passwords.bloom", "output file")
	expected := flag.Int("n", 1_000_000, "expected number of entries (sizes the filter)")
	fp := flag.Float64("fp", 1e-6, "target false-positive rate")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: genbloom [-out f] [-n N] [-fp rate] list.txt...")
		os.Exit(2)
	}
	b := auth.NewBloom(*expected, *fp)
	for _, p := range flag.Args() {
		f, err := os.Open(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := auth.FillBloom(b, f); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_ = f.Close() // read-only
	}
	o, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := b.WriteTo(o); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := o.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s: %d entries\n", *out, b.N())
}
