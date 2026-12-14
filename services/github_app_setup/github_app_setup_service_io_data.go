package github_app_setup

import (
	agentSessionModel "github.com/davidh16/fidi/models/agent_session"
)

type StartGithubAppSetupInput struct {
	AgentKind agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
}

// StartGithubAppSetupOutput gives the local page that starts the setup in the browser, and the channel of the setup result.
type StartGithubAppSetupOutput struct {
	SetupPageUrl         string
	GithubAppSetupOutput <-chan GithubAppSetupOutput
}

// GithubAppSetupOutput is a created and saved GitHub App, or the error that stopped the setup.
type GithubAppSetupOutput struct {
	AgentKind  agentSessionModel.AgentKindEnum
	AppSlug    string
	SetupError error
}

type GetGithubAppManifestFormInput struct {
	SetupState string `validate:"required"`
}

// GithubAppManifestForm is the form that the browser sends to GitHub to create the app.
type GithubAppManifestForm struct {
	GithubFormUrl string
	ManifestJson  string
}

type FinishGithubAppSetupInput struct {
	SetupState   string `validate:"required"`
	ManifestCode string `validate:"required"`
}

// FinishGithubAppSetupOutput gives the GitHub page where the person chooses the repositories of the new app.
type FinishGithubAppSetupOutput struct {
	InstallationUrl string
}
