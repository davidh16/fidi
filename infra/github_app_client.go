package infra

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const GithubAPIBaseURL = "https://api.github.com"

const githubRequestTimeout = 10 * time.Second

// The install page of an app. On it, the person installs the app, or adds repositories to an installation.
const githubAppInstallPageURLFormat = "https://github.com/apps/%s/installations/new"

// GitHub accepts an app JWT for at most 10 minutes. The start lies in the past, for clock drift.
const (
	githubAppJWTBackdate = time.Minute
	githubAppJWTLifetime = 9 * time.Minute
)

// ErrGithubAppNotInstalled means that the app has no installation that includes the repository.
var ErrGithubAppNotInstalled = errors.New("the GitHub App is not installed on the repository")

type GithubAppClientInterface interface {
	CreateInstallationToken(ctx context.Context, githubRepository string) (*GithubInstallationToken, error)
	GetBotIdentity(ctx context.Context) (*GithubBotIdentity, error)
	// GetAppInstallPageURL returns the GitHub page that installs the app on more repositories.
	GetAppInstallPageURL(ctx context.Context) (string, error)
	IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error)
	// SetRepositoryWebhook points the repository webhook with the same URL path at repositoryWebhook.URL, or creates one.
	SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *GithubRepositoryWebhook) error
	// DeleteRepositoryWebhook deletes each webhook of githubRepository whose address is webhookURL.
	DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookURL string) error
}

// GithubRepositoryWebhook is a webhook of one repository. Events apply only to a new webhook.
type GithubRepositoryWebhook struct {
	URL    string
	Secret string
	Events []string
}

// GithubInstallationToken lets its holder act as the app on one repository.
type GithubInstallationToken struct {
	Token     string
	ExpiresAt time.Time
}

// GithubBotIdentity is the GitHub user that shows the work of the app, such as "claude-agent[bot]".
type GithubBotIdentity struct {
	Login string
	Email string
}

// GithubAPIError is an answer of the GitHub API with a status outside 2xx.
type GithubAPIError struct {
	StatusCode   int
	ResponseBody string
}

func (githubAPIError *GithubAPIError) Error() string {
	return fmt.Sprintf("GitHub answered %d: %s", githubAPIError.StatusCode, githubAPIError.ResponseBody)
}

type GithubAppClient struct {
	githubAPIClient
	appId             string
	appPrivateKey     *rsa.PrivateKey
	botIdentityMutex  sync.Mutex
	cachedBotIdentity *GithubBotIdentity
	appSlugMutex      sync.Mutex
	cachedAppSlug     string
}

// NewGithubAppClient reads the private key of the app from the PEM file at privateKeyPath.
func NewGithubAppClient(apiBaseURL string, appId string, privateKeyPath string) (*GithubAppClient, error) {
	privateKeyPEM, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read the private key of GitHub App %s: %w", appId, err)
	}

	privateKeyBlock, _ := pem.Decode(privateKeyPEM)
	if privateKeyBlock == nil {
		return nil, fmt.Errorf("the private key file of GitHub App %s holds no PEM block", appId)
	}

	appPrivateKey, err := x509.ParsePKCS1PrivateKey(privateKeyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse the private key of GitHub App %s: %w", appId, err)
	}

	return &GithubAppClient{
		githubAPIClient: newGithubAPIClient(apiBaseURL),
		appId:           appId,
		appPrivateKey:   appPrivateKey,
	}, nil
}

// CreateInstallationToken returns a token for githubRepository ("owner/name") only, with write access to code and pull requests.
func (githubAppClient *GithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*GithubInstallationToken, error) {
	return githubAppClient.createRepositoryToken(ctx, githubRepository, map[string]string{
		"contents":      "write",
		"pull_requests": "write",
	})
}

