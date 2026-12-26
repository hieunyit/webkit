package config_test

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hieunyit/webkit/go/platform/config"
)

func ExampleConfig_Section() {
	dir, err := os.MkdirTemp("", "cfg")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "webkit.yaml")
	if err := os.WriteFile(path, []byte("modules:\n  items:\n    search_limit: 20\n"), 0o600); err != nil {
		panic(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		panic(err)
	}
	section := struct {
		SearchLimit int `json:"search_limit"`
	}{SearchLimit: 10}
	if err := cfg.Section("items").Decode(&section); err != nil {
		panic(err)
	}
	fmt.Println(section.SearchLimit)
	// Output: 20
}
