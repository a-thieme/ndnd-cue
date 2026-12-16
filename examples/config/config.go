// Package config loads and validates the example publisher and peer configs.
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

// PublisherConfig configures the example context publisher.
type PublisherConfig struct {
	Forwarder      string   `yaml:"forwarder"`
	KeychainDir    string   `yaml:"keychain_dir"`
	SignerIdentity string   `yaml:"signer_identity"`
	ContextFiles   []string `yaml:"context_files"`
	RoutablePrefix string   `yaml:"routable_prefix,omitempty"`
}

// PeerConfig configures the example producer/consumer peer.
type PeerConfig struct {
	Forwarder       string `yaml:"forwarder"`
	KeychainDir     string `yaml:"keychain_dir"`
	SignerIdentity  string `yaml:"signer_identity"`
	TrustAnchorCert string `yaml:"trust_anchor_cert"`
	LVSTLV          string `yaml:"lvs_tlv"`
	Policy          string `yaml:"policy"`
	Mode            string `yaml:"mode"`
	DataName        string `yaml:"data_name"`
	SeedFile        string `yaml:"seed_file,omitempty"`
}

// LoadPublisherConfig reads, validates, and normalizes a publisher YAML config.
func LoadPublisherConfig(path string) (*PublisherConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: cannot read %s", path)
	}
	var cfg PublisherConfig
	if err := yaml.UnmarshalWithOptions(data, &cfg, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("config: invalid YAML in %s", path)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	normalized := cfg.normalized()
	return &normalized, nil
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

// Validate checks a publisher config without network or filesystem access
// beyond the config file itself.
func (c *PublisherConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("config: nil publisher config")
	}
	if err := rejectPlaceholder("forwarder", c.Forwarder); err != nil {
		return err
	}
	if err := rejectPlaceholder("keychain_dir", c.KeychainDir); err != nil {
		return err
	}
	if err := rejectPlaceholder("signer_identity", c.SignerIdentity); err != nil {
		return err
	}
	if err := rejectPlaceholder("routable_prefix", c.RoutablePrefix); err != nil {
		return err
	}
	for i, file := range c.ContextFiles {
		if err := rejectPlaceholder(fmt.Sprintf("context_files[%d]", i), file); err != nil {
			return err
		}
		if strings.TrimSpace(file) == "" {
			return fmt.Errorf("config: context_files[%d] is required", i)
		}
	}
	if strings.TrimSpace(c.Forwarder) == "" {
		return fmt.Errorf("config: forwarder is required")
	}
	if strings.TrimSpace(c.KeychainDir) == "" {
		return fmt.Errorf("config: keychain_dir is required")
	}
	if strings.TrimSpace(c.SignerIdentity) == "" {
		return fmt.Errorf("config: signer_identity is required")
	}
	if len(c.ContextFiles) == 0 {
		return fmt.Errorf("config: context_files must list at least one context file")
	}
	if err := validateForwarder(c.Forwarder); err != nil {
		return err
	}
	if err := validateNDNName("signer_identity", c.SignerIdentity); err != nil {
		return err
	}
	if strings.TrimSpace(c.RoutablePrefix) != "" {
		if err := validateNDNName("routable_prefix", c.RoutablePrefix); err != nil {
			return err
		}
	}
	return nil
}

func (c *PublisherConfig) normalized() PublisherConfig {
	n := *c
	n.Forwarder = strings.TrimSpace(n.Forwarder)
	n.KeychainDir = strings.TrimSpace(n.KeychainDir)
	n.SignerIdentity = strings.TrimSpace(n.SignerIdentity)
	n.RoutablePrefix = strings.TrimSpace(n.RoutablePrefix)
	n.ContextFiles = make([]string, len(c.ContextFiles))
	for i, file := range c.ContextFiles {
		n.ContextFiles[i] = strings.TrimSpace(file)
	}
	return n
}

