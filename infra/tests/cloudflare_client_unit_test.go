package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCloudflareToken = "cloudflare-test-token"

// newFakeCloudflareServer answers each "METHOD path" with its JSON answer and status, and records the request bodies.
func newFakeCloudflareServer(t *testing.T, answersByRequest map[string]fakeCloudflareAnswer) (*httptest.Server, map[string]*http.Request, map[string][]byte) {
	t.Helper()

	receivedRequestsByRequestKey := map[string]*http.Request{}
	receivedBodiesByRequestKey := map[string][]byte{}

	cloudflareServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		requestKey := request.Method + " " + request.URL.Path
		assert.Equal(t, "Bearer "+testCloudflareToken, request.Header.Get("Authorization"))

		requestBody, err := io.ReadAll(request.Body)
		require.NoError(t, err)

		receivedRequestsByRequestKey[requestKey] = request
		receivedBodiesByRequestKey[requestKey] = requestBody

		cloudflareAnswer, found := answersByRequest[requestKey]
		if !found {
			t.Errorf("unexpected Cloudflare request %s", requestKey)
			responseWriter.WriteHeader(http.StatusInternalServerError)
			return
		}

		responseWriter.WriteHeader(cloudflareAnswer.status)
		_, _ = responseWriter.Write([]byte(cloudflareAnswer.body))
	}))
	t.Cleanup(cloudflareServer.Close)

	return cloudflareServer, receivedRequestsByRequestKey, receivedBodiesByRequestKey
}

type fakeCloudflareAnswer struct {
	status int
	body   string
}

func successfulCloudflareAnswer(resultJSON string) fakeCloudflareAnswer {
	return fakeCloudflareAnswer{
		status: http.StatusOK,
		body:   `{"success":true,"errors":[],"result":` + resultJSON + `}`,
	}
}

func failedCloudflareAnswer(status int, errorCode int, errorMessage string) fakeCloudflareAnswer {
	errorsJSON, _ := json.Marshal([]map[string]any{{"code": errorCode, "message": errorMessage}})

	return fakeCloudflareAnswer{
		status: status,
		body:   `{"success":false,"errors":` + string(errorsJSON) + `,"result":null}`,
	}
}

func TestCloudflareClient_Success_WhenAccountsAndSubdomainAreRead(t *testing.T) {
	cloudflareServer, _, _ := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"GET /accounts": successfulCloudflareAnswer(`[{"id":"account-1","name":"Main"},{"id":"account-2"}]`),
		"GET /accounts/account-1/workers/subdomain": successfulCloudflareAnswer(`{"subdomain":"agent-bridge-1a2b3c4d"}`),
	})

	cloudflareClient := infra.NewCloudflareClient(cloudflareServer.URL)
	ctx := context.Background()

	accountIds, err := cloudflareClient.ListAccountIds(ctx, testCloudflareToken)
	require.NoError(t, err)
	assert.Equal(t, []string{"account-1", "account-2"}, accountIds)

	workersSubdomain, err := cloudflareClient.GetWorkersSubdomain(ctx, testCloudflareToken, "account-1")
	require.NoError(t, err)
	assert.Equal(t, "agent-bridge-1a2b3c4d", workersSubdomain)
}

func TestCloudflareClient_Success_WhenAccountHasNoSubdomain(t *testing.T) {
	cloudflareServer, _, receivedBodiesByRequestKey := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"GET /accounts/account-1/workers/subdomain": failedCloudflareAnswer(http.StatusNotFound, 10007, "This subdomain does not exist."),
		"PUT /accounts/account-1/workers/subdomain": successfulCloudflareAnswer(`{"subdomain":"agent-bridge-1a2b3c4d"}`),
	})

	cloudflareClient := infra.NewCloudflareClient(cloudflareServer.URL)
	ctx := context.Background()

	workersSubdomain, err := cloudflareClient.GetWorkersSubdomain(ctx, testCloudflareToken, "account-1")
	require.NoError(t, err)
	assert.Empty(t, workersSubdomain)

	require.NoError(t, cloudflareClient.CreateWorkersSubdomain(ctx, testCloudflareToken, "account-1", "agent-bridge-1a2b3c4d"))
	assert.JSONEq(t, `{"subdomain":"agent-bridge-1a2b3c4d"}`, string(receivedBodiesByRequestKey["PUT /accounts/account-1/workers/subdomain"]))
}

func TestCloudflareClient_Failure_WhenTokenLacksAccess(t *testing.T) {
	cloudflareServer, _, _ := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"GET /accounts/account-1/workers/subdomain": failedCloudflareAnswer(http.StatusForbidden, 10000, "Authentication error"),
	})

	_, err := infra.NewCloudflareClient(cloudflareServer.URL).GetWorkersSubdomain(context.Background(), testCloudflareToken, "account-1")

	var cloudflareAPIError *infra.CloudflareAPIError
	require.ErrorAs(t, err, &cloudflareAPIError)
	assert.Equal(t, http.StatusForbidden, cloudflareAPIError.StatusCode)
	assert.Equal(t, []int{10000}, cloudflareAPIError.ErrorCodes)
	assert.Contains(t, err.Error(), "Authentication error (code 10000)")
}

