package project

type CreateProjectInput struct {
	// LinearProjectReference is the URL, the slug ID or the UUID of the Linear project.
	LinearProjectReference string `validate:"required"`
	// GithubRepository is "owner/name", and empty reads it from the origin remote of the local repository.
	GithubRepository    string
	LocalRepositoryPath string `validate:"required"`
}

type DeleteProjectInput struct {
	GithubRepository string `validate:"required"`
}
