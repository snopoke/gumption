package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/snopoke/gumption/internal/platform"
	"github.com/snopoke/gumption/internal/platform/config"
)

// The configuration is defined in internal/platform and loaded by
// internal/platform/config, which may import only the standard library.
// Reading YAML needs a third-party parser, so the file is parsed here into
// config.Settings (docs/configuration.md).

const configUsage = `Usage:
  gumption config validate [--config PATH]

Loads the configuration (defaults, the file, GUMPTION_* environment
variables), prints the effective configuration as YAML with secrets redacted
and exits 0, or prints every problem and exits 1. See docs/configuration.md.
`

// runConfig dispatches `gumption config <subcommand>`.
func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		logf(stderr, "%s", configUsage)
		return 2
	}
	switch args[0] {
	case "validate":
		return runConfigValidate(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		logf(stdout, "%s", configUsage)
		return 0
	default:
		logf(stderr, "gumption config: unknown subcommand %q\n\n%s", args[0], configUsage)
		return 2
	}
}

// runConfigValidate loads the configuration and prints it, redacted.
func runConfigValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gumption config validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := configFlag(fs)
	if code, ok := parseFlags(fs, args, stderr); !ok {
		return code
	}
	cfg, err := loadConfig(*path, os.Environ(), nil)
	if err != nil {
		logf(stderr, "gumption config validate: %v\n", err)
		return 1
	}
	if err := cfg.WriteYAML(stdout); err != nil {
		logf(stderr, "gumption config validate: %v\n", err)
		return 1
	}
	return 0
}

// configFlag defines --config on fs.
func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", "", "configuration file `path` (default $"+platform.ConfigFileEnv+"; none: defaults and environment only)")
}

// parseFlags parses args and rejects positional arguments. When it returns
// false, the command exits with code (0 for -h).
func parseFlags(fs *flag.FlagSet, args []string, stderr io.Writer) (code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return 2, false
	}
	if fs.NArg() > 0 {
		logf(stderr, "%s: unexpected argument %q\n", fs.Name(), fs.Arg(0))
		return 2, false
	}
	return 0, true
}

// flagSettings turns the flags that were set on the command line into
// settings for the given keys (flag name -> key path). A flag left at its
// default sets nothing, so the file and environment still apply.
func flagSettings(fs *flag.FlagSet, keys map[string]string) []config.Setting {
	var out []config.Setting
	fs.Visit(func(f *flag.Flag) {
		if key, ok := keys[f.Name]; ok {
			out = append(out, config.Setting{Key: key, Value: f.Value.String(), Origin: "--" + f.Name})
		}
	})
	return out
}

// loadConfig reads the configuration: defaults, then the file (path, else
// $GUMPTION_CONFIG, else none), then the environment, then flags.
func loadConfig(path string, environ []string, flags []config.Setting) (*config.Effective, error) {
	if path == "" {
		path = envValue(environ, platform.ConfigFileEnv)
	}
	var settings []config.Setting
	var fileProblems []string
	if path != "" {
		data, err := readConfigFile(path)
		if err != nil {
			return nil, err
		}
		settings, fileProblems, err = yamlSettings(data, path)
		if err != nil {
			return nil, err
		}
	}
	settings = append(settings, config.EnvSettings(environ)...)
	settings = append(settings, flags...)
	eff, err := config.Load(settings)
	if len(fileProblems) == 0 {
		return eff, err
	}
	// Report the file's structural problems and the value problems together.
	lines := fileProblems
	var ce *config.Error
	if errors.As(err, &ce) {
		for _, p := range ce.Problems {
			lines = append(lines, p.String())
		}
	}
	return nil, fmt.Errorf("invalid configuration:\n  %s", strings.Join(lines, "\n  "))
}

// maxConfigSize bounds the configuration file, so a wrong path (a log, a
// disk image) fails at once instead of filling memory.
const maxConfigSize = 1 << 20

// readConfigFile reads the configuration file, refusing one over
// maxConfigSize.
func readConfigFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the operator names their own configuration file
	if err != nil {
		return nil, fmt.Errorf("configuration file: %w", err)
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // read-only file; a close error loses nothing
	data, err := io.ReadAll(io.LimitReader(f, maxConfigSize+1))
	if err != nil {
		return nil, fmt.Errorf("configuration file: %w", err)
	}
	if len(data) > maxConfigSize {
		return nil, fmt.Errorf("configuration file %s: larger than 1 MiB", path)
	}
	return data, nil
}

// envValue returns the last value of name in environ (os.Environ form).
func envValue(environ []string, name string) string {
	v := ""
	for _, kv := range environ {
		if k, val, ok := strings.Cut(kv, "="); ok && k == name {
			v = val
		}
	}
	return v
}

