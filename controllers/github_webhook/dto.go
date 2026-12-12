package github_webhook

type GithubWebhookRequest struct {
	EventName    string             `header:"X-GitHub-Event" validate:"required"`
	DeliveryUuid string             `header:"X-GitHub-Delivery" validate:"required"`
	Action       string             `json:"action"`
	Repository   *GithubRepository  `json:"repository"`
	Sender       *GithubUser        `json:"sender"`
	PullRequest  *GithubPullRequest `json:"pull_request"`
	Issue        *GithubIssue       `json:"issue"`
}

type GithubRepository struct {
	FullName string `json:"full_name" validate:"required"`
}

type GithubUser struct {
	Login string `json:"login" validate:"required"`
}

type GithubPullRequest struct {
	Number int           `json:"number" validate:"required"`
	Head   *GithubBranch `json:"head"`
}

type GithubBranch struct {
	Ref string `json:"ref" validate:"required"`
}

// GithubIssue is also the pull request of an issue_comment event; then PullRequest is set.
type GithubIssue struct {
	Number      int       `json:"number" validate:"required"`
	PullRequest *struct{} `json:"pull_request"`
}
