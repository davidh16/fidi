package infra

import (
	"errors"
	"os"
)

type CentralInfra struct {
	LinearClient LinearClientInterface
}

func NewCentralInfra() (*CentralInfra, error) {
	linearClientID := os.Getenv("LINEAR_CLAUDE_CLIENT_ID")
	linearClientSecret := os.Getenv("LINEAR_CLAUDE_CLIENT_SECRET")

	if linearClientID == "" || linearClientSecret == "" {
		linearClientID = os.Getenv("LINEAR_CODEX_CLIENT_ID")
		linearClientSecret = os.Getenv("LINEAR_CODEX_CLIENT_SECRET")
	}

	if linearClientID == "" || linearClientSecret == "" {
		return nil, errors.New("set the client ID and secret of the Claude or Codex Linear app")
	}

	return &CentralInfra{
		LinearClient: NewLinearClient(LinearAPIBaseURL, linearClientID, linearClientSecret),
	}, nil
}
