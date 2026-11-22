// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config loads the MazeKC configuration from a YAML file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ClusterConfig is one Kubernetes cluster MazeKC watches. Exactly one of
// Kubeconfig and InCluster is set.
type ClusterConfig struct {
	Name       string `yaml:"name"`
	Kubeconfig string `yaml:"kubeconfig"`
	Context    string `yaml:"context"`
	Color      string `yaml:"color"`
	InCluster  bool   `yaml:"inCluster"`
}

// SecretsConfig controls what the server may reveal about Secret objects.
type SecretsConfig struct {
	RevealValues bool `yaml:"revealValues"`
}

// Config is the whole configuration file.
type Config struct {
	Listen   string          `yaml:"listen"`
	Clusters []ClusterConfig `yaml:"clusters"`
	Secrets  SecretsConfig   `yaml:"secrets"`
}

const defaultColor = "#8b93a7"

var (
	envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	nameOK = regexp.MustCompile(`^[a-z0-9-]+$`)
	// colorOK is strict because the value is rendered into CSS.
	colorOK = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// Load reads, expands and validates the configuration at path. Every
// validation problem is reported, joined, not just the first.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	expanded, err := expandEnv(string(raw))
	if err != nil {
		return nil, err
	}
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader([]byte(expanded)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	// Anything after the first document would be ignored, unknown keys and
	// all: refuse it.
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse config: the file must hold one YAML document; remove the extra '---' document")
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	var errs []error
	if len(c.Clusters) == 0 {
		errs = append(errs, errors.New("config: no clusters defined"))
	}
	seen := map[string]bool{}
	for i := range c.Clusters {
		cl := &c.Clusters[i]
		if !nameOK.MatchString(cl.Name) {
			errs = append(errs, fmt.Errorf("config: cluster name %q must match [a-z0-9-]+", cl.Name))
		}
		if seen[cl.Name] {
			errs = append(errs, fmt.Errorf("config: duplicate cluster name %q", cl.Name))
		}
		seen[cl.Name] = true
		switch {
		case cl.Kubeconfig == "" && !cl.InCluster:
			errs = append(errs, fmt.Errorf("config: cluster %q needs either kubeconfig or inCluster", cl.Name))
		case cl.Kubeconfig != "" && cl.InCluster:
			errs = append(errs, fmt.Errorf("config: cluster %q sets both kubeconfig and inCluster; choose one", cl.Name))
		}
		if cl.InCluster && cl.Context != "" {
			errs = append(errs, fmt.Errorf("config: cluster %q sets context, which only applies to a kubeconfig", cl.Name))
		}
		if cl.Color == "" {
			cl.Color = defaultColor
		} else if !colorOK.MatchString(cl.Color) {
			errs = append(errs, fmt.Errorf("config: cluster %q color %q must look like #rrggbb", cl.Name, cl.Color))
		}
	}
	return errors.Join(errs...)
}

// expandEnv replaces ${VAR} with the environment value. An unset or empty
// variable is an error naming every such variable; it is never softened into
// an empty string. The value is pasted into the raw text, so one holding a
// line break (which could add keys, such as secrets.revealValues) is an
// error too, naming the variable and never the value.
func expandEnv(s string) (string, error) {
	var errs []error
	seen := map[string]bool{}
	out := envRef.ReplaceAllStringFunc(s, func(ref string) string {
		name := ref[2 : len(ref)-1]
		val, ok := os.LookupEnv(name)
		var bad error
		switch {
		case !ok || val == "":
			bad = fmt.Errorf("config: environment variable %s is referenced but not set", name)
		case strings.ContainsAny(val, "\r\n"):
			bad = fmt.Errorf("config: environment variable %s contains a line break, which is not allowed in a ${VAR} value", name)
		default:
			return val
		}
		if !seen[name] {
			seen[name] = true
			errs = append(errs, bad)
		}
		return ""
	})
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return out, nil
}
