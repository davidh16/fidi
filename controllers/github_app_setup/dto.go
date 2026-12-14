package github_app_setup

type ShowGithubAppSetupPageRequest struct {
	SetupState string `json:"setup_state" param:"setup_state" validate:"required"`
}

// FinishGithubAppSetupRequest is the redirect from GitHub after the person creates the app.
type FinishGithubAppSetupRequest struct {
	SetupState   string `json:"state" query:"state" validate:"required"`
	ManifestCode string `json:"code" query:"code" validate:"required"`
}
