package enroll

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const cloudflareTTL = 60

// DNSRecord is the subset of a Cloudflare DNS record used for TXT checks.
type DNSRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

// CloudflareClient is a minimal Cloudflare DNS API client for TXT records.
type CloudflareClient struct {
	baseURL string
	zoneID  string
	token   string
	client  *http.Client
}

// NewCloudflareClient constructs a Cloudflare client with validated settings.
func NewCloudflareClient(cfg CloudflareConfig, httpClient *http.Client) (*CloudflareClient, error) {
	if strings.TrimSpace(cfg.APIToken) == "" {
		return nil, fmt.Errorf("config: cloudflare.api_token is required")
	}
	if strings.TrimSpace(cfg.ZoneID) == "" {
		return nil, fmt.Errorf("config: cloudflare.zone_id is required")
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.APIBase), "/")
	if base == "" {
		base = defaultAPIBase
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return nil, fmt.Errorf("config: cloudflare.api_base must be a valid URL")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackURL(parsed)) {
		return nil, fmt.Errorf("config: cloudflare.api_base must use https")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &CloudflareClient{
		baseURL: base,
		zoneID:  strings.TrimSpace(cfg.ZoneID),
		token:   strings.TrimSpace(cfg.APIToken),
		client:  httpClient,
	}, nil
}

// ListTXT returns Cloudflare TXT records matching name. The response body is
// never included in returned errors.
func (c *CloudflareClient) ListTXT(ctx context.Context, name string) ([]DNSRecord, error) {
	query := url.Values{}
	query.Set("type", "TXT")
	query.Set("name", name)
	query.Set("match", "all")
	path := "/zones/" + url.PathEscape(c.zoneID) + "/dns_records?" + query.Encode()
	body, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Success *bool           `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("Cloudflare request failed: invalid response")
	}
	if envelope.Success != nil && !*envelope.Success {
		return nil, fmt.Errorf("Cloudflare request failed: API reported failure")
	}
	if len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return nil, nil
	}
	var records []DNSRecord
	if err := json.Unmarshal(envelope.Result, &records); err != nil {
		return nil, fmt.Errorf("Cloudflare request failed: invalid response")
	}
	return records, nil
}

// CreateTXT creates one TXT record with TTL 60 and returns its server ID.
func (c *CloudflareClient) CreateTXT(ctx context.Context, name, content string) (string, error) {
	payload := struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		Content string `json:"content"`
		TTL     int    `json:"ttl"`
		Proxied bool   `json:"proxied"`
	}{
		Type:    "TXT",
		Name:    name,
		Content: "\"" + content + "\"",
		TTL:     cloudflareTTL,
		Proxied: false,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("Cloudflare request failed")
	}
	path := "/zones/" + url.PathEscape(c.zoneID) + "/dns_records"
	body, err := c.do(ctx, http.MethodPost, path, data)
	if err != nil {
		return "", err
	}
	var envelope struct {
		Success *bool     `json:"success"`
		Result  DNSRecord `json:"result"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return "", fmt.Errorf("Cloudflare request failed: invalid response")
	}
	if envelope.Success != nil && !*envelope.Success {
		return "", fmt.Errorf("Cloudflare request failed: API reported failure")
	}
	if strings.TrimSpace(envelope.Result.ID) == "" {
		return "", fmt.Errorf("Cloudflare request failed: missing record id")
	}
	return envelope.Result.ID, nil
}

// DeleteRecord deletes exactly the record ID returned by CreateTXT.
func (c *CloudflareClient) DeleteRecord(ctx context.Context, recordID string) error {
	recordID = strings.TrimSpace(recordID)
	if recordID == "" {
		return fmt.Errorf("Cloudflare request failed: missing record id")
	}
	path := "/zones/" + url.PathEscape(c.zoneID) + "/dns_records/" + url.PathEscape(recordID)
	_, err := c.do(ctx, http.MethodDelete, path, nil)
	return err
}

func (c *CloudflareClient) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("Cloudflare request failed")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Cloudflare request failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, fmt.Errorf("Cloudflare request failed (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("Cloudflare request failed")
	}
	return data, nil
}
