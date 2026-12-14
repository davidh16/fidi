package infra

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// The login shell gets this long to print its PATH.
const loginShellTimeout = 10 * time.Second

// The text around the PATH in the output of the login shell.
const loginShellPathMarker = "<<fidi-path>>"

type DesktopAppClientInterface interface {
	// LoadLoginShellPath sets PATH to the PATH of the login shell of the person.
	LoadLoginShellPath(ctx context.Context) error
	// StartDesktopAppAgain starts a new copy of the installed app, with restartSettingName set to "true".
	StartDesktopAppAgain(restartSettingName string) error
}

// DesktopAppClient does the process work of the installed app.
type DesktopAppClient struct{}

func NewDesktopAppClient() *DesktopAppClient {
	return &DesktopAppClient{}
}

func (desktopAppClient *DesktopAppClient) LoadLoginShellPath(ctx context.Context) error {
	loginShellProgramPath := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	shellCtx, cancelShell := context.WithTimeout(ctx, loginShellTimeout)
	defer cancelShell()

	// The markers keep out the text that the shell files print.
	shellCommand := exec.CommandContext(
		shellCtx,
		loginShellProgramPath,
		"-ilc",
		`printf '`+loginShellPathMarker+`%s`+loginShellPathMarker+`' "$PATH"`,
	)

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
