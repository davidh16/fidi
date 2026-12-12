package github_webhook

type RegisterPullRequestInput struct {
	DeliveryUuid       string `validate:"required"`
	RepositoryFullName string `validate:"required"`
	PullRequestNumber  int    `validate:"required"`
	BranchName         string `validate:"required"`
}

type RoutePullRequestCommentInput struct {
	EventName          string `validate:"required"`
	DeliveryUuid       string `validate:"required"`
	RepositoryFullName string `validate:"required"`
	PullRequestNumber  int    `validate:"required"`
	SenderLogin        string
}
