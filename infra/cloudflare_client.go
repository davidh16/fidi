package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"
)

const CloudflareAPIBaseURL = "https://api.cloudflare.com/client/v4"

const cloudflareRequestTimeout = 30 * time.Second

// Cloudflare answers with this code when the workers.dev subdomain or the Worker does not exist.
const cloudflareNotFoundErrorCode = 10007

type CloudflareClientInterface interface {
	ListAccountIds(ctx context.Context, apiToken string) ([]string, error)
	// GetWorkersSubdomain returns an empty string when the account has no workers.dev subdomain.
	GetWorkersSubdomain(ctx context.Context, apiToken string, accountId string) (string, error)
	CreateWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workersSubdomain string) error
	// GetWorkerMigrationTag returns an empty string when the Worker does not exist or has no migration.
	GetWorkerMigrationTag(ctx context.Context, apiToken string, accountId string, workerName string) (string, error)
	UploadWorker(ctx context.Context, apiToken string, accountId string, workerName string, workerUpload *CloudflareWorkerUpload) error
	EnableWorkerOnWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workerName string) error
	// DeleteWorker deletes the Worker and the data of its Durable Objects. A Worker that does not exist counts as deleted.
	DeleteWorker(ctx context.Context, apiToken string, accountId string, workerName string) error
}

// CloudflareWorkerUpload is one ES module Worker with its settings.
type CloudflareWorkerUpload struct {
	ModuleName    string
	ModuleContent []byte
	Metadata      CloudflareWorkerMetadata
}

// CloudflareWorkerMetadata is the "metadata" part of a Worker upload.
type CloudflareWorkerMetadata struct {
	MainModule        string                     `json:"main_module"`
	CompatibilityDate string                     `json:"compatibility_date"`
	Bindings          []CloudflareWorkerBinding  `json:"bindings"`
	Migrations        *CloudflareWorkerMigration `json:"migrations,omitempty"`
}

// CloudflareWorkerBinding is a "durable_object_namespace" binding with ClassName, or a "secret_text" binding with Text.
type CloudflareWorkerBinding struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	ClassName string `json:"class_name,omitempty"`
	Text      string `json:"text,omitempty"`
}

// CloudflareWorkerMigration creates Durable Object classes. OldTag is the tag of the deployed Worker.
type CloudflareWorkerMigration struct {
	OldTag           string   `json:"old_tag,omitempty"`
	NewTag           string   `json:"new_tag"`
	NewSqliteClasses []string `json:"new_sqlite_classes"`
}

// CloudflareAPIError is a failed answer of the Cloudflare API, with the codes of its errors.
type CloudflareAPIError struct {
	StatusCode int
	ErrorCodes []int
	Message    string
}

func (cloudflareAPIError *CloudflareAPIError) Error() string {
	return fmt.Sprintf("Cloudflare answered %d: %s", cloudflareAPIError.StatusCode, cloudflareAPIError.Message)
}

func (cloudflareAPIError *CloudflareAPIError) hasErrorCode(errorCode int) bool {
	for _, answeredErrorCode := range cloudflareAPIError.ErrorCodes {
		if answeredErrorCode == errorCode {
			return true
		}
	}

	return false
}

type CloudflareClient struct {
	apiBaseURL string
	httpClient *http.Client
}

func NewCloudflareClient(apiBaseURL string) *CloudflareClient {
	return &CloudflareClient{
		apiBaseURL: strings.TrimRight(apiBaseURL, "/"),
		httpClient: &http.Client{
			Timeout: cloudflareRequestTimeout,
		},
	}
}

func (cloudflareClient *CloudflareClient) ListAccountIds(ctx context.Context, apiToken string) ([]string, error) {
	var cloudflareAccounts []struct {
		Id string `json:"id"`
	}

	listAccountsRequest := cloudflareAPIRequest{
		method:   http.MethodGet,
		apiPath:  "/accounts",
		apiToken: apiToken,
	}

	if err := cloudflareClient.doCloudflareRequest(ctx, listAccountsRequest, &cloudflareAccounts); err != nil {
		return nil, err
	}

	accountIds := make([]string, 0, len(cloudflareAccounts))

	for _, cloudflareAccount := range cloudflareAccounts {
		accountIds = append(accountIds, cloudflareAccount.Id)
	}

	return accountIds, nil
}

