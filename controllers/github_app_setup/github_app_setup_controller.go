package github_app_setup

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/davidh16/coding-agent-bridge/controllers/controller_errors"
	"github.com/davidh16/coding-agent-bridge/logger"
	githubAppSetupServicePackage "github.com/davidh16/coding-agent-bridge/services/github_app_setup"
	"github.com/davidh16/coding-agent-bridge/validator"

	"github.com/labstack/echo/v4"
)

// githubAppSetupPageTemplate sends the manifest form to GitHub as soon as the page opens.
var githubAppSetupPageTemplate = template.Must(template.New("github_app_setup_page").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Create the GitHub App</title></head>
<body style="font-family: -apple-system, sans-serif; margin: 3em;">
<form id="github-app-manifest-form" method="post" action="{{.GithubFormURL}}">
<input type="hidden" name="manifest" value="{{.ManifestJSON}}">
<p>The bridge sends you to GitHub to create the app.</p>
<button type="submit">Continue to GitHub</button>
</form>
<script>document.getElementById("github-app-manifest-form").submit();</script>
</body>
</html>
`))

type GithubAppSetupController struct {
	inputValidator        *validator.Validator
	appLogger             *logger.Logger
	GithubAppSetupService githubAppSetupServicePackage.GithubAppSetupServiceInterface
}

func NewGithubAppSetupController(
	inputValidator *validator.Validator,
	appLogger *logger.Logger,
	githubAppSetupService githubAppSetupServicePackage.GithubAppSetupServiceInterface,
) *GithubAppSetupController {
	return &GithubAppSetupController{
		inputValidator:        inputValidator,
		appLogger:             appLogger,
		GithubAppSetupService: githubAppSetupService,
	}
}

// ShowGithubAppSetupPage answers with the page that sends the manifest of the new app to GitHub.
func (githubAppSetupController *GithubAppSetupController) ShowGithubAppSetupPage(echoContext echo.Context) error {
	ctx := echoContext.Request().Context()

	setupPageRequest := new(ShowGithubAppSetupPageRequest)
	if err := echoContext.Bind(setupPageRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := githubAppSetupController.inputValidator.ValidateRequest(setupPageRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	githubAppManifestForm, err := githubAppSetupController.GithubAppSetupService.GetGithubAppManifestForm(ctx, &githubAppSetupServicePackage.GetGithubAppManifestFormInput{
		SetupState: setupPageRequest.SetupState,
	})
	if err != nil {
		return err
	}

	var setupPageHTML bytes.Buffer
	if err := githubAppSetupPageTemplate.Execute(&setupPageHTML, githubAppManifestForm); err != nil {
		return err
	}

	return echoContext.HTMLBlob(http.StatusOK, setupPageHTML.Bytes())
}

// FinishGithubAppSetup saves the new app, and sends the browser to the GitHub page that installs it on repositories.
func (githubAppSetupController *GithubAppSetupController) FinishGithubAppSetup(echoContext echo.Context) error {
	ctx := echoContext.Request().Context()

	finishSetupRequest := new(FinishGithubAppSetupRequest)
	if err := echoContext.Bind(finishSetupRequest); err != nil {
		return controller_errors.RequestBindingError(err)
	}

	if err := githubAppSetupController.inputValidator.ValidateRequest(finishSetupRequest); err != nil {
		return controller_errors.RequestValidationError(err)
	}

	finishSetupOutput, err := githubAppSetupController.GithubAppSetupService.FinishGithubAppSetup(ctx, &githubAppSetupServicePackage.FinishGithubAppSetupInput{
		SetupState:   finishSetupRequest.SetupState,
		ManifestCode: finishSetupRequest.ManifestCode,
	})
	if err != nil {
		return err
	}

	return echoContext.Redirect(http.StatusFound, finishSetupOutput.InstallationURL)
}
