// Package config loads and validates the example peer configuration.
package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"
	enc "github.com/named-data/ndnd/std/encoding"
)

const (
	// ModeProduce signs and serves one application Data packet.
	ModeProduce = "produce"
	// ModeConsume fetches and validates one application Data packet.
	ModeConsume = "consume"
)

// PeerConfig configures the example producer/consumer peer.
type PeerConfig struct {
	Forwarder       string `yaml:"forwarder"`
	KeychainDir     string `yaml:"keychain_dir"`
	SignerIdentity  string `yaml:"signer_identity"`
	TrustAnchorCert string `yaml:"trust_anchor_cert"`
	LVSTLV          string `yaml:"lvs_tlv"`
	ContextsDir     string `yaml:"contexts_dir"`
	Mode            string `yaml:"mode"`
	DataName        string `yaml:"data_name"`
	SeedFile        string `yaml:"seed_file,omitempty"`
}

// LoadPeerConfig reads, validates, and normalizes a peer YAML config.
func LoadPeerConfig(path string) (*PeerConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: cannot read %s", path)
	}
	var cfg PeerConfig
	if err := yaml.UnmarshalWithOptions(data, &cfg, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("config: invalid YAML in %s", path)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	normalized := cfg.normalized()
	return &normalized, nil
}

// Validate checks a peer config without network or filesystem access.
func (c *PeerConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("config: nil peer config")
	}
	n := c.normalized()
	for _, field := range []struct{ name, value string }{
		{"forwarder", n.Forwarder},
		{"keychain_dir", n.KeychainDir},
		{"signer_identity", n.SignerIdentity},
		{"trust_anchor_cert", n.TrustAnchorCert},
		{"lvs_tlv", n.LVSTLV},
		{"contexts_dir", n.ContextsDir},
		{"mode", n.Mode},
		{"data_name", n.DataName},
		{"seed_file", n.SeedFile},
	} {
		if field.value == "" && (field.name != "seed_file" || n.Mode == ModeProduce) {
			return fmt.Errorf("config: %s is required", field.name)
		}
		if changeMeMarker.MatchString(field.value) || exampleHost.MatchString(field.value) {
			return fmt.Errorf("config: %s is still a placeholder; replace it before running", field.name)
		}
	}
	if n.Mode != ModeProduce && n.Mode != ModeConsume {
		return fmt.Errorf("config: mode must be %q or %q", ModeProduce, ModeConsume)
	}
	if err := validateForwarder(n.Forwarder); err != nil {
		return err
	}
	if err := validateNDNName("signer_identity", n.SignerIdentity); err != nil {
		return err
	}
	return validateNDNName("data_name", n.DataName)
}

func (c *PeerConfig) normalized() PeerConfig {
	n := *c
	n.Forwarder = strings.TrimSpace(n.Forwarder)
	n.KeychainDir = strings.TrimSpace(n.KeychainDir)
	n.SignerIdentity = strings.TrimSpace(n.SignerIdentity)
	n.TrustAnchorCert = strings.TrimSpace(n.TrustAnchorCert)
	n.LVSTLV = strings.TrimSpace(n.LVSTLV)
	n.ContextsDir = strings.TrimSpace(n.ContextsDir)
	n.Mode = strings.TrimSpace(n.Mode)
	n.DataName = strings.TrimSpace(n.DataName)
	n.SeedFile = strings.TrimSpace(n.SeedFile)
	return n
}

func validateForwarder(value string) error {
	if strings.HasPrefix(value, "wss://") {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "wss" || parsed.Host == "" || parsed.User != nil {
			return fmt.Errorf("config: forwarder must be a wss:// URL with a host or a Unix socket path")
		}
		return nil
	}
	if strings.HasPrefix(value, "unix://") {
		if strings.TrimSpace(strings.TrimPrefix(value, "unix://")) == "" {
			return fmt.Errorf("config: forwarder unix:// path is empty")
		}
		return nil
	}
	if strings.Contains(value, "://") {
		return fmt.Errorf("config: forwarder scheme is unsupported; use a wss:// URL or a Unix socket path")
	}
	return nil
}

func validateNDNName(field, value string) error {
	parsed, err := enc.NameFromStr(value)
	if err != nil || len(parsed) == 0 {
		return fmt.Errorf("config: %s must be a valid NDN name", field)
	}
	return nil
}

var (
	changeMeMarker = regexp.MustCompile(`(?i)(^|[^a-z0-9])change_me($|[^a-z0-9])`)
	exampleHost    = regexp.MustCompile(`(?i)(^|[^a-z0-9.-])([a-z0-9-]+\.)*example\.(com|org)($|[^a-z0-9.-])`)
)
