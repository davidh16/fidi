package github_webhook

type GithubWebhookRequest struct {
	EventName    string             `header:"X-GitHub-Event" validate:"required"`
	DeliveryUuid string             `header:"X-GitHub-Delivery" validate:"required"`
	Action       string             `json:"action" validate:"omitempty"`
	Repository   *GithubRepository  `json:"repository" validate:"omitempty"`
	Sender       *GithubUser        `json:"sender" validate:"omitempty"`
	PullRequest  *GithubPullRequest `json:"pull_request" validate:"omitempty"`
	Issue        *GithubIssue       `json:"issue" validate:"omitempty"`
	// Comment is set in issue_comment and pull_request_review_comment events.
	Comment *GithubComment `json:"comment" validate:"omitempty"`
	// Review is set in pull_request_review events.
	Review *GithubReview `json:"review" validate:"omitempty"`
}

type GithubComment struct {
	Body    string `json:"body" validate:"omitempty"`
	HtmlUrl string `json:"html_url" validate:"omitempty"`
	// Path and Line are set for a comment on a line of code.
	Path string `json:"path" validate:"omitempty"`
	Line int    `json:"line" validate:"omitempty"`
}

type GithubReview struct {
	Body    string `json:"body" validate:"omitempty"`
	HtmlUrl string `json:"html_url" validate:"omitempty"`
	State   string `json:"state" validate:"omitempty"`
}

type GithubRepository struct {
	FullName string `json:"full_name" validate:"required"`
}

type GithubUser struct {
	Login string `json:"login" validate:"required"`
	// Type is "Bot" for an app, and "User" for a person.
	Type string `json:"type" validate:"omitempty"`
}

type GithubPullRequest struct {
	Number int           `json:"number" validate:"required"`
	Head   *GithubBranch `json:"head" validate:"omitempty"`
	Merged bool          `json:"merged" validate:"omitempty"`
}

type GithubBranch struct {
	Ref string `json:"ref" validate:"required"`
}

// GithubIssue is also the pull request of an issue_comment event; then PullRequest is set.
type GithubIssue struct {
	Number      int       `json:"number" validate:"required"`
	PullRequest *struct{} `json:"pull_request" validate:"omitempty"`
}
