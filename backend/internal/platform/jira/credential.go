package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"raise/internal/platform"
)

func (p *Platform) CredentialKinds() []platform.CredentialKind {
	return []platform.CredentialKind{{
		Name: "api_token",
		Description: "Atlassian account email plus an API token (id.atlassian.com → Security → API tokens). " +
			"A token belongs to the account, so it is used on every allowed Jira Cloud site the account can open.",
		Fields: []platform.Field{
			{Name: "base_url", Label: "Site to test the token on, e.g. https://your-org.atlassian.net"},
			{Name: "email", Label: "Account email"},
			{Name: "token", Label: "API token", Secret: true},
		},
	}}
}

// TestCredential calls /myself directly, bypassing the pool: it must use the
// credential under test.
func (p *Platform) TestCredential(ctx context.Context, c platform.Credential) (platform.TestResult, error) {
	base, err := NormalizeSite(c.Field("base_url"))
	if err != nil {
		return platform.TestResult{OK: false, Reason: "base_url: " + err.Error()}, nil
	}
	if host := strings.TrimPrefix(base, "https://"); !AllowedHost(host, p.cfg.Hosts) {
		return platform.TestResult{OK: false, Reason: "base_url: " + host + " is not an allowed Jira host (JIRA_HOSTS)"}, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/rest/api/3/myself", nil)
	if err != nil {
		return platform.TestResult{}, err
	}
	setHeaders(req, c)
	resp, err := p.deps.HTTP.Do(req)
	if err != nil {
		return platform.TestResult{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return platform.TestResult{OK: false, Reason: "email/token rejected by " + base}, nil
	case http.StatusNotFound:
		return platform.TestResult{OK: false, Reason: "no Jira site at " + base}, nil
	default:
		return platform.TestResult{}, fmt.Errorf("unexpected response from Jira: %s", resp.Status)
	}
	var me struct {
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		return platform.TestResult{}, err
	}
	return platform.TestResult{OK: true, Identity: me.DisplayName}, nil
}
