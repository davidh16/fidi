package sentinel_errors

const (
	InvalidProjectInputErrCategory = "INVALID_PROJECT_INPUT"
	InvalidProjectInputErrMessage  = "The project input does not meet the service contract."

	InvalidGithubRepositoryErrCategory = "INVALID_GITHUB_REPOSITORY"
	InvalidGithubRepositoryErrMessage  = "The GitHub repository must have the form owner/name."

	InvalidLocalRepositoryPathErrCategory = "INVALID_LOCAL_REPOSITORY_PATH"
	InvalidLocalRepositoryPathErrMessage  = "The local repository path must be a folder that contains a git repository."

	GithubRemoteNotFoundErrCategory = "GITHUB_REMOTE_NOT_FOUND"
	GithubRemoteNotFoundErrMessage  = "The local repository has no origin remote. Add the GitHub repository as origin, or give it by hand."

	LinearProjectLookupFailedErrCategory = "LINEAR_PROJECT_LOOKUP_FAILED"
	LinearProjectLookupFailedErrMessage  = "Linear did not return the project. Check the project URL and the access of the Linear app."

	DuplicateProjectErrCategory = "DUPLICATE_PROJECT"
	DuplicateProjectErrMessage  = "A project with this Linear project or GitHub repository already exists."

	ProjectNotFoundErrCategory = "PROJECT_NOT_FOUND"
	ProjectNotFoundErrMessage  = "No project has this GitHub repository."

	ProjectStorageFailedErrCategory = "PROJECT_STORAGE_FAILED"
)
