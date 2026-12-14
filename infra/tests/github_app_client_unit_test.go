package tests

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeGithubAPI struct {
	appPublicKey         *rsa.PublicKey
	appRequestCount      atomic.Int32
	installationNotFound bool
	lastAccessTokenBody  map[string]any
	repositoryHooksJSON  string
	lastHookConfigBody   map[string]any
	lastHookCreateBody   map[string]any
	deletedHookIds       []string
}

func newGithubAppTestKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()

	appPrivateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	privateKeyPath := filepath.Join(t.TempDir(), "app.pem")
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(appPrivateKey),
	})
	require.NoError(t, os.WriteFile(privateKeyPath, privateKeyPEM, 0o600))

	return appPrivateKey, privateKeyPath
}

// assertValidAppJWT checks the RS256 signature and the issuer of the app JWT in the request.
func assertValidAppJWT(t *testing.T, request *http.Request, appPublicKey *rsa.PublicKey) {
	t.Helper()

	appJWT := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
	jwtParts := strings.Split(appJWT, ".")
	require.Len(t, jwtParts, 3)

	signingInputHash := sha256.Sum256([]byte(jwtParts[0] + "." + jwtParts[1]))
	jwtSignature, err := base64.RawURLEncoding.DecodeString(jwtParts[2])
	require.NoError(t, err)
	require.NoError(t, rsa.VerifyPKCS1v15(appPublicKey, crypto.SHA256, signingInputHash[:], jwtSignature))

	jwtClaimsJSON, err := base64.RawURLEncoding.DecodeString(jwtParts[1])
	require.NoError(t, err)

	var jwtClaims map[string]any
	require.NoError(t, json.Unmarshal(jwtClaimsJSON, &jwtClaims))

	assert.Equal(t, "42", jwtClaims["iss"])
	assert.Less(t, jwtClaims["iat"].(float64), float64(time.Now().Unix()))
	assert.Greater(t, jwtClaims["exp"].(float64), float64(time.Now().Unix()))
}

func newFakeGithubServer(t *testing.T, fakeAPI *fakeGithubAPI) *httptest.Server {
	t.Helper()

	githubServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/repos/davidh16/political-spotlight/installation":
			assertValidAppJWT(t, request, fakeAPI.appPublicKey)

			if fakeAPI.installationNotFound {
				http.Error(responseWriter, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}

			_, _ = responseWriter.Write([]byte(`{"id":7}`))
		case "/app/installations/7/access_tokens":
			assertValidAppJWT(t, request, fakeAPI.appPublicKey)
			assert.Equal(t, http.MethodPost, request.Method)
			require.NoError(t, json.NewDecoder(request.Body).Decode(&fakeAPI.lastAccessTokenBody))

			_, _ = responseWriter.Write([]byte(`{"token":"ghs_test","expires_at":"2026-12-12T12:00:00Z"}`))
		case "/app":
			assertValidAppJWT(t, request, fakeAPI.appPublicKey)
			fakeAPI.appRequestCount.Add(1)

			_, _ = responseWriter.Write([]byte(`{"slug":"claude-agent"}`))
		case "/repos/davidh16/political-spotlight/hooks":
			assert.Equal(t, "Bearer ghs_test", request.Header.Get("Authorization"))

			if request.Method == http.MethodPost {
				require.NoError(t, json.NewDecoder(request.Body).Decode(&fakeAPI.lastHookCreateBody))
				responseWriter.WriteHeader(http.StatusCreated)
				_, _ = responseWriter.Write([]byte(`{"id":6}`))
				return
			}

			_, _ = responseWriter.Write([]byte(fakeAPI.repositoryHooksJSON))
		case "/repos/davidh16/political-spotlight/hooks/4", "/repos/davidh16/political-spotlight/hooks/5":
			assert.Equal(t, "Bearer ghs_test", request.Header.Get("Authorization"))
			assert.Equal(t, http.MethodDelete, request.Method)
			fakeAPI.deletedHookIds = append(fakeAPI.deletedHookIds, strings.TrimPrefix(request.URL.Path, "/repos/davidh16/political-spotlight/hooks/"))

			responseWriter.WriteHeader(http.StatusNoContent)
		case "/repos/davidh16/political-spotlight/hooks/5/config":
			assert.Equal(t, "Bearer ghs_test", request.Header.Get("Authorization"))
			assert.Equal(t, http.MethodPatch, request.Method)
			require.NoError(t, json.NewDecoder(request.Body).Decode(&fakeAPI.lastHookConfigBody))

			_, _ = responseWriter.Write([]byte(`{"url":"https://relay.example.workers.dev/api/v1/webhooks/github","content_type":"json"}`))
		case "/users/claude-agent[bot]":
			assert.Empty(t, request.Header.Get("Authorization"))

			_, _ = responseWriter.Write([]byte(`{"id":99,"login":"claude-agent[bot]"}`))
		default:
			t.Errorf("unexpected GitHub request %s %s", request.Method, request.URL.Path)
		}
	}))
	t.Cleanup(githubServer.Close)

	return githubServer
}

