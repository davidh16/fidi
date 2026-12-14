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

const GithubApiBaseUrl = "https://api.github.com"

const githubRequestTimeout = 10 * time.Second

// The page on which the person installs the app, or adds repositories to an installation.
const githubAppInstallPageUrlFormat = "https://github.com/apps/%s/installations/new"

// The lifetime of an app JWT, and the time by which its start lies in the past.
const (
	githubAppJwtBackdate = time.Minute
	githubAppJwtLifetime = 9 * time.Minute
)

// ErrGithubAppNotInstalled means that the app has no installation that includes the repository.
var ErrGithubAppNotInstalled = errors.New("the GitHub App is not installed on the repository")

type GithubAppClientInterface interface {
	CreateInstallationToken(ctx context.Context, githubRepository string) (*GithubInstallationToken, error)
	GetBotIdentity(ctx context.Context) (*GithubBotIdentity, error)
	// GetAppInstallPageUrl returns the GitHub page that installs the app on more repositories.
	GetAppInstallPageUrl(ctx context.Context) (string, error)
	IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error)
	// SetRepositoryWebhook points the repository webhook with the same URL path at repositoryWebhook.Url, or creates one.
	SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *GithubRepositoryWebhook) error
	// DeleteRepositoryWebhook deletes each webhook of githubRepository whose address is webhookUrl.
	DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookUrl string) error
}

// GithubRepositoryWebhook is a webhook of one repository, and Events apply only to a new webhook.
type GithubRepositoryWebhook struct {
	Url    string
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

// GithubApiError is an answer of the GitHub API with a status outside 2xx.
type GithubApiError struct {
	StatusCode   int
	ResponseBody string
}

func (githubApiError *GithubApiError) Error() string {
	return fmt.Sprintf("GitHub answered %d: %s", githubApiError.StatusCode, githubApiError.ResponseBody)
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
		Url string `json:"url"`
	} `json:"config"`
}

