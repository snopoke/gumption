package platform

import (
	"fmt"
	"reflect"
	"strings"
	"time"
)

// Config is the effective configuration of a Gumption process: one YAML
// file whose every key can be overridden by a GUMPTION_* environment
// variable (docs/design.md -> Operations; docs/configuration.md, which is
// generated from this struct by `just gen`). Loading, validation and
// printing are in internal/platform/config; this package holds the type and
// its key metadata, which every module may read.
//
// Each leaf field is one configuration key. Its tags:
//
//	config:"name"    the key's name inside its section (required)
//	doc:"text"       one sentence for the configuration reference (required)
//	secret:"true"    the value is redacted wherever it is printed
//
// A key's path is its section and name joined by dots (server.listen), and
// its environment variable is GUMPTION_ plus the path in upper case with
// dots replaced by underscores (GUMPTION_SERVER_LISTEN). Supported leaf
// types: string, bool, int and time.Duration. Defaults are in
// DefaultConfig. Adding a key: add the field with its tags and default,
// add its rules to the validation in internal/platform/config, and run
// `just gen`.
type Config struct {
	Server     ServerConfig     `config:"server"`
	Postgres   PostgresConfig   `config:"postgres"`
	ClickHouse ClickHouseConfig `config:"clickhouse"`
}

// ServerConfig configures `gumption serve`.
type ServerConfig struct {
	Listen string `config:"listen" doc:"Address (host:port) that serve answers the API and web UI on. An empty host listens on every interface."`
}

// PostgresConfig configures the metadata store.
type PostgresConfig struct {
	DSN string `config:"dsn" secret:"true" doc:"PostgreSQL connection string: a postgres:// URL (no host: a Unix socket) or key=value pairs. The default is the development database of compose.yaml."`
}

// ClickHouseConfig configures the event store.
type ClickHouseConfig struct {
	DSN string `config:"dsn" secret:"true" doc:"ClickHouse connection string (clickhouse://, tcp://, http:// or https:// URL). The default is the development database of compose.yaml."`
}

// EnvPrefix starts the environment variable of every configuration key.
const EnvPrefix = "GUMPTION_"

// ConfigFileEnv names the environment variable that gives the configuration
// file's path when no --config flag does. It is not a configuration key.
const ConfigFileEnv = EnvPrefix + "CONFIG"

// DefaultConfig returns the configuration used for every key that no file,
// environment variable or flag sets.
func DefaultConfig() Config {
	return Config{
		Server: ServerConfig{Listen: ":8080"},
		// The development-only credentials of compose.yaml, as before the
		// configuration file existed (m0-008).
		Postgres:   PostgresConfig{DSN: "postgres://gumption:gumption@127.0.0.1:5432/gumption?sslmode=disable"}, //nolint:gosec // G101: the development-only credentials of compose.yaml
		ClickHouse: ClickHouseConfig{DSN: "clickhouse://gumption:gumption@127.0.0.1:9000/gumption"},             //nolint:gosec // G101: the development-only credentials of compose.yaml
	}
}

// ConfigKey describes one configuration key.
type ConfigKey struct {
	Path    string // dotted path, e.g. server.listen
	Env     string // environment variable, e.g. GUMPTION_SERVER_LISTEN
	Type    string // "string", "bool", "integer" or "duration"
	Default string // the default, formatted as a value in the file
	Doc     string
	Secret  bool

	index []int // field index path in Config
}

// Field returns the key's field in c, settable when c is a pointer.
func (k ConfigKey) Field(c *Config) reflect.Value {
	return reflect.ValueOf(c).Elem().FieldByIndex(k.index)
}

// Format renders the key's value in c as it would be written in the file.
func (k ConfigKey) Format(c *Config) string {
	return formatValue(k.Field(c))
}

// ConfigKeys lists every configuration key in declaration order.
func ConfigKeys() []ConfigKey {
	var keys []ConfigKey
	collectKeys(reflect.TypeFor[Config](), nil, nil, &keys)
	defaults := DefaultConfig()
	for i := range keys {
		keys[i].Default = keys[i].Format(&defaults)
	}
	return keys
}

// collectKeys appends the leaf fields of t (a struct) to keys. It panics on
// a field without the required tags or of an unsupported type: that is a
// programming error that TestConfigKeys catches.
func collectKeys(t reflect.Type, path []string, index []int, keys *[]ConfigKey) {
	for i := range t.NumField() {
		f := t.Field(i)
		name := f.Tag.Get("config")
		if name == "" {
			panic("platform: config field " + t.Name() + "." + f.Name + " has no config tag")
		}
		p := append(append([]string(nil), path...), name)
		idx := append(append([]int(nil), index...), i)
		if f.Type.Kind() == reflect.Struct && f.Type != reflect.TypeFor[time.Duration]() {
			collectKeys(f.Type, p, idx, keys)
			continue
		}
		typ := typeName(f.Type)
		if typ == "" {
			panic("platform: config field " + t.Name() + "." + f.Name + " has unsupported type " + f.Type.String())
		}
		doc := f.Tag.Get("doc")
		if doc == "" {
			panic("platform: config field " + t.Name() + "." + f.Name + " has no doc tag")
		}
		dotted := strings.Join(p, ".")
		*keys = append(*keys, ConfigKey{
			Path:   dotted,
			Env:    EnvPrefix + strings.ToUpper(strings.ReplaceAll(dotted, ".", "_")),
			Type:   typ,
			Doc:    doc,
			Secret: f.Tag.Get("secret") == "true",
			index:  idx,
		})
	}
}

// typeName names a supported leaf type, or returns "" for any other type.
func typeName(t reflect.Type) string {
	switch t {
	case reflect.TypeFor[string]():
		return "string"
	case reflect.TypeFor[bool]():
		return "bool"
	case reflect.TypeFor[int]():
		return "integer"
	case reflect.TypeFor[time.Duration]():
		return "duration"
	default:
		return ""
	}
}

// formatValue renders a leaf value as it would be written in the file.
func formatValue(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case time.Duration:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}
