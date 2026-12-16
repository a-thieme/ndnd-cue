package enroll

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	dnsChallengePrefix   = "_ndncert-challenge"
	defaultPollTimeout   = 30 * time.Second
	defaultPollInterval  = 2 * time.Second
	defaultOperationTime = 15 * time.Second
	cleanupTimeout       = 30 * time.Second
)

// LookupTXTFunc looks up TXT strings for a DNS name.
type LookupTXTFunc func(ctx context.Context, name string) ([]string, error)

// ChallengeConfig configures DNS-01 challenge handling.
type ChallengeConfig struct {
	Domain           string
	Cloudflare       CloudflareConfig
	Resolvers        []string
	HTTPClient       *http.Client
	LookupTXT        LookupTXTFunc
	Context          context.Context
	PollTimeout      time.Duration
	PollInterval     time.Duration
	OperationTimeout time.Duration
}

// DNSChallenge creates and cleans up one scoped DNS-01 TXT record. It only
// creates records at _ndncert-challenge.<domain> and only deletes IDs returned
// by its own create call.
type DNSChallenge struct {
	domain        string
	recordName    string
	cf            *CloudflareClient
	lookup        LookupTXTFunc
	resolvers     []*net.Resolver
	baseContext   context.Context
	pollTimeout   time.Duration
	pollInterval  time.Duration
	operationTime time.Duration
	createMu      sync.Mutex
	mu            sync.Mutex
	err           error
	createdIDs    []string
	createdValue  string
	deletedIDs    map[string]bool
}

// NewDNSChallenge validates settings and builds a self-contained challenge.
func NewDNSChallenge(cfg ChallengeConfig) (*DNSChallenge, error) {
	domain := canonicalDNSName(cfg.Domain)
	if domain == "" {
		return nil, fmt.Errorf("config: domain is required")
	}
	if err := validateDomain(domain); err != nil {
		return nil, err
	}
	cf, err := NewCloudflareClient(cfg.Cloudflare, cfg.HTTPClient)
	if err != nil {
		return nil, err
	}

	var resolverList []string
	if len(cfg.Resolvers) == 0 {
		resolverList = append([]string(nil), defaultResolvers...)
	} else {
		resolverList = make([]string, 0, len(cfg.Resolvers))
		for i, value := range cfg.Resolvers {
			normalized, err := normalizeResolver(value)
			if err != nil {
				return nil, fmt.Errorf("config: resolvers[%d] is not a valid resolver address", i)
			}
			resolverList = append(resolverList, normalized)
		}
	}

	pollTimeout := cfg.PollTimeout
	if pollTimeout == 0 {
		pollTimeout = defaultPollTimeout
	}
	if pollTimeout < 0 {
		return nil, fmt.Errorf("enroll: poll timeout must be positive")
	}
	pollInterval := cfg.PollInterval
	if pollInterval == 0 {
		pollInterval = defaultPollInterval
	}
	if pollInterval <= 0 {
		return nil, fmt.Errorf("enroll: poll interval must be positive")
	}
	operationTime := cfg.OperationTimeout
	if operationTime == 0 {
		operationTime = defaultOperationTime
	}
	if operationTime <= 0 {
		return nil, fmt.Errorf("enroll: operation timeout must be positive")
	}

	baseContext := cfg.Context
	if baseContext == nil {
		baseContext = context.Background()
	}

	challenge := &DNSChallenge{
		domain:        domain,
		recordName:    dnsChallengePrefix + "." + domain,
		cf:            cf,
		lookup:        cfg.LookupTXT,
		baseContext:   baseContext,
		pollTimeout:   pollTimeout,
		pollInterval:  pollInterval,
		operationTime: operationTime,
		deletedIDs:    make(map[string]bool),
	}
	if challenge.lookup == nil {
		for _, addr := range resolverList {
			resolverAddr := addr
			challenge.resolvers = append(challenge.resolvers, &net.Resolver{
				PreferGo: true,
				Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
					var dialer net.Dialer
					return dialer.DialContext(ctx, "udp", resolverAddr)
				},
			})
		}
	}
	return challenge, nil
}

// RecordName returns the exact TXT owner name this challenge may write.
func (c *DNSChallenge) RecordName() string {
	if c == nil {
		return ""
	}
	return c.recordName
}