func (cloudflareClient *CloudflareClient) GetWorkersSubdomain(ctx context.Context, apiToken string, accountId string) (string, error) {
	var workersSubdomain struct {
		Subdomain string `json:"subdomain"`
	}

	getSubdomainRequest := cloudflareAPIRequest{
		method:   http.MethodGet,
		apiPath:  "/accounts/" + accountId + "/workers/subdomain",
		apiToken: apiToken,
	}

	err := cloudflareClient.doCloudflareRequest(ctx, getSubdomainRequest, &workersSubdomain)

	var cloudflareAPIError *CloudflareAPIError
	if errors.As(err, &cloudflareAPIError) && cloudflareAPIError.hasErrorCode(cloudflareNotFoundErrorCode) {
		return "", nil
	}

	return workersSubdomain.Subdomain, err
}

func (cloudflareClient *CloudflareClient) CreateWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workersSubdomain string) error {
	requestBody, err := json.Marshal(map[string]string{"subdomain": workersSubdomain})
	if err != nil {
		return err
	}

	createSubdomainRequest := cloudflareAPIRequest{
		method:      http.MethodPut,
		apiPath:     "/accounts/" + accountId + "/workers/subdomain",
		apiToken:    apiToken,
		contentType: "application/json",
		requestBody: bytes.NewReader(requestBody),
	}

	return cloudflareClient.doCloudflareRequest(ctx, createSubdomainRequest, nil)
}

func (cloudflareClient *CloudflareClient) GetWorkerMigrationTag(ctx context.Context, apiToken string, accountId string, workerName string) (string, error) {
	var workerService struct {
		DefaultEnvironment struct {
			Script struct {
				MigrationTag string `json:"migration_tag"`
			} `json:"script"`
		} `json:"default_environment"`
	}

	getWorkerServiceRequest := cloudflareAPIRequest{
		method:   http.MethodGet,
		apiPath:  "/accounts/" + accountId + "/workers/services/" + workerName,
		apiToken: apiToken,
	}

	err := cloudflareClient.doCloudflareRequest(ctx, getWorkerServiceRequest, &workerService)

	var cloudflareAPIError *CloudflareAPIError
	if errors.As(err, &cloudflareAPIError) && cloudflareAPIError.StatusCode == http.StatusNotFound {
		return "", nil
	}

	return workerService.DefaultEnvironment.Script.MigrationTag, err
}

func (cloudflareClient *CloudflareClient) UploadWorker(ctx context.Context, apiToken string, accountId string, workerName string, workerUpload *CloudflareWorkerUpload) error {
	metadataJSON, err := json.Marshal(workerUpload.Metadata)
	if err != nil {
		return err
	}

	var uploadBody bytes.Buffer
	uploadWriter := multipart.NewWriter(&uploadBody)

	metadataPart, err := uploadWriter.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="metadata"`},
		"Content-Type":        {"application/json"},
	})
	if err != nil {
		return err
	}

	if _, err := metadataPart.Write(metadataJSON); err != nil {
		return err
	}

	modulePart, err := uploadWriter.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name=%q; filename=%q`, workerUpload.ModuleName, workerUpload.ModuleName)},
		"Content-Type":        {"application/javascript+module"},
	})
	if err != nil {
		return err
	}

	if _, err := modulePart.Write(workerUpload.ModuleContent); err != nil {
		return err
	}

	if err := uploadWriter.Close(); err != nil {
		return err
	}

	uploadWorkerRequest := cloudflareAPIRequest{
		method:      http.MethodPut,
		apiPath:     "/accounts/" + accountId + "/workers/scripts/" + workerName,
		apiToken:    apiToken,
		contentType: uploadWriter.FormDataContentType(),
		requestBody: &uploadBody,
	}

	return cloudflareClient.doCloudflareRequest(ctx, uploadWorkerRequest, nil)
}

