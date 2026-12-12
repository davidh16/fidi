package infra

import (
	"context"
	"net/http"
	"net/url"
)

// GithubWebBaseURL is the GitHub website, where a person creates and installs GitHub Apps.
const GithubWebBaseURL = "https://github.com"

type GithubAppManifestClientInterface interface {
	// ConvertGithubAppManifestCode returns the new app of the one-time code that GitHub gives after a person creates the app.
	ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*CreatedGithubApp, error)
}

// GithubAppManifest describes a GitHub App that GitHub creates in the manifest flow.
type GithubAppManifest struct {
	Name               string            `json:"name"`
	URL                string            `json:"url"`
	Description        string            `json:"description"`
	RedirectURL        string            `json:"redirect_url"`
	Public             bool              `json:"public"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events"`
}

// CreatedGithubApp is a GitHub App that the manifest flow created. PrivateKeyPEM is its only private key.
type CreatedGithubApp struct {
	Id            int64  `json:"id"`
	Slug          string `json:"slug"`
	HtmlURL       string `json:"html_url"`
	PrivateKeyPEM string `json:"pem"`
}

// GithubAppManifestClient creates GitHub Apps with the manifest flow. It needs no login, because the one-time code is the credential.
type GithubAppManifestClient struct {
	githubAPIClient
}

func NewGithubAppManifestClient(apiBaseURL string) *GithubAppManifestClient {
	return &GithubAppManifestClient{
		githubAPIClient: newGithubAPIClient(apiBaseURL),
	}
}

func (githubAppManifestClient *GithubAppManifestClient) ConvertGithubAppManifestCode(ctx context.Context, manifestCode string) (*CreatedGithubApp, error) {
	createdGithubApp := new(CreatedGithubApp)

	err := githubAppManifestClient.doJSON(
		ctx,
		http.MethodPost,
		"/app-manifests/"+url.PathEscape(manifestCode)+"/conversions",
		"",
		nil,
		createdGithubApp,
	)
	if err != nil {
		return nil, err
	}

	return createdGithubApp, nil
}