// GetBotIdentity reads the bot user of the app once, and then returns the stored value.
func (githubAppClient *GithubAppClient) GetBotIdentity(ctx context.Context) (*GithubBotIdentity, error) {
	githubAppClient.botIdentityMutex.Lock()
	defer githubAppClient.botIdentityMutex.Unlock()

	if githubAppClient.cachedBotIdentity != nil {
		return githubAppClient.cachedBotIdentity, nil
	}

	appSlug, err := githubAppClient.readAppSlug(ctx)
	if err != nil {
		return nil, err
	}

	var botUser githubUserResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/users/"+appSlug+"[bot]", "", nil, &botUser); err != nil {
		return nil, fmt.Errorf("read the bot user of GitHub App %s: %w", githubAppClient.appId, err)
	}

	githubAppClient.cachedBotIdentity = &GithubBotIdentity{
		Login: botUser.Login,
		Email: fmt.Sprintf("%d+%s@users.noreply.github.com", botUser.Id, botUser.Login),
	}

	return githubAppClient.cachedBotIdentity, nil
}

func (githubAppClient *GithubAppClient) IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error) {
	appJWT, err := githubAppClient.signAppJWT(time.Now())
	if err != nil {
		return false, err
	}

	_, err = githubAppClient.findRepositoryInstallationId(ctx, appJWT, githubRepository)
	if errors.Is(err, ErrGithubAppNotInstalled) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, nil
}

func (githubAppClient *GithubAppClient) GetAppInstallPageURL(ctx context.Context) (string, error) {
	appSlug, err := githubAppClient.readAppSlug(ctx)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(githubAppInstallPageURLFormat, appSlug), nil
}

// SetRepositoryWebhook needs the repository permission "Webhooks: write" on the app.
func (githubAppClient *GithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *GithubRepositoryWebhook) error {
	webhookToken, err := githubAppClient.createRepositoryToken(ctx, githubRepository, map[string]string{
		"repository_hooks": "write",
	})
	if err != nil {
		return err
	}

	newWebhookURL, err := url.Parse(repositoryWebhook.URL)
	if err != nil {
		return err
	}

	var repositoryHooks []githubRepositoryHookResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/repos/"+githubRepository+"/hooks", webhookToken.Token, nil, &repositoryHooks); err != nil {
		return fmt.Errorf("list the webhooks of %s: %w", githubRepository, err)
	}

	hookConfig := githubRepositoryHookConfig{
		URL:         repositoryWebhook.URL,
		ContentType: "json",
		InsecureSSL: "0",
		Secret:      repositoryWebhook.Secret,
	}

	for _, repositoryHook := range repositoryHooks {
		existingWebhookURL, err := url.Parse(repositoryHook.Config.URL)
		if err != nil || existingWebhookURL.Path != newWebhookURL.Path {
			continue
		}

		if err := githubAppClient.doJSON(
			ctx,
			http.MethodPatch,
			fmt.Sprintf("/repos/%s/hooks/%d/config", githubRepository, repositoryHook.Id),
			webhookToken.Token,
			hookConfig,
			nil,
		); err != nil {
			return fmt.Errorf("update the webhook of %s: %w", githubRepository, err)
		}

		return nil
	}

	hookCreateRequest := &githubRepositoryHookCreateRequest{
		Name:   "web",
		Active: true,
		Events: repositoryWebhook.Events,
		Config: hookConfig,
	}

	if err := githubAppClient.doJSON(ctx, http.MethodPost, "/repos/"+githubRepository+"/hooks", webhookToken.Token, hookCreateRequest, nil); err != nil {
		return fmt.Errorf("create the webhook of %s: %w", githubRepository, err)
	}

	return nil
}