func TestCloudflareClient_Success_WhenMigrationTagIsRead(t *testing.T) {
	cloudflareServer, _, _ := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"GET /accounts/account-1/workers/services/relay-worker": successfulCloudflareAnswer(`{"default_environment":{"script":{"migration_tag":"v1"}}}`),
		"GET /accounts/account-1/workers/services/new-worker":   failedCloudflareAnswer(http.StatusNotFound, 10090, "This Worker does not exist on your account."),
	})

	cloudflareClient := infra.NewCloudflareClient(cloudflareServer.URL)
	ctx := context.Background()

	migrationTag, err := cloudflareClient.GetWorkerMigrationTag(ctx, testCloudflareToken, "account-1", "relay-worker")
	require.NoError(t, err)
	assert.Equal(t, "v1", migrationTag)

	missingWorkerMigrationTag, err := cloudflareClient.GetWorkerMigrationTag(ctx, testCloudflareToken, "account-1", "new-worker")
	require.NoError(t, err)
	assert.Empty(t, missingWorkerMigrationTag)
}

func TestCloudflareClient_Success_WhenWorkerIsUploadedAndEnabled(t *testing.T) {
	cloudflareServer, receivedRequestsByRequestKey, receivedBodiesByRequestKey := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"PUT /accounts/account-1/workers/scripts/relay-worker":            successfulCloudflareAnswer(`{"id":"relay-worker"}`),
		"POST /accounts/account-1/workers/scripts/relay-worker/subdomain": successfulCloudflareAnswer(`{"enabled":true}`),
	})

	cloudflareClient := infra.NewCloudflareClient(cloudflareServer.URL)
	ctx := context.Background()

	workerMetadata := infra.CloudflareWorkerMetadata{
		MainModule:        "webhook_relay.js",
		CompatibilityDate: "2026-12-01",
		Bindings: []infra.CloudflareWorkerBinding{
			{
				Type:      "durable_object_namespace",
				Name:      "WEBHOOK_RELAY",
				ClassName: "WebhookRelay",
			},
			{
				Type: "secret_text",
				Name: "RELAY_SECRET",
				Text: "relay-secret",
			},
		},
		Migrations: &infra.CloudflareWorkerMigration{
			NewTag:           "v1",
			NewSqliteClasses: []string{"WebhookRelay"},
		},
	}

	require.NoError(t, cloudflareClient.UploadWorker(ctx, testCloudflareToken, "account-1", "relay-worker", &infra.CloudflareWorkerUpload{
		ModuleName:    "webhook_relay.js",
		ModuleContent: []byte("export default {};"),
		Metadata:      workerMetadata,
	}))
	require.NoError(t, cloudflareClient.EnableWorkerOnWorkersSubdomain(ctx, testCloudflareToken, "account-1", "relay-worker"))

	uploadKey := "PUT /accounts/account-1/workers/scripts/relay-worker"
	mediaType, mediaParams, err := mime.ParseMediaType(receivedRequestsByRequestKey[uploadKey].Header.Get("Content-Type"))
	require.NoError(t, err)
	assert.Equal(t, "multipart/form-data", mediaType)

	uploadReader := multipart.NewReader(bytes.NewReader(receivedBodiesByRequestKey[uploadKey]), mediaParams["boundary"])

	metadataPart, err := uploadReader.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "metadata", metadataPart.FormName())
	metadataJSON, err := io.ReadAll(metadataPart)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"main_module": "webhook_relay.js",
		"compatibility_date": "2026-12-01",
		"bindings": [
			{"type": "durable_object_namespace", "name": "WEBHOOK_RELAY", "class_name": "WebhookRelay"},
			{"type": "secret_text", "name": "RELAY_SECRET", "text": "relay-secret"}
		],
		"migrations": {"new_tag": "v1", "new_sqlite_classes": ["WebhookRelay"]}
	}`, string(metadataJSON))

	modulePart, err := uploadReader.NextPart()
	require.NoError(t, err)
	assert.Equal(t, "webhook_relay.js", modulePart.FormName())
	assert.Equal(t, "application/javascript+module", modulePart.Header.Get("Content-Type"))
	moduleContent, err := io.ReadAll(modulePart)
	require.NoError(t, err)
	assert.Equal(t, "export default {};", string(moduleContent))

	assert.JSONEq(t, `{"enabled":true,"previews_enabled":false}`, string(receivedBodiesByRequestKey["POST /accounts/account-1/workers/scripts/relay-worker/subdomain"]))
}

func TestCloudflareClient_Success_WhenWorkerIsDeleted(t *testing.T) {
	cloudflareServer, receivedRequestsByRequestKey, _ := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"DELETE /accounts/account-1/workers/scripts/coding-agent-bridge-relay": successfulCloudflareAnswer(`null`),
	})

	err := infra.NewCloudflareClient(cloudflareServer.URL).DeleteWorker(context.Background(), testCloudflareToken, "account-1", "coding-agent-bridge-relay")
	require.NoError(t, err)

	assert.Equal(t, "true", receivedRequestsByRequestKey["DELETE /accounts/account-1/workers/scripts/coding-agent-bridge-relay"].URL.Query().Get("force"))
}

func TestCloudflareClient_Success_WhenDeletedWorkerDoesNotExist(t *testing.T) {
	cloudflareServer, _, _ := newFakeCloudflareServer(t, map[string]fakeCloudflareAnswer{
		"DELETE /accounts/account-1/workers/scripts/coding-agent-bridge-relay": failedCloudflareAnswer(http.StatusNotFound, 10007, "workers.api.error.script_not_found"),
	})

	err := infra.NewCloudflareClient(cloudflareServer.URL).DeleteWorker(context.Background(), testCloudflareToken, "account-1", "coding-agent-bridge-relay")
	assert.NoError(t, err)
}
