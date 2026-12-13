package sentinel_errors

const (
	InvalidGithubLoginErrCategory = "INVALID_GITHUB_LOGIN"
	InvalidGithubLoginErrMessage  = "A GitHub login has only letters, digits and single hyphens, has at most 39 characters, and does not start or end with a hyphen."

	AllowedGithubLoginsStorageFailedErrCategory = "ALLOWED_GITHUB_LOGINS_STORAGE_FAILED"
)
