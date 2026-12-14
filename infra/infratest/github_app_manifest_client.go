package infratest

import (
	"context"

	"github.com/davidh16/fidi/infra"
)

// FakeGithubAppManifestClient returns CreatedGithubApp and ConversionErr, and records the last manifest code.
type FakeGithubAppManifestClient struct {
	CreatedGithubApp *infra.CreatedGithubApp
	ConversionErr    error
	LastManifestCode string
}

func (fakeClient *FakeGithubAppManifestClient) ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*infra.CreatedGithubApp, error) {
	fakeClient.LastManifestCode = manifestCode

	return fakeClient.CreatedGithubApp, fakeClient.ConversionErr
}