// yamlSettings flattens a YAML configuration file into settings: nested
// mappings become dotted keys, each scalar a value. It rejects what the
// configuration cannot hold: several documents, a top level that is not a
// mapping, lists, keys that are not plain names, and a key written twice. A null value
// sets nothing, so the key keeps its default. Aliases may repeat a scalar
// only, so loading is linear in the file's size. Unknown keys and bad values
// are left to config.Load. It returns the settings it could read, the
// structural problems (each "file:line: message"), and an error only when
// the file cannot be read as a configuration at all.
func yamlSettings(data []byte, name string) (settings []config.Setting, problems []string, err error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, nil // an empty file sets nothing
		}
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, nil, fmt.Errorf("%s: a configuration file holds one YAML document", name)
	}
	if len(doc.Content) == 0 {
		return nil, nil, nil
	}
	root := resolve(doc.Content[0])
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return nil, nil, nil // only comments, or an explicit null
	}
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%s:%d: the top level must be a mapping of sections (server:, postgres:, ...)", name, root.Line)
	}
	f := flattener{name: name, seen: map[string]int{}}
	f.mapping(root, "")
	return f.out, f.errs, nil
}

// flattener walks a YAML mapping, collecting settings and every problem.
type flattener struct {
	name string
	seen map[string]int // key path -> line of its first appearance
	out  []config.Setting
	errs []string
}

func (f *flattener) fail(line int, format string, args ...any) {
	f.errs = append(f.errs, fmt.Sprintf("%s:%d: ", f.name, line)+fmt.Sprintf(format, args...))
}

func (f *flattener) mapping(n *yaml.Node, prefix string) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		rawKey, rawValue := n.Content[i], n.Content[i+1]
		k, v := resolve(rawKey), resolve(rawValue)
		if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" || k.Value == "" || strings.Contains(k.Value, ".") {
			f.fail(rawKey.Line, "keys must be plain names without dots (merge keys << are not supported)")
			continue
		}
		// An alias may only repeat a scalar. An alias to a mapping or list
		// could refer to itself or expand exponentially (a "billion laughs"
		// file), and the configuration never needs one.
		if rawValue.Kind == yaml.AliasNode && v.Kind != yaml.ScalarNode {
			f.fail(rawValue.Line, "%s: an alias (*name) may only repeat a single value, not a mapping or list", k.Value)
			continue
		}
		path := k.Value
		if prefix != "" {
			path = prefix + "." + k.Value
		}
		// Positions are the key's and value's own lines, not their anchors'.
		if first, dup := f.seen[path]; dup {
			f.fail(rawKey.Line, "%s is written twice (first on line %d)", path, first)
			continue
		}
		f.seen[path] = rawKey.Line
		f.value(v, path, rawValue.Line)
	}
}

func (f *flattener) value(v *yaml.Node, path string, line int) {
	switch v.Kind {
	case yaml.MappingNode:
		if len(v.Content) == 0 {
			f.noValue(path, line, true)
			return
		}
		f.mapping(v, path)
	case yaml.ScalarNode:
		if v.Tag == "!!null" {
			f.noValue(path, line, false)
			return
		}
		f.out = append(f.out, config.Setting{Key: path, Value: v.Value, Origin: f.name + ":" + strconv.Itoa(line)})
	case yaml.SequenceNode:
		f.fail(line, "%s: lists are not supported", path)
	case yaml.DocumentNode, yaml.AliasNode:
		// resolve() removes aliases, and documents only occur at the top.
		f.fail(line, "%s: unexpected YAML node", path)
	}
}

// noValue checks a path given no value: a null (key: or key: ~) or an
// empty mapping (key: {}). Such a path sets nothing, so config.Load never
// sees it; without this check a misspelled key or section would pass
// silently. A known key with a null keeps its default; a known section may
// be empty; anything else is an error.
func (f *flattener) noValue(path string, line int, mapping bool) {
	section := false
	for _, k := range platform.ConfigKeys() {
		switch {
		case k.Path == path && mapping:
			f.fail(line, "%s is a value, not a section", path)
			return
		case k.Path == path:
			return // no value: keep the default
		case strings.HasPrefix(path, k.Path+"."):
			f.fail(line, "%s: %s is a value, not a section", path, k.Path)
			return
		}
		section = section || strings.HasPrefix(k.Path, path+".")
	}
	if !section {
		f.fail(line, "%s: unknown key or section (see docs/configuration.md for every key)", path)
	}
}

// resolve follows aliases (*name) to the node they point to.
func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}
