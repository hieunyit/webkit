// Command hello runs the minimal example: webkit.New(...).Use(hello.Module()).
package main

import (
	"github.com/hieunyit/webkit/examples/hello"
	"github.com/hieunyit/webkit/go/webkit"
)

func main() { webkit.New(webkit.MustLoadConfig()).Use(hello.Module()).Run() }
