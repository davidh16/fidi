package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The bridge runs this major version of the Cloudflare CLI through npx.
const wranglerPackage = "wrangler@4"

// The Worker upload and the workers.dev subdomain need workers_scripts:write.
var wranglerLoginScopes = []string{"account:read", "user:read", "workers:write", "workers_scripts:write"}

type WranglerClientInterface interface {
	// LogIn writes a Cloudflare link and a code to loginOutput, and waits until the person allows the access on any device.
	LogIn(ctx context.Context, loginOutput io.Writer) error
	// GetAuthToken returns a valid Cloudflare API token of the login. wrangler refreshes an old token.
	GetAuthToken(ctx context.Context) (string, error)
}

// WranglerClient runs the Cloudflare CLI with a login of the bridge only, apart from the login of the person.
// The CLI does not see the settings of the bridge, as the agents do not.
type WranglerClient struct {
	npxPath            string
	wranglerConfigPath string
	npmCachePath       string
}

// NewWranglerClient keeps the login and the npm cache in bridgeDataPath. An empty npxPath fails each call.
func NewWranglerClient(npxPath string, bridgeDataPath string) *WranglerClient {
	return &WranglerClient{
		npxPath:            npxPath,
		wranglerConfigPath: filepath.Join(bridgeDataPath, "wrangler"),
		npmCachePath:       filepath.Join(bridgeDataPath, "npm-cache"),
	}
}

func (wranglerClient *WranglerClient) LogIn(ctx context.Context, loginOutput io.Writer) error {
	loginArgs := append([]string{"login", "--device", "--scopes"}, wranglerLoginScopes...)

	loginCommand, err := wranglerClient.newWranglerCommand(ctx, loginArgs...)
	if err != nil {
		return err
	}

	loginCommand.Stdout = loginOutput
	loginCommand.Stderr = loginOutput

	if err := loginCommand.Run(); err != nil {
		return fmt.Errorf("the Cloudflare login failed: %w", err)
	}

	return nil
}

func (wranglerClient *WranglerClient) GetAuthToken(ctx context.Context) (string, error) {
	tokenCommand, err := wranglerClient.newWranglerCommand(ctx, "auth", "token", "--json")
	if err != nil {
		return "", err
	}

	var tokenOutput bytes.Buffer
	var tokenErrorOutput bytes.Buffer
	tokenCommand.Stdout = &tokenOutput
	tokenCommand.Stderr = &tokenErrorOutput

	if err := tokenCommand.Run(); err != nil {
		return "", fmt.Errorf("the bridge has no Cloudflare login: %w: %s", err, strings.TrimSpace(tokenErrorOutput.String()))
	}

	var wranglerToken struct {
		Token string `json:"token"`
	}

	if err := json.Unmarshal(tokenOutput.Bytes(), &wranglerToken); err != nil || wranglerToken.Token == "" {
		return "", errors.New("wrangler returned no Cloudflare token")
	}

	return wranglerToken.Token, nil
}

func (wranglerClient *WranglerClient) newWranglerCommand(ctx context.Context, wranglerArgs ...string) (*exec.Cmd, error) {
	if wranglerClient.npxPath == "" {
		return nil, errors.New("the Cloudflare setup needs npx: install Node.js")
	}

	npxArgs := append([]string{"--yes", wranglerPackage}, wranglerArgs...)

	wranglerCommand := exec.CommandContext(ctx, wranglerClient.npxPath, npxArgs...)
	wranglerCommand.Env = append(
		environmentWithoutPrefixes(os.Environ(), agentHiddenEnvironmentPrefixes),
		"XDG_CONFIG_HOME="+wranglerClient.wranglerConfigPath,
		"npm_config_cache="+wranglerClient.npmCachePath,
		"WRANGLER_SEND_METRICS=false",
	)

	return wranglerCommand, nil
}
