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
	SenderLogin        string `validate:"required"`
	SenderIsBot        bool
	CommentBody        string
	CommentUrl         string
	// CommentFilePath and CommentLineNumber are set for a comment on a line of code.
	CommentFilePath   string
	CommentLineNumber int
	// ReviewState is set for a review, for example "changes_requested".
	ReviewState string
}

type FinishMergedPullRequestInput struct {
	DeliveryUuid       string `validate:"required"`
	RepositoryFullName string `validate:"required"`
	PullRequestNumber  int    `validate:"required"`
}

// SaveAllowedGithubLoginsInput holds the logins as the person typed them, separated by commas or spaces.
type SaveAllowedGithubLoginsInput struct {
	AllowedGithubLoginsText string `validate:"omitempty"`
}
