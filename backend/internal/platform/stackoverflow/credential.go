package stackoverflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"raise/internal/platform"
)

func (p *Platform) CredentialKinds() []platform.CredentialKind {
	return []platform.CredentialKind{{
		Name: "app_key",
		Description: "Stack Apps key (stackapps.com/apps/oauth/register), optionally with an access token. " +
			"Keys without a token share one daily quota per IP; a token gets its own.",
		Fields: []platform.Field{
			{Name: "key", Label: "App key", Secret: true},
			{Name: "access_token", Label: "Access token", Secret: true, Optional: true},
		},
	}}
}

// TestCredential calls /info directly, bypassing the pool (it must use the
// credential under test). The response also reports the daily quota.
func (p *Platform) TestCredential(ctx context.Context, c platform.Credential) (platform.TestResult, error) {
	q := url.Values{"site": {site}}
	setAuth(q, c)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.client.base+"/info?"+q.Encode(), nil)
	if err != nil {
		return platform.TestResult{}, redactError("/info", err, c)
	}
	resp, err := p.deps.HTTP.Do(req)
	if err != nil {
		return platform.TestResult{}, redactError("/info", err, c)
	}
	defer resp.Body.Close()
	var w wrapper
	if err := json.NewDecoder(resp.Body).Decode(&w); err != nil {
		return platform.TestResult{}, fmt.Errorf("unexpected response from Stack Exchange: %s", resp.Status)
	}
	if w.ErrorID != 0 {
		return platform.TestResult{OK: false, Reason: w.ErrorName + ": " + w.ErrorMessage}, nil
	}
	return platform.TestResult{
		OK: true,
		Quotas: []platform.Quota{{
			Scope: scope, RequestLimit: w.QuotaMax, RequestsRemaining: w.QuotaRemaining, ResetsAt: nextQuotaReset(p.client.now()),
		}},
	}, nil
}