func TestGithubAppClient_Success_WhenInstallationTokenIsCreated(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	installationToken, err := githubAppClient.CreateInstallationToken(context.Background(), "davidh16/political-spotlight")
	require.NoError(t, err)

	assert.Equal(t, "ghs_test", installationToken.Token)
	assert.Equal(t, time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC), installationToken.ExpiresAt)
	assert.Equal(t, []any{"political-spotlight"}, fakeAPI.lastAccessTokenBody["repositories"])
	assert.Equal(t, map[string]any{"contents": "write", "pull_requests": "write"}, fakeAPI.lastAccessTokenBody["permissions"])
}

func TestGithubAppClient_Failure_WhenAppIsNotInstalled(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	githubServer := newFakeGithubServer(t, &fakeGithubAPI{
		appPublicKey:         &appPrivateKey.PublicKey,
		installationNotFound: true,
	})

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	_, err = githubAppClient.CreateInstallationToken(context.Background(), "davidh16/political-spotlight")
	assert.ErrorIs(t, err, infra.ErrGithubAppNotInstalled)
}

func TestGithubAppClient_Success_WhenInstallStateIsRead(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	appInstalled, err := githubAppClient.IsAppInstalledOnRepository(context.Background(), "davidh16/political-spotlight")
	require.NoError(t, err)
	assert.True(t, appInstalled)

	fakeAPI.installationNotFound = true

	appInstalled, err = githubAppClient.IsAppInstalledOnRepository(context.Background(), "davidh16/political-spotlight")
	require.NoError(t, err)
	assert.False(t, appInstalled)
}

func TestGithubAppClient_Success_WhenInstallPageURLIsRead(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	appInstallPageURL, err := githubAppClient.GetAppInstallPageURL(context.Background())
	require.NoError(t, err)

	_, err = githubAppClient.GetBotIdentity(context.Background())
	require.NoError(t, err)

	assert.Equal(t, "https://github.com/apps/claude-agent/installations/new", appInstallPageURL)
	assert.Equal(t, int32(1), fakeAPI.appRequestCount.Load())
}

func TestGithubAppClient_Success_WhenBotIdentityIsReadOnce(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	firstBotIdentity, err := githubAppClient.GetBotIdentity(context.Background())
	require.NoError(t, err)

	secondBotIdentity, err := githubAppClient.GetBotIdentity(context.Background())
	require.NoError(t, err)

	assert.Equal(t, "claude-agent[bot]", firstBotIdentity.Login)
	assert.Equal(t, "99+claude-agent[bot]@users.noreply.github.com", firstBotIdentity.Email)
	assert.Equal(t, firstBotIdentity, secondBotIdentity)
	assert.Equal(t, int32(1), fakeAPI.appRequestCount.Load())
}

