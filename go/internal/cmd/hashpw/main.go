// Command hashpw prints an argon2id hash of argv[1] using the core auth parameters (perf seeding only).
package main

import (
	"fmt"
	"os"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

func main() {
	h, err := auth.HashPassword(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(h)
}
