package github_app_setup

import (
	agentSessionModel "github.com/davidh16/coding-agent-bridge/models/agent_session"
)

type StartGithubAppSetupInput struct {
	AgentKind agentSessionModel.AgentKindEnum `validate:"required,oneof=claude codex"`
}

// StartGithubAppSetupOutput gives the local page that starts the setup in the browser.
// GithubAppSetupResult gets one result when the setup ends.
type StartGithubAppSetupOutput struct {
	SetupPageURL         string
	GithubAppSetupResult <-chan GithubAppSetupResult
}

// GithubAppSetupResult is a created and saved GitHub App, or the error that stopped the setup.
type GithubAppSetupResult struct {
	AgentKind agentSessionModel.AgentKindEnum
	AppSlug   string
	Err       error
}

type GetGithubAppManifestFormInput struct {
	SetupState string `validate:"required"`
}

// GithubAppManifestForm is the form that the browser sends to GitHub to create the app.
type GithubAppManifestForm struct {
	GithubFormURL string
	ManifestJSON  string
}

type FinishGithubAppSetupInput struct {
	SetupState   string `validate:"required"`
	ManifestCode string `validate:"required"`
}

// FinishGithubAppSetupOutput gives the GitHub page where the person chooses the repositories of the new app.
type FinishGithubAppSetupOutput struct {
	InstallationURL string
}
