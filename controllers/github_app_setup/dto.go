package github_app_setup

type ShowGithubAppSetupPageRequest struct {
	SetupState string `param:"setup_state" validate:"required"`
}

// FinishGithubAppSetupRequest is the redirect from GitHub after the person creates the app.
type FinishGithubAppSetupRequest struct {
	SetupState   string `query:"state" validate:"required"`
	ManifestCode string `query:"code" validate:"required"`
}