// DeleteRepositoryWebhook needs the repository permission "Webhooks: write" on the app.
func (githubAppClient *GithubAppClient) DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookURL string) error {
	webhookToken, err := githubAppClient.createRepositoryToken(ctx, githubRepository, map[string]string{
		"repository_hooks": "write",
	})
	if err != nil {
		return err
	}

	var repositoryHooks []githubRepositoryHookResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/repos/"+githubRepository+"/hooks", webhookToken.Token, nil, &repositoryHooks); err != nil {
		return fmt.Errorf("list the webhooks of %s: %w", githubRepository, err)
	}

	for _, repositoryHook := range repositoryHooks {
		if repositoryHook.Config.URL != webhookURL {
			continue
		}

		if err := githubAppClient.doJSON(
			ctx,
			http.MethodDelete,
			fmt.Sprintf("/repos/%s/hooks/%d", githubRepository, repositoryHook.Id),
			webhookToken.Token,
			nil,
			nil,
		); err != nil {
			return fmt.Errorf("delete the webhook of %s: %w", githubRepository, err)
		}
	}

	return nil
}

// createRepositoryToken returns an installation token for githubRepository ("owner/name") only, with tokenPermissions only.
func (githubAppClient *GithubAppClient) createRepositoryToken(ctx context.Context, githubRepository string, tokenPermissions map[string]string) (*GithubInstallationToken, error) {
	appJWT, err := githubAppClient.signAppJWT(time.Now())
	if err != nil {
		return nil, err
	}

	installationId, err := githubAppClient.findRepositoryInstallationId(ctx, appJWT, githubRepository)
	if err != nil {
		return nil, err
	}

	repositoryNameParts := strings.Split(githubRepository, "/")

	accessTokenRequest := &githubAccessTokenRequest{
		Repositories: []string{repositoryNameParts[len(repositoryNameParts)-1]},
		Permissions:  tokenPermissions,
	}

	var accessToken githubAccessTokenResponse
	if err := githubAppClient.doJSON(
		ctx,
		http.MethodPost,
		fmt.Sprintf("/app/installations/%d/access_tokens", installationId),
		appJWT,
		accessTokenRequest,
		&accessToken,
	); err != nil {
		return nil, fmt.Errorf("create a token of GitHub App %s: %w", githubAppClient.appId, err)
	}

	return &GithubInstallationToken{
		Token:     accessToken.Token,
		ExpiresAt: accessToken.ExpiresAt,
	}, nil
}

// findRepositoryInstallationId returns ErrGithubAppNotInstalled when no installation of the app includes githubRepository.
func (githubAppClient *GithubAppClient) findRepositoryInstallationId(ctx context.Context, appJWT string, githubRepository string) (int64, error) {
	var installation githubInstallationResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/repos/"+githubRepository+"/installation", appJWT, nil, &installation); err != nil {
		var githubAPIError *GithubAPIError
		if errors.As(err, &githubAPIError) && githubAPIError.StatusCode == http.StatusNotFound {
			return 0, fmt.Errorf("GitHub App %s on %s: %w", githubAppClient.appId, githubRepository, ErrGithubAppNotInstalled)
		}

		return 0, fmt.Errorf("find the installation of GitHub App %s on %s: %w", githubAppClient.appId, githubRepository, err)
	}

	return installation.Id, nil
}

// readAppSlug reads the slug from GitHub one time, and then returns the cached slug.
func (githubAppClient *GithubAppClient) readAppSlug(ctx context.Context) (string, error) {
	githubAppClient.appSlugMutex.Lock()
	defer githubAppClient.appSlugMutex.Unlock()

	if githubAppClient.cachedAppSlug != "" {
		return githubAppClient.cachedAppSlug, nil
	}

	appJWT, err := githubAppClient.signAppJWT(time.Now())
	if err != nil {
		return "", err
	}

	var app githubAppResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/app", appJWT, nil, &app); err != nil {
		return "", fmt.Errorf("read GitHub App %s: %w", githubAppClient.appId, err)
	}

	githubAppClient.cachedAppSlug = app.Slug

	return app.Slug, nil
}

