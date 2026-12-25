package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"raise/internal/platform"
)

func (p *Platform) CredentialKinds() []platform.CredentialKind {
	return []platform.CredentialKind{{
		Name: "personal_access_token",
		Description: "Personal access token with the read_api and read_repository scopes. " +
			"It is only used for repositories on its own GitLab instance.",
		Fields: []platform.Field{
			{Name: "base_url", Label: "GitLab URL (default https://gitlab.com)", Optional: true},
			{Name: "token", Label: "Token", Secret: true},
		},
	}}
}

// TestCredential identifies the token's user through GraphQL, the API mining
// uses, so a token without the read_api scope is rejected here.
func (p *Platform) TestCredential(ctx context.Context, c platform.Credential) (platform.TestResult, error) {
	host, err := credentialHost(c)
	if err != nil {
		return platform.TestResult{Reason: "base_url: " + err.Error()}, nil
	}
	if !slices.Contains(p.cfg.Hosts, host) {
		return platform.TestResult{Reason: fmt.Sprintf("base_url: %s is not an allowed GitLab host (GITLAB_HOSTS: %s)",
			host, strings.Join(p.cfg.Hosts, ", "))}, nil
	}
	resp, err := p.client.post(ctx, host, c.Field("token"), queryCurrentUser, nil)
	if err != nil {
		return platform.TestResult{}, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return platform.TestResult{Reason: "invalid, expired or revoked token"}, nil
	case http.StatusForbidden:
		return platform.TestResult{Reason: "token lacks the read_api scope"}, nil
	default:
		return platform.TestResult{}, fmt.Errorf("unexpected response from GitLab: %s", resp.Status)
	}
	var out struct {
		CurrentUser *gqlActor `json:"currentUser"`
	}
	if err := decode(resp.Body, &out); err != nil {
		return platform.TestResult{}, err
	}
	if out.CurrentUser == nil {
		return platform.TestResult{Reason: "the token doesn't identify a user"}, nil
	}
	result := platform.TestResult{OK: true, Identity: out.CurrentUser.Username}
	if q, ok := parseQuota(resp.Header, host); ok {
		result.Quotas = []platform.Quota{q}
	}
	return result, nil
}
