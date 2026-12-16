package enroll

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

const (
	defaultTimeout = 10 * time.Minute
	defaultAPIBase = "https://api.cloudflare.com/client/v4"
)

var (
	defaultResolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	resolverHostRE   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

// Config is the enrollment configuration. CA trust here is NDNCERT CA
// authentication, distinct from application trust anchors and contexts.
type Config struct {
	CARootCert  string           `yaml:"ca_root_cert"`
	TestbedURL  string           `yaml:"testbed_url"`
	Domain      string           `yaml:"domain"`
	Cloudflare  CloudflareConfig `yaml:"cloudflare"`
	Resolvers   []string         `yaml:"resolvers,omitempty"`
	KeychainDir string           `yaml:"keychain_dir"`
	Timeout     time.Duration    `yaml:"-"`
}

// CloudflareConfig configures the Cloudflare DNS API client.
type CloudflareConfig struct {
	APIToken string `yaml:"api_token"`
	ZoneID   string `yaml:"zone_id"`
	APIBase  string `yaml:"api_base,omitempty"`
}

type rawConfig struct {
	CARootCert  string           `yaml:"ca_root_cert"`
	TestbedURL  string           `yaml:"testbed_url"`
	Domain      string           `yaml:"domain"`
	Cloudflare  CloudflareConfig `yaml:"cloudflare"`
	Resolvers   []string         `yaml:"resolvers,omitempty"`
	KeychainDir string           `yaml:"keychain_dir"`
	Timeout     string           `yaml:"timeout"`
}

// LoadConfig reads, validates, and normalizes an enrollment YAML config.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: cannot read %s", path)
	}
	var raw rawConfig
	if err := yaml.UnmarshalWithOptions(data, &raw, yaml.Strict()); err != nil {
		return nil, fmt.Errorf("config: invalid YAML in %s", path)
	}

	if err := checkPlaceholders(raw); err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw.Timeout) == "" {
		return nil, fmt.Errorf("config: timeout is required")
	}
	timeout, err := time.ParseDuration(strings.TrimSpace(raw.Timeout))
	if err != nil || timeout <= 0 {
		return nil, fmt.Errorf("config: timeout must be a positive duration such as 10m")
	}

	cfg := &Config{
		CARootCert:  raw.CARootCert,
		TestbedURL:  raw.TestbedURL,
		Domain:      raw.Domain,
		Cloudflare:  raw.Cloudflare,
		Resolvers:   raw.Resolvers,
		KeychainDir: raw.KeychainDir,
		Timeout:     timeout,
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	normalized := cfg.normalized()
	return &normalized, nil
}

func checkPlaceholders(raw rawConfig) error {
	fields := []struct {
		name  string
		value string
	}{
		{"ca_root_cert", raw.CARootCert},
		{"testbed_url", raw.TestbedURL},
		{"domain", raw.Domain},
		{"cloudflare.api_token", raw.Cloudflare.APIToken},
		{"cloudflare.zone_id", raw.Cloudflare.ZoneID},
		{"cloudflare.api_base", raw.Cloudflare.APIBase},
		{"keychain_dir", raw.KeychainDir},
		{"timeout", raw.Timeout},
	}
	for _, field := range fields {
		if err := rejectPlaceholder(field.name, field.value); err != nil {
			return err
		}
	}
	for i, resolver := range raw.Resolvers {
		if err := rejectPlaceholder(fmt.Sprintf("resolvers[%d]", i), resolver); err != nil {
			return err
		}
	}
	return nil
}

func rejectPlaceholder(field, value string) error {
	lower := strings.ToLower(strings.TrimSpace(value))
	for _, marker := range []string{
		"change_me", "change-me", "changeme",
		"replace_me", "replace-me", "replaceme",
		"your_", "your-", "placeholder", "todo",
	} {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("config: %s is still a placeholder; replace it before running", field)
		}
	}
	for _, domain := range []string{"example.com", "example.org", "example.net"} {
		if strings.Contains(lower, domain) {
			return fmt.Errorf("config: %s is still a placeholder; replace it before running", field)
		}
	}
	return nil
}

