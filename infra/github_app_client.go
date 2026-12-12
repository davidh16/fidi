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
	"os"
	"strings"
	"sync"
	"time"
)

const GithubAPIBaseURL = "https://api.github.com"

const githubRequestTimeout = 10 * time.Second

// GitHub accepts an app JWT for at most 10 minutes. The start lies in the past, for clock drift.
const (
	githubAppJWTBackdate = time.Minute
	githubAppJWTLifetime = 9 * time.Minute
)

type GithubAppClientInterface interface {
	CreateInstallationToken(ctx context.Context, githubRepository string) (*GithubInstallationToken, error)
	GetBotIdentity(ctx context.Context) (*GithubBotIdentity, error)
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

type githubAppResponse struct {
	Slug string `json:"slug"`
}

type githubUserResponse struct {
	Id    int64  `json:"id"`
	Login string `json:"login"`
}

type GithubAppClient struct {
	apiBaseURL        string
	appId             string
	appPrivateKey     *rsa.PrivateKey
	httpClient        *http.Client
	botIdentityMutex  sync.Mutex
	cachedBotIdentity *GithubBotIdentity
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
		apiBaseURL:    strings.TrimRight(apiBaseURL, "/"),
		appId:         appId,
		appPrivateKey: appPrivateKey,
		httpClient:    &http.Client{Timeout: githubRequestTimeout},
	}, nil
}

// CreateInstallationToken returns a token for githubRepository ("owner/name") only, with write access to code and pull requests.
func (githubAppClient *GithubAppClient) CreateInstallationToken(ctx context.Context, githubRepository string) (*GithubInstallationToken, error) {
	appJWT, err := githubAppClient.signAppJWT(time.Now())
	if err != nil {
		return nil, err
	}

	var installation githubInstallationResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/repos/"+githubRepository+"/installation", appJWT, nil, &installation); err != nil {
		return nil, fmt.Errorf("find the installation of GitHub App %s on %s: %w", githubAppClient.appId, githubRepository, err)
	}

	repositoryNameParts := strings.Split(githubRepository, "/")

	accessTokenRequest := &githubAccessTokenRequest{
		Repositories: []string{repositoryNameParts[len(repositoryNameParts)-1]},
		Permissions: map[string]string{
			"contents":      "write",
			"pull_requests": "write",
		},
	}

	var accessToken githubAccessTokenResponse
	if err := githubAppClient.doJSON(
		ctx,
		http.MethodPost,
		fmt.Sprintf("/app/installations/%d/access_tokens", installation.Id),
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

// GetBotIdentity reads the bot user of the app once, and then returns the stored value.
func (githubAppClient *GithubAppClient) GetBotIdentity(ctx context.Context) (*GithubBotIdentity, error) {
	githubAppClient.botIdentityMutex.Lock()
	defer githubAppClient.botIdentityMutex.Unlock()

	if githubAppClient.cachedBotIdentity != nil {
		return githubAppClient.cachedBotIdentity, nil
	}

	appJWT, err := githubAppClient.signAppJWT(time.Now())
	if err != nil {
		return nil, err
	}

	var app githubAppResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/app", appJWT, nil, &app); err != nil {
		return nil, fmt.Errorf("read GitHub App %s: %w", githubAppClient.appId, err)
	}

	var botUser githubUserResponse
	if err := githubAppClient.doJSON(ctx, http.MethodGet, "/users/"+app.Slug+"[bot]", "", nil, &botUser); err != nil {
		return nil, fmt.Errorf("read the bot user of GitHub App %s: %w", githubAppClient.appId, err)
	}

	githubAppClient.cachedBotIdentity = &GithubBotIdentity{
		Login: botUser.Login,
		Email: fmt.Sprintf("%d+%s@users.noreply.github.com", botUser.Id, botUser.Login),
	}

	return githubAppClient.cachedBotIdentity, nil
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

// doJSON sends one request to the GitHub API and decodes the JSON answer. An empty bearerToken sends no login.
func (githubAppClient *GithubAppClient) doJSON(ctx context.Context, method string, apiPath string, bearerToken string, requestBody any, responseBody any) error {
	var requestBodyReader io.Reader

	if requestBody != nil {
		requestBodyJSON, err := json.Marshal(requestBody)
		if err != nil {
			return err
		}

		requestBodyReader = bytes.NewReader(requestBodyJSON)
	}

	githubRequest, err := http.NewRequestWithContext(ctx, method, githubAppClient.apiBaseURL+apiPath, requestBodyReader)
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

	githubResponse, err := githubAppClient.httpClient.Do(githubRequest)
	if err != nil {
		return err
	}
	defer githubResponse.Body.Close()

	githubResponseBody, err := io.ReadAll(githubResponse.Body)
	if err != nil {
		return err
	}

	if githubResponse.StatusCode < 200 || githubResponse.StatusCode > 299 {
		return fmt.Errorf("GitHub answered %d: %s", githubResponse.StatusCode, strings.TrimSpace(string(githubResponseBody)))
	}

	if err := json.Unmarshal(githubResponseBody, responseBody); err != nil {
		return errors.Join(errors.New("decode the GitHub answer"), err)
	}

	return nil
}
