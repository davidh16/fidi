package infra

import (
	"context"
	"net/http"
	"net/url"
)

// GithubWebBaseUrl is the GitHub website, where a person creates and installs GitHub Apps.
const GithubWebBaseUrl = "https://github.com"

type GithubAppManifestClientInterface interface {
	// ConvertGithubAppManifestCode returns the new app of the one-time code that GitHub gives after a person creates the app.
	ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*CreatedGithubApp, error)
}

// GithubAppManifest describes a GitHub App that GitHub creates in the manifest flow.
type GithubAppManifest struct {
	Name               string            `json:"name"`
	Url                string            `json:"url"`
	Description        string            `json:"description"`
	RedirectUrl        string            `json:"redirect_url"`
	Public             bool              `json:"public"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events"`
}

// CreatedGithubApp is a GitHub App that the manifest flow created, with its only private key.
type CreatedGithubApp struct {
	Id            int64  `json:"id"`
	Slug          string `json:"slug"`
	HtmlUrl       string `json:"html_url"`
	PrivateKeyPem string `json:"pem"`
}

// GithubAppManifestClient creates GitHub Apps with the manifest flow, which needs no login.
type GithubAppManifestClient struct {
	githubApiClient
}

func NewGithubAppManifestClient(apiBaseUrl string) *GithubAppManifestClient {
	return &GithubAppManifestClient{
		githubApiClient: newGithubApiClient(apiBaseUrl),
	}
}

func (githubAppManifestClient *GithubAppManifestClient) ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*CreatedGithubApp, error) {
	createdGithubApp := new(CreatedGithubApp)

	conversionRequest := githubApiRequest{
		method:  http.MethodPost,
		apiPath: "/app-manifests/" + url.PathEscape(manifestCode) + "/conversions",
	}

	if err := githubAppManifestClient.doJson(ctx, conversionRequest, createdGithubApp); err != nil {
		return nil, err
	}

	return createdGithubApp, nil
}
