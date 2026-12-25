package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// COR-14: config.strict is on by default, so the local setup of the repository (docker-compose.yml with its dev-only
// fallback keys, and the webkit.yaml it mounts) must pass Validate as shipped, without WEBKIT_CONFIG_STRICT=false.
func TestCOR14_DevComposeValidatesUnderStrict(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	compose, err := os.ReadFile(filepath.Join(root, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Env map[string]string `yaml:"x-webkit-env"`
	}
	if err := yaml.Unmarshal(compose, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Env) == 0 {
		t.Fatal("docker-compose.yml has no x-webkit-env block")
	}
	fallback := regexp.MustCompile(`^\$\{[A-Z0-9_]+:-(.*)\}$`)
	for name, v := range doc.Env {
		if name == "WEBKIT_CONFIG" { // the container path of webkit.yaml; the test loads the file directly
			continue
		}
		if m := fallback.FindStringSubmatch(v); m != nil {
			v = m[1]
		}
		t.Setenv(name, v)
	}
	yml, err := os.ReadFile(filepath.Join(root, "webkit.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c := writeCfg(t, string(yml))
	if !c.Strict {
		t.Fatal("the dev setup must run with the default config.strict=true")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("docker-compose dev defaults must start under config.strict: %v", err)
	}
}

// COR-14: the webkit.yaml and Helm config that create-webkit-app writes carry no unknown or dead key, so a new project
// starts under the default config.strict.
func TestCOR14_ScaffoldConfigsAreQuiet(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "tools", "create-webkit-app", "index.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	placeholder := regexp.MustCompile(`\$\{[^}]*\}`)
	template := func(name string) string {
		start := strings.Index(string(src), "'"+name+"': `")
		if start < 0 {
			t.Fatalf("index.mjs has no %s template", name)
		}
		body := string(src[start+len(name)+5:])
		end := strings.Index(body, "`")
		return placeholder.ReplaceAllString(body[:end], "demo")
	}
	var values struct {
		Config yaml.Node `yaml:"config"`
	}
	if err := yaml.Unmarshal([]byte(template("deploy/values.yaml")), &values); err != nil {
		t.Fatal(err)
	}
	helm, err := yaml.Marshal(&values.Config)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"webkit.yaml": template("webkit.yaml"), "deploy/values.yaml config": string(helm)} {
		if got := writeCfg(t, body).Warnings(); len(got) != 0 {
			t.Errorf("scaffold %s: %v", name, got)
		}
	}
}
