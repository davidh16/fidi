package infratest

import (
	"context"
	"sync"

	"github.com/davidh16/fidi/infra"
)

// FakeCloudflareClient keeps one account with an optional workers.dev subdomain and an optional deployed Worker.
type FakeCloudflareClient struct {
	WorkersSubdomain     string
	CreatedSubdomains    []string
	DeployedMigrationTag string
	WorkerUploads        []*infra.CloudflareWorkerUpload
	EnabledWorkerNames   []string
	DeletedWorkerNames   []string
	recordsMutex         sync.Mutex
}

func (fakeCloudflare *FakeCloudflareClient) ListAccountIds(ctx context.Context, apiToken string) ([]string, error) {
	return []string{"account-1"}, nil
}

func (fakeCloudflare *FakeCloudflareClient) GetWorkersSubdomain(ctx context.Context, apiToken string, accountId string) (string, error) {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	return fakeCloudflare.WorkersSubdomain, nil
}

func (fakeCloudflare *FakeCloudflareClient) CreateWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workersSubdomain string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.WorkersSubdomain = workersSubdomain
	fakeCloudflare.CreatedSubdomains = append(fakeCloudflare.CreatedSubdomains, workersSubdomain)

	return nil
}

func (fakeCloudflare *FakeCloudflareClient) GetWorkerMigrationTag(ctx context.Context, apiToken string, accountId string, workerName string) (string, error) {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	return fakeCloudflare.DeployedMigrationTag, nil
}

func (fakeCloudflare *FakeCloudflareClient) UploadWorker(ctx context.Context, apiToken string, accountId string, workerName string, workerUpload *infra.CloudflareWorkerUpload) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.WorkerUploads = append(fakeCloudflare.WorkerUploads, workerUpload)

	if workerUpload.Metadata.Migrations != nil {
		fakeCloudflare.DeployedMigrationTag = workerUpload.Metadata.Migrations.NewTag
	}

	return nil
}

func (fakeCloudflare *FakeCloudflareClient) EnableWorkerOnWorkersSubdomain(ctx context.Context, apiToken string, accountId string, workerName string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.EnabledWorkerNames = append(fakeCloudflare.EnabledWorkerNames, workerName)

	return nil
}

func (fakeCloudflare *FakeCloudflareClient) DeleteWorker(ctx context.Context, apiToken string, accountId string, workerName string) error {
	fakeCloudflare.recordsMutex.Lock()
	defer fakeCloudflare.recordsMutex.Unlock()

	fakeCloudflare.DeletedWorkerNames = append(fakeCloudflare.DeletedWorkerNames, workerName)

	return nil
}
