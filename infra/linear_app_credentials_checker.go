package infra

import "context"

// LinearAppCredentialsCheckerInterface checks the client ID and secret of a Linear app before the bridge saves them.
type LinearAppCredentialsCheckerInterface interface {
	CheckLinearAppCredentials(ctx context.Context, clientId string, clientSecret string) error
}

type LinearAppCredentialsChecker struct {
	apiBaseURL string
}

func NewLinearAppCredentialsChecker(apiBaseURL string) *LinearAppCredentialsChecker {
	return &LinearAppCredentialsChecker{
		apiBaseURL: apiBaseURL,
	}
}

// CheckLinearAppCredentials requests an access token. The request also installs the app in the workspace.
func (linearAppCredentialsChecker *LinearAppCredentialsChecker) CheckLinearAppCredentials(ctx context.Context, clientId string, clientSecret string) error {
	_, err := NewLinearClient(linearAppCredentialsChecker.apiBaseURL, clientId, clientSecret).getAccessToken(ctx)

	return err
}
