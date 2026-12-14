package infra

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/davidh16/fidi/bridge_data"
)

// StartDesktopAppAgain opens a new copy of the app.
func (desktopAppClient *DesktopAppClient) StartDesktopAppAgain(restartSettingName string) error {
	runningAppBundlePath, runsFromAppBundle := bridge_data.AppBundlePath()
	if !runsFromAppBundle {
		return fmt.Errorf("the bridge does not run from an app")
	}

	// -n opens a new copy of the app.
	openOutput, err := exec.Command(
		"open",
		"-n",
		"--env",
		restartSettingName+"=true",
		runningAppBundlePath,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open the app again: %w: %s", err, strings.TrimSpace(string(openOutput)))
	}

	return nil
}
