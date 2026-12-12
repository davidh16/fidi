package github_webhook

type GithubWebhookRequest struct {
	EventName    string             `header:"X-GitHub-Event" validate:"required"`
	DeliveryUuid string             `header:"X-GitHub-Delivery" validate:"required"`
	Action       string             `json:"action"`
	Repository   *GithubRepository  `json:"repository"`
	Sender       *GithubUser        `json:"sender"`
	PullRequest  *GithubPullRequest `json:"pull_request"`
	Issue        *GithubIssue       `json:"issue"`
	// Comment is set in issue_comment and pull_request_review_comment events.
	Comment *GithubComment `json:"comment"`
	// Review is set in pull_request_review events.
	Review *GithubReview `json:"review"`
}

type GithubComment struct {
	Body    string `json:"body"`
	HtmlUrl string `json:"html_url"`
	// Path and Line are set for a comment on a line of code.
	Path string `json:"path"`
	Line int    `json:"line"`
}

type GithubReview struct {
	Body    string `json:"body"`
	HtmlUrl string `json:"html_url"`
	State   string `json:"state"`
}

type GithubRepository struct {
	FullName string `json:"full_name" validate:"required"`
}

type GithubUser struct {
	Login string `json:"login" validate:"required"`
	// Type is "Bot" for an app, and "User" for a person.
	Type string `json:"type"`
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