// Validate checks a peer config without network or filesystem access beyond
// the config file itself.
func (c *PeerConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("config: nil peer config")
	}
	if err := rejectPlaceholder("forwarder", c.Forwarder); err != nil {
		return err
	}
	if err := rejectPlaceholder("keychain_dir", c.KeychainDir); err != nil {
		return err
	}
	if err := rejectPlaceholder("signer_identity", c.SignerIdentity); err != nil {
		return err
	}
	if err := rejectPlaceholder("trust_anchor_cert", c.TrustAnchorCert); err != nil {
		return err
	}
	if err := rejectPlaceholder("lvs_tlv", c.LVSTLV); err != nil {
		return err
	}
	if err := rejectPlaceholder("policy", c.Policy); err != nil {
		return err
	}
	if err := rejectPlaceholder("mode", c.Mode); err != nil {
		return err
	}
	if err := rejectPlaceholder("data_name", c.DataName); err != nil {
		return err
	}
	if err := rejectPlaceholder("seed_file", c.SeedFile); err != nil {
		return err
	}

	if strings.TrimSpace(c.Forwarder) == "" {
		return fmt.Errorf("config: forwarder is required")
	}
	if strings.TrimSpace(c.KeychainDir) == "" {
		return fmt.Errorf("config: keychain_dir is required")
	}
	if strings.TrimSpace(c.SignerIdentity) == "" {
		return fmt.Errorf("config: signer_identity is required")
	}
	if strings.TrimSpace(c.TrustAnchorCert) == "" {
		return fmt.Errorf("config: trust_anchor_cert is required")
	}
	if strings.TrimSpace(c.LVSTLV) == "" {
		return fmt.Errorf("config: lvs_tlv is required")
	}
	if strings.TrimSpace(c.Policy) == "" {
		return fmt.Errorf("config: policy is required")
	}
	mode := strings.TrimSpace(c.Mode)
	if mode == "" {
		return fmt.Errorf("config: mode is required")
	}
	if mode != ModeProduce && mode != ModeConsume {
		return fmt.Errorf("config: mode must be %q or %q", ModeProduce, ModeConsume)
	}
	if strings.TrimSpace(c.DataName) == "" {
		return fmt.Errorf("config: data_name is required")
	}
	if mode == ModeProduce && strings.TrimSpace(c.SeedFile) == "" {
		return fmt.Errorf("config: seed_file is required in produce mode")
	}
	if err := validateForwarder(c.Forwarder); err != nil {
		return err
	}
	if err := validateNDNName("signer_identity", c.SignerIdentity); err != nil {
		return err
	}
	if err := validateNDNName("data_name", c.DataName); err != nil {
		return err
	}
	return nil
}

func (c *PeerConfig) normalized() PeerConfig {
	n := *c
	n.Forwarder = strings.TrimSpace(n.Forwarder)
	n.KeychainDir = strings.TrimSpace(n.KeychainDir)
	n.SignerIdentity = strings.TrimSpace(n.SignerIdentity)
	n.TrustAnchorCert = strings.TrimSpace(n.TrustAnchorCert)
	n.LVSTLV = strings.TrimSpace(n.LVSTLV)
	n.Policy = strings.TrimSpace(n.Policy)
	n.Mode = strings.TrimSpace(n.Mode)
	n.DataName = strings.TrimSpace(n.DataName)
	n.SeedFile = strings.TrimSpace(n.SeedFile)
	return n
}

func validateForwarder(raw string) error {
	value := strings.TrimSpace(raw)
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
	if value == "" {
		return fmt.Errorf("config: forwarder is required")
	}
	return nil
}

func validateNDNName(field, raw string) error {
	parsed, err := enc.NameFromStr(strings.TrimSpace(raw))
	if err != nil || len(parsed) == 0 {
		return fmt.Errorf("config: %s must be a valid NDN name", field)
	}
	return nil
}

var (
	changeMeMarker = regexp.MustCompile(`(?i)(^|[^a-z0-9])change_me($|[^a-z0-9])`)
	exampleHost    = regexp.MustCompile(`(?i)(^|[^a-z0-9.-])([a-z0-9-]+\.)*example\.(com|org)($|[^a-z0-9.-])`)
)

// rejectPlaceholder rejects only explicit example placeholders: the CHANGE_ME
// marker, example.com/example.org hosts, and the exact placeholder strings
// used in the example YAML files.
func rejectPlaceholder(field, value string) error {
	lower := strings.ToLower(strings.TrimSpace(value))
	for _, exact := range []string{
		"wss://change_me.example.net/ws",
		"./change_me_keychain",
		"/ndn/change_me.example.com",
		"change_me/context.cue",
		"change_me/trust.root.cert",
		"change_me/schema.lvs.tlv",
		"change_me/policy.cue",
		"/change_me/data",
		"change_me/seed.json",
		"change_me/testbed.root.cert",
		"change_me.example.com",
		"change_me.example.net",
		"change_me_cloudflare_api_token",
		"change_me_cloudflare_zone_id",
		"change_me_resolver",
	} {
		if lower == exact {
			return fmt.Errorf("config: %s is still a placeholder; replace it before running", field)
		}
	}
	if changeMeMarker.MatchString(lower) || exampleHost.MatchString(lower) {
		return fmt.Errorf("config: %s is still a placeholder; replace it before running", field)
	}
	return nil
}
