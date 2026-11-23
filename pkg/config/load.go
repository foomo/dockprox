package config

import (
	"io"
	"maps"
	"os"
	"slices"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
	"github.com/pkg/errors"
)

// Defaults returns a Config preloaded with default values.
func Defaults() *Config {
	return &Config{
		Version:  Version,
		Listen:   "127.0.0.1:8888",
		LogLevel: "info",
	}
}

// Load reads YAML from r, merges it over Defaults, and returns the
// validated Config.
func Load(r io.Reader) (*Config, error) {
	buf, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.Wrap(err, "read config")
	}

	return LoadBytes(buf)
}

// LoadBytes parses YAML from buf, merges it over Defaults, and returns the
// validated Config.
func LoadBytes(buf []byte) (*Config, error) {
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(buf), yaml.Parser()); err != nil {
		return nil, errors.Wrap(err, "parse yaml")
	}

	return finalize(k)
}

// LoadFile reads path as YAML, merges it over Defaults, and returns the
// validated Config.
func LoadFile(path string) (*Config, error) {
	k := koanf.New(".")
	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		return nil, errors.Wrap(err, "load file")
	}

	return finalize(k)
}

// LoadStdin reads YAML from os.Stdin and returns the validated Config.
func LoadStdin() (*Config, error) {
	return Load(os.Stdin)
}

// LoadRawBytes parses YAML from buf without merging it over Defaults and
// without Validate, so fields the file omits stay empty. It still rejects a
// missing or unsupported version and the removed socks5Listen.
func LoadRawBytes(buf []byte) (*Config, error) {
	k := koanf.New(".")
	if err := k.Load(rawbytes.Provider(buf), yaml.Parser()); err != nil {
		return nil, errors.Wrap(err, "parse yaml")
	}

	return parseRaw(k)
}

// WithDefaults returns a copy of raw with the fields it leaves empty set
// from Defaults. Nested values are shared with raw.
func WithDefaults(raw *Config) *Config {
	c := *raw
	d := Defaults()

	if c.Version == 0 {
		c.Version = d.Version
	}

	if c.Listen == "" {
		c.Listen = d.Listen
	}

	if c.LogLevel == "" {
		c.LogLevel = d.LogLevel
	}

	return &c
}

func finalize(k *koanf.Koanf) (*Config, error) {
	raw, err := parseRaw(k)
	if err != nil {
		return nil, err
	}

	c := WithDefaults(raw)
	if err := c.Validate(); err != nil {
		return nil, err
	}

	return c, nil
}

func parseRaw(k *koanf.Koanf) (*Config, error) {
	// Checked on the raw keys: a zero Version could also mean "unset".
	if !k.Exists("version") {
		return nil, errors.Errorf("version: required, add `version: %d`", Version)
	}

	c := &Config{}
	if err := k.UnmarshalWithConf("", c, koanf.UnmarshalConf{Tag: "yaml"}); err != nil {
		return nil, errors.Wrap(err, "unmarshal")
	}

	if c.Version != Version {
		return nil, errors.Errorf("version: unsupported %d, expected %d", c.Version, Version)
	}

	// Unknown keys are ignored on unmarshal, so a config written for the
	// removed socks5Listen would silently lose its SOCKS5 port.
	for _, name := range slices.Sorted(maps.Keys(c.Upstreams)) {
		if k.Exists("upstreams." + name + ".socks5Listen") {
			return nil, errors.Errorf(
				"upstreams.%s.socks5Listen: removed, add `listeners: [{listen: ..., upstream: %s}]` instead", name, name)
		}
	}

	return c, nil
}
