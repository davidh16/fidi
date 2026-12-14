// Package bridge_data finds the data folder of the bridge and the default paths inside it.
package bridge_data

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The folder in ~/Library/Application Support on macOS, or in ~/.config on Linux, that holds the data and the settings of the bridge.
const bridgeDataFolderName = "fidi"

const bridgeSettingsFileName = "settings.env"

// EnvFileName is the name of the optional .env file in the working folder and in the data folder.
const EnvFileName = ".env"

// The login shell gets this long to print its PATH.
const loginShellTimeout = 10 * time.Second

// The text around the PATH in the output of the login shell.
const loginShellPathMarker = "<<fidi-path>>"

const (
	defaultServerBindAddress = "127.0.0.1"
	defaultServerBindPort    = "8080"
)

// BridgeDataFolderPath returns ~/Library/Application Support/fidi on macOS, or ~/.config/fidi on Linux. It does not create the folder.
func BridgeDataFolderPath() (string, error) {
	userConfigPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the Application Support folder: %w", err)
	}

	return filepath.Join(userConfigPath, bridgeDataFolderName), nil
}

// PathSetting returns the value of the setting pathSettingName.
// An empty setting gives defaultPathInDataFolder inside the data folder of the bridge.
func PathSetting(pathSettingName string, defaultPathInDataFolder string) (string, error) {
	settingPath := os.Getenv(pathSettingName)
	if settingPath != "" {
		return settingPath, nil
	}

	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(bridgeDataFolderPath, defaultPathInDataFolder), nil
}

// BridgeSettingsFilePath returns the settings file that only the bridge writes. It is loaded after .env.
func BridgeSettingsFilePath() (string, error) {
	bridgeDataFolderPath, err := BridgeDataFolderPath()
	if err != nil {
		return "", err
	}

	return filepath.Join(bridgeDataFolderPath, bridgeSettingsFileName), nil
}

// LoadLoginShellPath sets PATH to the PATH of the login shell of the person.
func LoadLoginShellPath(ctx context.Context) error {
	loginShellProgramPath := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	shellCtx, cancelShell := context.WithTimeout(ctx, loginShellTimeout)
	defer cancelShell()

	// The markers keep out the text that the shell files print.
	shellCommand := exec.CommandContext(shellCtx, loginShellProgramPath, "-ilc", `printf '`+loginShellPathMarker+`%s`+loginShellPathMarker+`' "$PATH"`)

	shellOutput, err := shellCommand.Output()
	if err != nil {
		return fmt.Errorf("read the PATH of %s: %w", loginShellProgramPath, err)
	}

	_, pathAndRest, startMarkerFound := strings.Cut(string(shellOutput), loginShellPathMarker)
	if !startMarkerFound {
		return fmt.Errorf("%s printed no PATH", loginShellProgramPath)
	}

	shellPathValue, _, endMarkerFound := strings.Cut(pathAndRest, loginShellPathMarker)
	if !endMarkerFound || shellPathValue == "" {
		return fmt.Errorf("%s printed no PATH", loginShellProgramPath)
	}

	return os.Setenv("PATH", shellPathValue)
}

// LocalServerAddress returns the host and port that the server listens on.
func LocalServerAddress() string {
	return net.JoinHostPort(
		cmp.Or(os.Getenv("SERVER_BIND_ADDRESS"), defaultServerBindAddress),
		LocalServerPort(),
	)
}

// LocalServerBaseURL returns the address of the server for a browser on this computer.
func LocalServerBaseURL() string {
	return "http://" + defaultServerBindAddress + ":" + LocalServerPort()
}

func LocalServerPort() string {
	return cmp.Or(os.Getenv("SERVER_BIND_PORT"), defaultServerBindPort)
}
