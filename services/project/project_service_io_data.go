package project

type CreateProjectInput struct {
	LinearProjectReference string `validate:"required"`
	GithubRepository       string `validate:"required"`
	LocalRepositoryPath    string `validate:"required"`
}

type DeleteProjectInput struct {
	GithubRepository string `validate:"required"`
}