// Preflight refuses to start if any TXT record already exists at the target
// name. It never modifies or deletes existing records.
func (c *DNSChallenge) Preflight(ctx context.Context) error {
	if c == nil || c.cf == nil {
		return fmt.Errorf("enroll: unconfigured DNS challenge")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opCtx, cancel := context.WithTimeout(ctx, c.operationTime)
	defer cancel()
	records, err := c.cf.ListTXT(opCtx, c.recordName)
	if err != nil {
		return fmt.Errorf("enroll: check existing TXT record: %w", err)
	}
	for _, record := range records {
		if record.Type != "" && !strings.EqualFold(record.Type, "TXT") {
			continue
		}
		if canonicalDNSName(record.Name) != c.recordName {
			continue
		}
		return fmt.Errorf("enroll: TXT record already exists at %s; refusing to modify existing records", c.recordName)
	}
	return nil
}

// Confirm implements ndnd ChallengeDns.ConfirmationCallback semantics. It
// returns "ready" only after the exact TXT value resolves, otherwise "" and
// stores the real error for Err.
func (c *DNSChallenge) Confirm(recordName, expectedValue, status string) string {
	if c == nil {
		return ""
	}
	if c.Err() != nil {
		return ""
	}
	if err := c.validateRecordName(recordName); err != nil {
		c.setErr(err)
		return ""
	}
	if expectedValue == "" {
		c.setErr(fmt.Errorf("enroll: CA supplied an empty DNS challenge value"))
		return ""
	}

	switch status {
	case "need-record":
		if err := c.ensureRecord(expectedValue); err != nil {
			c.setErr(err)
			return ""
		}
		if err := c.waitForExpected(expectedValue, false); err != nil {
			c.setErr(err)
			return ""
		}
	case "wrong-record":
		if err := c.waitForExpected(expectedValue, true); err != nil {
			c.setErr(err)
			return ""
		}
	default:
		c.setErr(fmt.Errorf("enroll: unexpected DNS challenge status %q", status))
		return ""
	}
	return "ready"
}

func (c *DNSChallenge) validateRecordName(recordName string) error {
	got := canonicalDNSName(recordName)
	if got != c.recordName {
		return fmt.Errorf("enroll: wrong DNS challenge record name %q (want %q)", recordName, c.recordName)
	}
	return nil
}

func (c *DNSChallenge) ensureRecord(expectedValue string) error {
	c.createMu.Lock()
	defer c.createMu.Unlock()

	c.mu.Lock()
	if c.createdValue != "" {
		same := c.createdValue == expectedValue
		c.mu.Unlock()
		if !same {
			return fmt.Errorf("enroll: DNS challenge record already created for a different value")
		}
		return nil
	}
	c.mu.Unlock()

	opCtx, cancel := context.WithTimeout(c.baseContext, c.operationTime)
	defer cancel()
	id, err := c.cf.CreateTXT(opCtx, c.recordName, expectedValue)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.createdIDs = append(c.createdIDs, id)
	c.createdValue = expectedValue
	c.mu.Unlock()
	return nil
}

func (c *DNSChallenge) waitForExpected(expectedValue string, delayFirst bool) error {
	pollCtx, cancel := context.WithTimeout(c.baseContext, c.pollTimeout)
	defer cancel()

	if delayFirst {
		if err := sleepContext(pollCtx, c.pollInterval); err != nil {
			return fmt.Errorf("enroll: waiting for TXT record %s: %v", c.recordName, err)
		}
	}

	var lastErr error
	for {
		if err := pollCtx.Err(); err != nil {
			if lastErr != nil {
				return fmt.Errorf("enroll: waiting for TXT record %s: %w", c.recordName, lastErr)
			}
			return fmt.Errorf("enroll: TXT record %s did not resolve to the expected value before timeout", c.recordName)
		}
		ok, err := c.pollOnce(pollCtx, expectedValue)
		if err == nil && ok {
			return nil
		}
		if err != nil {
			lastErr = err
		}
		if err := sleepContext(pollCtx, c.pollInterval); err != nil {
			if lastErr != nil {
				return fmt.Errorf("enroll: waiting for TXT record %s: %w", c.recordName, lastErr)
			}
			return fmt.Errorf("enroll: TXT record %s did not resolve to the expected value before timeout", c.recordName)
		}
	}
}

func (c *DNSChallenge) pollOnce(ctx context.Context, expectedValue string) (bool, error) {
	if c.lookup != nil {
		records, err := c.lookup(ctx, c.recordName)
		if err != nil {
			return false, err
		}
		return strings.Join(records, "") == expectedValue, nil
	}

	var lastErr error
	sawResponse := false
	for _, resolver := range c.resolvers {
		queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		records, err := resolver.LookupTXT(queryCtx, c.recordName)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		sawResponse = true
		if strings.Join(records, "") == expectedValue {
			return true, nil
		}
	}
	if !sawResponse && lastErr != nil {
		return false, lastErr
	}
	return false, nil
}

// CreatedIDs returns a copy of server-returned record IDs created by this run.
func (c *DNSChallenge) CreatedIDs() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.createdIDs...)
}

// Err returns the first real callback error, if any.
func (c *DNSChallenge) Err() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *DNSChallenge) setErr(err error) {
	if err == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
}

// Cleanup deletes every record this run created using only server IDs from
// CreateTXT. The caller should pass a fresh bounded context, not the failed
// enrollment context.
func (c *DNSChallenge) Cleanup(ctx context.Context) error {
	if c == nil || c.cf == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()

	c.mu.Lock()
	ids := append([]string(nil), c.createdIDs...)
	c.mu.Unlock()

	var errs []error
	for _, id := range ids {
		c.mu.Lock()
		alreadyDeleted := c.deletedIDs[id]
		c.mu.Unlock()
		if alreadyDeleted {
			continue
		}
		if err := cleanupCtx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if err := c.cf.DeleteRecord(cleanupCtx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		c.mu.Lock()
		c.deletedIDs[id] = true
		c.mu.Unlock()
	}
	if len(errs) > 0 {
		return fmt.Errorf("enroll: cleanup TXT records: %w", errors.Join(errs...))
	}
	return nil
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