func (cloudflareClient *CloudflareClient) EnableWorkerOnWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workerName string) error {
	requestBody, err := json.Marshal(map[string]bool{"enabled": true, "previews_enabled": false})
	if err != nil {
		return err
	}

	enableWorkerRequest := cloudflareAPIRequest{
		method:      http.MethodPost,
		apiPath:     "/accounts/" + accountId + "/workers/scripts/" + workerName + "/subdomain",
		apiToken:    apiToken,
		contentType: "application/json",
		requestBody: bytes.NewReader(requestBody),
	}

	return cloudflareClient.doCloudflareRequest(ctx, enableWorkerRequest, nil)
}

func (cloudflareClient *CloudflareClient) DeleteWorker(ctx context.Context, apiToken string, accountId string, workerName string) error {
	deleteWorkerRequest := cloudflareAPIRequest{
		method:   http.MethodDelete,
		apiPath:  "/accounts/" + accountId + "/workers/scripts/" + workerName + "?force=true",
		apiToken: apiToken,
	}

	err := cloudflareClient.doCloudflareRequest(ctx, deleteWorkerRequest, nil)

	var cloudflareAPIError *CloudflareAPIError
	if errors.As(err, &cloudflareAPIError) && (cloudflareAPIError.StatusCode == http.StatusNotFound || cloudflareAPIError.hasErrorCode(cloudflareNotFoundErrorCode)) {
		return nil
	}

	return err
}

// doCloudflareRequest sends one request, and decodes the "result" of the answer into resultBody. A nil resultBody skips the result.
func (cloudflareClient *CloudflareClient) doCloudflareRequest(ctx context.Context, apiRequest cloudflareAPIRequest, resultBody any) error {
	cloudflareRequest, err := http.NewRequestWithContext(ctx, apiRequest.method, cloudflareClient.apiBaseURL+apiRequest.apiPath, apiRequest.requestBody)
	if err != nil {
		return err
	}

	cloudflareRequest.Header.Set("Authorization", "Bearer "+apiRequest.apiToken)

	if apiRequest.contentType != "" {
		cloudflareRequest.Header.Set("Content-Type", apiRequest.contentType)
	}

	cloudflareResponse, err := cloudflareClient.httpClient.Do(cloudflareRequest)
	if err != nil {
		return err
	}

	defer cloudflareResponse.Body.Close()

	cloudflareResponseBody, err := io.ReadAll(cloudflareResponse.Body)
	if err != nil {
		return err
	}

	var answer cloudflareAnswer
	decodeErr := json.Unmarshal(cloudflareResponseBody, &answer)

	if decodeErr != nil || !answer.Success || cloudflareResponse.StatusCode < 200 || cloudflareResponse.StatusCode > 299 {
		cloudflareAPIError := &CloudflareAPIError{
			StatusCode: cloudflareResponse.StatusCode,
			Message:    strings.TrimSpace(string(cloudflareResponseBody)),
		}

		errorMessages := []string{}

		for _, answerError := range answer.Errors {
			cloudflareAPIError.ErrorCodes = append(cloudflareAPIError.ErrorCodes, answerError.Code)
			errorMessages = append(errorMessages, fmt.Sprintf("%s (code %d)", answerError.Message, answerError.Code))
		}

		if len(errorMessages) > 0 {
			cloudflareAPIError.Message = strings.Join(errorMessages, "; ")
		}

		return cloudflareAPIError
	}

	if resultBody == nil {
		return nil
	}

	if err := json.Unmarshal(answer.Result, resultBody); err != nil {
		return errors.Join(errors.New("decode the Cloudflare answer"), err)
	}

	return nil
}

// cloudflareAPIRequest is one call of the Cloudflare API. An empty contentType sends no Content-Type header.
type cloudflareAPIRequest struct {
	method      string
	apiPath     string
	apiToken    string
	contentType string
	requestBody io.Reader
}

type cloudflareAnswer struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
}
