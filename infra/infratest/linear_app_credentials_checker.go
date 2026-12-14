package infratest

import "context"

// FakeLinearAppCredentialsChecker accepts every client ID and secret, unless CredentialsErr is set.
type FakeLinearAppCredentialsChecker struct {
	CredentialsErr  error
	CheckedClientId string
}

func (fakeChecker *FakeLinearAppCredentialsChecker) CheckLinearAppCredentials(ctx context.Context, clientId string, clientSecret string) error {
	fakeChecker.CheckedClientId = clientId

	return fakeChecker.CredentialsErr
}