func TestNewGithubAppClient_Failure_WhenKeyFileIsNotPEM(t *testing.T) {
	privateKeyPath := filepath.Join(t.TempDir(), "app.pem")
	require.NoError(t, os.WriteFile(privateKeyPath, []byte("not a key"), 0o600))

	_, err := infra.NewGithubAppClient(infra.GithubAPIBaseURL, "42", privateKeyPath)
	require.Error(t, err)
}

func TestGithubAppClient_Success_WhenRepositoryWebhookIsUpdated(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
		repositoryHooksJSON: `[
			{"id":4,"config":{"url":"https://ci.example.com/hook"}},
			{"id":5,"config":{"url":"https://old-tunnel.trycloudflare.com/api/v1/webhooks/github"}}
		]`,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	err = githubAppClient.SetRepositoryWebhook(context.Background(), "davidh16/political-spotlight", &infra.GithubRepositoryWebhook{
		URL:    "https://relay.example.workers.dev/api/v1/webhooks/github",
		Secret: "github-webhook-secret",
		Events: []string{"pull_request"},
	})
	require.NoError(t, err)

	assert.Equal(t, map[string]any{"repository_hooks": "write"}, fakeAPI.lastAccessTokenBody["permissions"])
	assert.Equal(t, map[string]any{
		"url":          "https://relay.example.workers.dev/api/v1/webhooks/github",
		"content_type": "json",
		"insecure_ssl": "0",
		"secret":       "github-webhook-secret",
	}, fakeAPI.lastHookConfigBody)
	assert.Nil(t, fakeAPI.lastHookCreateBody)
}

func TestGithubAppClient_Success_WhenRepositoryWebhookIsCreated(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey:        &appPrivateKey.PublicKey,
		repositoryHooksJSON: `[{"id":4,"config":{"url":"https://ci.example.com/hook"}}]`,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	err = githubAppClient.SetRepositoryWebhook(context.Background(), "davidh16/political-spotlight", &infra.GithubRepositoryWebhook{
		URL:    "https://relay.example.workers.dev/api/v1/webhooks/github",
		Secret: "github-webhook-secret",
		Events: []string{"pull_request", "issue_comment"},
	})
	require.NoError(t, err)

	assert.Nil(t, fakeAPI.lastHookConfigBody)
	assert.Equal(t, map[string]any{
		"name":   "web",
		"active": true,
		"events": []any{"pull_request", "issue_comment"},
		"config": map[string]any{
			"url":          "https://relay.example.workers.dev/api/v1/webhooks/github",
			"content_type": "json",
			"insecure_ssl": "0",
			"secret":       "github-webhook-secret",
		},
	}, fakeAPI.lastHookCreateBody)
}

func TestGithubAppClient_Success_WhenRepositoryWebhookIsDeleted(t *testing.T) {
	appPrivateKey, privateKeyPath := newGithubAppTestKey(t)
	fakeAPI := &fakeGithubAPI{
		appPublicKey: &appPrivateKey.PublicKey,
		repositoryHooksJSON: `[
			{"id":4,"config":{"url":"https://old-tunnel.trycloudflare.com/api/v1/webhooks/github"}},
			{"id":5,"config":{"url":"https://relay.example.workers.dev/api/v1/webhooks/github"}}
		]`,
	}

	githubServer := newFakeGithubServer(t, fakeAPI)

	githubAppClient, err := infra.NewGithubAppClient(githubServer.URL, "42", privateKeyPath)
	require.NoError(t, err)

	err = githubAppClient.DeleteRepositoryWebhook(context.Background(), "davidh16/political-spotlight", "https://relay.example.workers.dev/api/v1/webhooks/github")
	require.NoError(t, err)

	assert.Equal(t, map[string]any{"repository_hooks": "write"}, fakeAPI.lastAccessTokenBody["permissions"])
	assert.Equal(t, []string{"5"}, fakeAPI.deletedHookIds)
}