// signAppJWT makes the RS256 JWT with which the app logs in to the /app endpoints of GitHub.
func (githubAppClient *GithubAppClient) signAppJWT(signedAt time.Time) (string, error) {
	jwtHeader, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}

	jwtClaims, err := json.Marshal(map[string]any{
		"iat": signedAt.Add(-githubAppJWTBackdate).Unix(),
		"exp": signedAt.Add(githubAppJWTLifetime).Unix(),
		"iss": githubAppClient.appId,
	})
	if err != nil {
		return "", err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(jwtHeader) + "." + base64.RawURLEncoding.EncodeToString(jwtClaims)
	signingInputHash := sha256.Sum256([]byte(signingInput))

	jwtSignature, err := rsa.SignPKCS1v15(rand.Reader, githubAppClient.appPrivateKey, crypto.SHA256, signingInputHash[:])
	if err != nil {
		return "", fmt.Errorf("sign the JWT of GitHub App %s: %w", githubAppClient.appId, err)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(jwtSignature), nil
}

// githubAPIClient sends requests to the GitHub REST API. The GitHub clients embed it.
type githubAPIClient struct {
	apiBaseURL string
	httpClient *http.Client
}

func newGithubAPIClient(apiBaseURL string) githubAPIClient {
	return githubAPIClient{
		apiBaseURL: strings.TrimRight(apiBaseURL, "/"),
		httpClient: &http.Client{
			Timeout: githubRequestTimeout,
		},
	}
}

// doJSON sends one request to the GitHub API and decodes the JSON answer. An empty bearerToken sends no login. A nil responseBody skips the answer.
func (githubAPI *githubAPIClient) doJSON(ctx context.Context, method string, apiPath string, bearerToken string, requestBody any, responseBody any) error {
	var requestBodyReader io.Reader

	if requestBody != nil {
		requestBodyJSON, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}

		requestBodyReader = bytes.NewReader(requestBodyJSON)
	}

	githubRequest, err := http.NewRequestWithContext(ctx, method, githubAPI.apiBaseURL+apiPath, requestBodyReader)
	if err != nil {
		return err
	}

	githubRequest.Header.Set("Accept", "application/vnd.github+json")
	githubRequest.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	if bearerToken != "" {
		githubRequest.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	if requestBody != nil {
		githubRequest.Header.Set("Content-Type", "application/json")
	}

	githubResponse, err := githubAPI.httpClient.Do(githubRequest)
	if err != nil {
		return err
	}

	defer githubResponse.Body.Close()

	githubResponseBody, err := io.ReadAll(githubResponse.Body)
	if err != nil {
		return err
	}

	if githubResponse.StatusCode < 200 || githubResponse.StatusCode > 299 {
		return &GithubAPIError{
			StatusCode:   githubResponse.StatusCode,
			ResponseBody: strings.TrimSpace(string(githubResponseBody)),
		}
	}

	if responseBody == nil {
		return nil
	}

	if err := json.Unmarshal(githubResponseBody, responseBody); err != nil {
		return errors.Join(errors.New("decode the GitHub answer"), err)
	}

	return nil
}

type githubInstallationResponse struct {
	Id int64 `json:"id"`
}

type githubAccessTokenRequest struct {
	Repositories []string          `json:"repositories"`
	Permissions  map[string]string `json:"permissions"`
}

type githubAccessTokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type githubRepositoryHookResponse struct {
	Id     int64 `json:"id"`
	Config struct {
		URL string `json:"url"`
	} `json:"config"`
}

type githubRepositoryHookConfig struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	InsecureSSL string `json:"insecure_ssl"`
	Secret      string `json:"secret"`
}

type githubRepositoryHookCreateRequest struct {
	Name   string                     `json:"name"`
	Active bool                       `json:"active"`
	Events []string                   `json:"events"`
	Config githubRepositoryHookConfig `json:"config"`
}

type githubAppResponse struct {
	Slug string `json:"slug"`
}

type githubUserResponse struct {
	Id    int64  `json:"id"`
	Login string `json:"login"`
}