// Validate checks the configuration without performing network I/O.
func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("config: nil config")
	}
	if err := rejectPlaceholder("ca_root_cert", c.CARootCert); err != nil {
		return err
	}
	if err := rejectPlaceholder("testbed_url", c.TestbedURL); err != nil {
		return err
	}
	if err := rejectPlaceholder("domain", c.Domain); err != nil {
		return err
	}
	if err := rejectPlaceholder("cloudflare.api_token", c.Cloudflare.APIToken); err != nil {
		return err
	}
	if err := rejectPlaceholder("cloudflare.zone_id", c.Cloudflare.ZoneID); err != nil {
		return err
	}
	if err := rejectPlaceholder("cloudflare.api_base", c.Cloudflare.APIBase); err != nil {
		return err
	}
	if err := rejectPlaceholder("keychain_dir", c.KeychainDir); err != nil {
		return err
	}
	for i, resolver := range c.Resolvers {
		if err := rejectPlaceholder(fmt.Sprintf("resolvers[%d]", i), resolver); err != nil {
			return err
		}
	}

	if strings.TrimSpace(c.CARootCert) == "" {
		return fmt.Errorf("config: ca_root_cert is required")
	}
	if strings.TrimSpace(c.KeychainDir) == "" {
		return fmt.Errorf("config: keychain_dir is required")
	}
	if strings.TrimSpace(c.Cloudflare.APIToken) == "" {
		return fmt.Errorf("config: cloudflare.api_token is required")
	}
	if strings.TrimSpace(c.Cloudflare.ZoneID) == "" {
		return fmt.Errorf("config: cloudflare.zone_id is required")
	}

	domain := canonicalDNSName(c.Domain)
	if domain == "" {
		return fmt.Errorf("config: domain is required")
	}
	if err := validateDomain(domain); err != nil {
		return err
	}

	testbed, err := url.Parse(strings.TrimSpace(c.TestbedURL))
	if err != nil || testbed.Scheme != "wss" || testbed.Host == "" {
		return fmt.Errorf("config: testbed_url must be a wss:// URL")
	}

	apiBase := strings.TrimSpace(c.Cloudflare.APIBase)
	if apiBase == "" {
		apiBase = defaultAPIBase
	}
	apiURL, err := url.Parse(apiBase)
	if err != nil || apiURL.Host == "" || apiURL.User != nil {
		return fmt.Errorf("config: cloudflare.api_base must be a valid URL")
	}
	if apiURL.Scheme != "https" && !(apiURL.Scheme == "http" && isLoopbackURL(apiURL)) {
		return fmt.Errorf("config: cloudflare.api_base must use https")
	}

	for i, resolver := range c.Resolvers {
		if _, err := normalizeResolver(resolver); err != nil {
			return fmt.Errorf("config: resolvers[%d] is not a valid resolver address", i)
		}
	}
	if c.Timeout < 0 {
		return fmt.Errorf("config: timeout must be a positive duration")
	}
	return nil
}

func (c *Config) normalized() Config {
	n := *c
	n.CARootCert = strings.TrimSpace(n.CARootCert)
	n.TestbedURL = strings.TrimSpace(n.TestbedURL)
	n.Domain = canonicalDNSName(n.Domain)
	n.Cloudflare.APIToken = strings.TrimSpace(n.Cloudflare.APIToken)
	n.Cloudflare.ZoneID = strings.TrimSpace(n.Cloudflare.ZoneID)
	n.Cloudflare.APIBase = strings.TrimRight(strings.TrimSpace(n.Cloudflare.APIBase), "/")
	if n.Cloudflare.APIBase == "" {
		n.Cloudflare.APIBase = defaultAPIBase
	}
	if len(n.Resolvers) == 0 {
		n.Resolvers = append([]string(nil), defaultResolvers...)
	} else {
		resolvers := make([]string, 0, len(n.Resolvers))
		for _, resolver := range n.Resolvers {
			normalized, err := normalizeResolver(resolver)
			if err != nil {
				continue
			}
			resolvers = append(resolvers, normalized)
		}
		n.Resolvers = resolvers
	}
	if n.Timeout == 0 {
		n.Timeout = defaultTimeout
	}
	return n
}

func canonicalDNSName(name string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
}

func validateDomain(domain string) error {
	if len(domain) == 0 || len(domain) > 253 {
		return fmt.Errorf("config: domain must be a DNS name of at most 253 characters")
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 {
			return fmt.Errorf("config: domain contains an invalid label")
		}
		if !resolverHostRE.MatchString(label) {
			return fmt.Errorf("config: domain is not a valid RFC 1123 DNS name")
		}
	}
	return nil
}

func normalizeResolver(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("empty resolver")
	}
	if host, port, err := net.SplitHostPort(value); err == nil {
		if host == "" || port == "" {
			return "", fmt.Errorf("invalid resolver")
		}
		number, err := strconv.Atoi(port)
		if err != nil || number <= 0 || number > 65535 {
			return "", fmt.Errorf("invalid resolver port")
		}
		return net.JoinHostPort(host, port), nil
	}
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		value = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
	}
	if ip := net.ParseIP(value); ip != nil {
		return net.JoinHostPort(ip.String(), "53"), nil
	}
	if strings.ContainsAny(value, ":/[]") || !resolverHostRE.MatchString(value) {
		return "", fmt.Errorf("invalid resolver")
	}
	return net.JoinHostPort(value, "53"), nil
}

func isLoopbackURL(u *url.URL) bool {
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