type githubRepositoryHookConfig struct {
	Url         string `json:"url"`
	ContentType string `json:"content_type"`
	InsecureSsl string `json:"insecure_ssl"`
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

type GithubAppClient struct {
	githubApiClient
	appId             string
	appPrivateKey     *rsa.PrivateKey
	botIdentityMutex  sync.Mutex
	cachedBotIdentity *GithubBotIdentity
	appSlugMutex      sync.Mutex
	cachedAppSlug     string
}

// NewGithubAppClient reads the private key of the app from the PEM file at privateKeyPath.
func NewGithubAppClient(apiBaseUrl string, appId string, privateKeyPath string) (*GithubAppClient, error) {
	privateKeyPem, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read the private key of GitHub App %s: %w", appId, err)
	}

	privateKeyBlock, _ := pem.Decode(privateKeyPem)
	if privateKeyBlock == nil {
		return nil, fmt.Errorf("the private key file of GitHub App %s holds no PEM block", appId)
	}

	appPrivateKey, err := x509.ParsePKCS1PrivateKey(privateKeyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse the private key of GitHub App %s: %w", appId, err)
	}

	return &GithubAppClient{
		githubApiClient: newGithubApiClient(apiBaseUrl),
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

	botUserRequest := githubApiRequest{
		method:  http.MethodGet,
		apiPath: "/users/" + appSlug + "[bot]",
	}

	var botUser githubUserResponse
	if err := githubAppClient.doJson(ctx, botUserRequest, &botUser); err != nil {
		return nil, fmt.Errorf("read the bot user of GitHub App %s: %w", githubAppClient.appId, err)
	}

	githubAppClient.cachedBotIdentity = &GithubBotIdentity{
		Login: botUser.Login,
		Email: fmt.Sprintf("%d+%s@users.noreply.github.com", botUser.Id, botUser.Login),
	}

	return githubAppClient.cachedBotIdentity, nil
}

func (githubAppClient *GithubAppClient) IsAppInstalledOnRepository(ctx context.Context, githubRepository string) (bool, error) {
	appJwt, err := githubAppClient.signAppJwt(time.Now())
	if err != nil {
		return false, err
	}

	_, err = githubAppClient.findRepositoryInstallationId(ctx, appJwt, githubRepository)
	if errors.Is(err, ErrGithubAppNotInstalled) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, nil
}

func (githubAppClient *GithubAppClient) GetAppInstallPageUrl(ctx context.Context) (string, error) {
	appSlug, err := githubAppClient.readAppSlug(ctx)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(githubAppInstallPageUrlFormat, appSlug), nil
}

// SetRepositoryWebhook needs the repository permission "Webhooks: write" on the app.
func (githubAppClient *GithubAppClient) SetRepositoryWebhook(ctx context.Context, githubRepository string, repositoryWebhook *GithubRepositoryWebhook) error {
	webhookToken, err := githubAppClient.createRepositoryToken(ctx, githubRepository, map[string]string{
		"repository_hooks": "write",
	})
	if err != nil {
		return err
	}

	newWebhookUrl, err := url.Parse(repositoryWebhook.Url)
	if err != nil {
		return err
	}

	listHooksRequest := githubApiRequest{
		method:      http.MethodGet,
		apiPath:     "/repos/" + githubRepository + "/hooks",
		bearerToken: webhookToken.Token,
	}

	var repositoryHooks []githubRepositoryHookResponse
	if err := githubAppClient.doJson(ctx, listHooksRequest, &repositoryHooks); err != nil {
		return fmt.Errorf("list the webhooks of %s: %w", githubRepository, err)
	}

	hookConfig := githubRepositoryHookConfig{
		Url:         repositoryWebhook.Url,
		ContentType: "json",
		InsecureSsl: "0",
		Secret:      repositoryWebhook.Secret,
	}

	for _, repositoryHook := range repositoryHooks {
		existingWebhookUrl, err := url.Parse(repositoryHook.Config.Url)
		if err != nil || existingWebhookUrl.Path != newWebhookUrl.Path {
			continue
		}

		updateHookConfigRequest := githubApiRequest{
			method:      http.MethodPatch,
			apiPath:     fmt.Sprintf("/repos/%s/hooks/%d/config", githubRepository, repositoryHook.Id),
			bearerToken: webhookToken.Token,
			requestBody: hookConfig,
		}

		if err := githubAppClient.doJson(ctx, updateHookConfigRequest, nil); err != nil {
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

	createHookRequest := githubApiRequest{
		method:      http.MethodPost,
		apiPath:     "/repos/" + githubRepository + "/hooks",
		bearerToken: webhookToken.Token,
		requestBody: hookCreateRequest,
	}

	if err := githubAppClient.doJson(ctx, createHookRequest, nil); err != nil {
		return fmt.Errorf("create the webhook of %s: %w", githubRepository, err)
	}

	return nil
}

// DeleteRepositoryWebhook needs the repository permission "Webhooks: write" on the app.
func (githubAppClient *GithubAppClient) DeleteRepositoryWebhook(ctx context.Context, githubRepository string, webhookUrl string) error {
	webhookToken, err := githubAppClient.createRepositoryToken(ctx, githubRepository, map[string]string{
		"repository_hooks": "write",
	})
	if err != nil {
		return err
	}

	listHooksRequest := githubApiRequest{
		method:      http.MethodGet,
		apiPath:     "/repos/" + githubRepository + "/hooks",
		bearerToken: webhookToken.Token,
	}

	var repositoryHooks []githubRepositoryHookResponse
	if err := githubAppClient.doJson(ctx, listHooksRequest, &repositoryHooks); err != nil {
		return fmt.Errorf("list the webhooks of %s: %w", githubRepository, err)
	}

	for _, repositoryHook := range repositoryHooks {
		if repositoryHook.Config.Url != webhookUrl {
			continue
		}

		deleteHookRequest := githubApiRequest{
			method:      http.MethodDelete,
			apiPath:     fmt.Sprintf("/repos/%s/hooks/%d", githubRepository, repositoryHook.Id),
			bearerToken: webhookToken.Token,
		}

		if err := githubAppClient.doJson(ctx, deleteHookRequest, nil); err != nil {
			return fmt.Errorf("delete the webhook of %s: %w", githubRepository, err)
		}
	}

	return nil
}

// createRepositoryToken returns an installation token for githubRepository ("owner/name") only, with tokenPermissions only.
func (githubAppClient *GithubAppClient) createRepositoryToken(ctx context.Context, githubRepository string, tokenPermissions map[string]string) (*GithubInstallationToken, error) {
	appJwt, err := githubAppClient.signAppJwt(time.Now())
	if err != nil {
		return nil, err
	}

	installationId, err := githubAppClient.findRepositoryInstallationId(ctx, appJwt, githubRepository)
	if err != nil {
		return nil, err
	}

	repositoryNameParts := strings.Split(githubRepository, "/")

	createTokenRequest := githubApiRequest{
		method:      http.MethodPost,
		apiPath:     fmt.Sprintf("/app/installations/%d/access_tokens", installationId),
		bearerToken: appJwt,
		requestBody: &githubAccessTokenRequest{
			Repositories: []string{repositoryNameParts[len(repositoryNameParts)-1]},
			Permissions:  tokenPermissions,
		},
	}

	var accessToken githubAccessTokenResponse
	if err := githubAppClient.doJson(ctx, createTokenRequest, &accessToken); err != nil {
		return nil, fmt.Errorf("create a token of GitHub App %s: %w", githubAppClient.appId, err)
	}

	return &GithubInstallationToken{
		Token:     accessToken.Token,
		ExpiresAt: accessToken.ExpiresAt,
	}, nil
}

// findRepositoryInstallationId returns ErrGithubAppNotInstalled when no installation of the app includes githubRepository.
func (githubAppClient *GithubAppClient) findRepositoryInstallationId(ctx context.Context, appJwt string, githubRepository string) (int64, error) {
	installationRequest := githubApiRequest{
		method:      http.MethodGet,
		apiPath:     "/repos/" + githubRepository + "/installation",
		bearerToken: appJwt,
	}

	var installation githubInstallationResponse
	if err := githubAppClient.doJson(ctx, installationRequest, &installation); err != nil {
		var githubApiError *GithubApiError
		if errors.As(err, &githubApiError) && githubApiError.StatusCode == http.StatusNotFound {
			return 0, fmt.Errorf(
				"GitHub App %s on %s: %w",
				githubAppClient.appId,
				githubRepository,
				ErrGithubAppNotInstalled,
			)
		}

		return 0, fmt.Errorf(
			"find the installation of GitHub App %s on %s: %w",
			githubAppClient.appId,
			githubRepository,
			err,
		)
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

	appJwt, err := githubAppClient.signAppJwt(time.Now())
	if err != nil {
		return "", err
	}

	appRequest := githubApiRequest{
		method:      http.MethodGet,
		apiPath:     "/app",
		bearerToken: appJwt,
	}

	var app githubAppResponse
	if err := githubAppClient.doJson(ctx, appRequest, &app); err != nil {
		return "", fmt.Errorf("read GitHub App %s: %w", githubAppClient.appId, err)
	}

	githubAppClient.cachedAppSlug = app.Slug

	return app.Slug, nil
}

// signAppJwt makes the RS256 JWT with which the app logs in to the /app endpoints of GitHub.
func (githubAppClient *GithubAppClient) signAppJwt(signedAt time.Time) (string, error) {
	jwtHeader, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}

	jwtClaims, err := json.Marshal(map[string]any{
		"iat": signedAt.Add(-githubAppJwtBackdate).Unix(),
		"exp": signedAt.Add(githubAppJwtLifetime).Unix(),
		"iss": githubAppClient.appId,
	})
	if err != nil {
		return "", err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(jwtHeader) + "." + base64.RawURLEncoding.EncodeToString(jwtClaims)
	signingInputHash := sha256.Sum256([]byte(signingInput))

	jwtSignature, err := rsa.SignPKCS1v15(
		rand.Reader,
		githubAppClient.appPrivateKey,
		crypto.SHA256,
		signingInputHash[:],
	)
	if err != nil {
		return "", fmt.Errorf("sign the JWT of GitHub App %s: %w", githubAppClient.appId, err)
	}

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(jwtSignature), nil
}

// githubApiRequest is one call of the GitHub API, and an empty bearerToken sends no login.
type githubApiRequest struct {
	method      string
	apiPath     string
	bearerToken string
	requestBody any
}

// githubApiClient sends requests to the GitHub REST API for the GitHub clients that embed it.
type githubApiClient struct {
	apiBaseUrl string
	httpClient *http.Client
}

func newGithubApiClient(apiBaseUrl string) githubApiClient {
	return githubApiClient{
		apiBaseUrl: strings.TrimRight(apiBaseUrl, "/"),
		httpClient: &http.Client{
			Timeout: githubRequestTimeout,
		},
	}
}

// doJson sends request to the GitHub API, and decodes the JSON answer into responseBody unless responseBody is nil.
func (githubApi *githubApiClient) doJson(ctx context.Context, request githubApiRequest, responseBody any) error {
	var requestBodyReader io.Reader

	if request.requestBody != nil {
		requestBodyJson, err := json.Marshal(request.requestBody)
		if err != nil {
			return err
		}

		requestBodyReader = bytes.NewReader(requestBodyJson)
	}

	requestHeaders := map[string]string{
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
	}

	if request.bearerToken != "" {
		requestHeaders["Authorization"] = "Bearer " + request.bearerToken
	}

	if request.requestBody != nil {
		requestHeaders["Content-Type"] = "application/json"
	}

	githubResponse, err := sendApiRequest(ctx, githubApi.httpClient, apiRequest{
		method:      request.method,
		requestUrl:  githubApi.apiBaseUrl + request.apiPath,
		headers:     requestHeaders,
		requestBody: requestBodyReader,
	})
	if err != nil {
		return err
	}

	if githubResponse.statusCode < 200 || githubResponse.statusCode > 299 {
		return &GithubApiError{
			StatusCode:   githubResponse.statusCode,
			ResponseBody: strings.TrimSpace(string(githubResponse.body)),
		}
	}

	if responseBody == nil {
		return nil
	}

	if err := json.Unmarshal(githubResponse.body, responseBody); err != nil {
		return errors.Join(errors.New("decode the GitHub answer"), err)
	}

	return nil
}
