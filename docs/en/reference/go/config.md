# `go/platform/config`

Tier: stable. Source: [config.go](../../../../go/platform/config/config.go). Tests: [config_test.go](../../../../go/platform/config/config_test.go), [example_test.go](../../../../go/platform/config/example_test.go). List of all keys: [config.md](../config.md).

A module usually needs only `module.Deps.Config` (`ConfigSection`). `cmd/server` uses `webkit.MustLoadConfig()`.

Precedence: default < `webkit.yaml` < env `WEBKIT_<KEY>`. A secret key in the YAML makes `Load` fail.

## API

```go
func Load(path string) (*Config, error) // a missing file is valid
func MustLoad() *Config                 // $WEBKIT_CONFIG or ./webkit.yaml; exits on error
func (c *Config) Validate() error       // required keys, constraints; *ValidationError lists every error
func (c *Config) Warnings() []Warning   // unknown keys, dead keys, values of the wrong type
func (c *Config) String(key, def string) string // same pattern: Bool, Int, Duration, List, Feature
func (c *Config) Section(name string) *Section  // view of modules.<name>.*
func (s *Section) Decode(into any) error        // by json tag, strict
func (c *Config) Env() DeployEnv                // IsProduction(), IsDev()
```

`Load` does not call `Validate`; `App.Start` and `serve` do. `config.strict` defaults to `true`, so every warning becomes a validation error.

If `app.deploy_env` is not recognized, `Load` fails; `IsProductionEnv` treats an unknown value as production.

## Module configuration

```go
type Config struct {
	SearchLimit int `json:"search_limit"`
}

cfg := Config{SearchLimit: 10} // set defaults before Decode
if d.Config != nil {
	if err := d.Config.Decode(&cfg); err != nil {
		return err
	}
}
```

- `Decode` rejects unknown YAML keys in the section.
- A value can come from env alone, without an entry in the YAML: `WEBKIT_MODULES_<NAME>_<FIELD>`; a nested struct adds `_<SUBFIELD>`. The env string is converted to the field's type (`"30s"`, `"a,b"`).
- `String`/`Bool`/`Int` of a section return the default when the value is missing or has the wrong type.

## Pitfalls

A hand-made `Config{}` in a test has not gone through `Load`: `Loaded()` returns `false` and `Env()` is `""` (neither production nor dev).
