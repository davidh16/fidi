package infra

import "context"

// LinearAppCredentialsCheckerInterface checks the client ID and secret of a Linear app before the bridge saves them.
type LinearAppCredentialsCheckerInterface interface {
	CheckLinearAppCredentials(ctx context.Context, clientId string, clientSecret string) error
}

type LinearAppCredentialsChecker struct {
	apiBaseUrl string
}

func NewLinearAppCredentialsChecker(apiBaseUrl string) *LinearAppCredentialsChecker {
	return &LinearAppCredentialsChecker{
		apiBaseUrl: apiBaseUrl,
	}
}

// CheckLinearAppCredentials requests an access token, which also installs the app in the workspace.
func (linearAppCredentialsChecker *LinearAppCredentialsChecker) CheckLinearAppCredentials(ctx context.Context, clientId string, clientSecret string) error {
	_, err := NewLinearClient(linearAppCredentialsChecker.apiBaseUrl, clientId, clientSecret).getAccessToken(ctx)

	return err
}
