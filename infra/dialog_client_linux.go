package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const openURLProgram = "xdg-open"

// The notice that replaces each dialog until Fidi draws its own dialogs on Linux.
const linuxDialogNotice = "This window is not ready on Linux yet. Use the fidi command in a terminal for this step."

// showDialogWindow shows the title and the text of the dialog as a desktop notification, and returns a canceled result.
func showDialogWindow(dialogSpecJSON string) (string, error) {
	var shownDialogSpec dialogSpec

	if err := json.Unmarshal([]byte(dialogSpecJSON), &shownDialogSpec); err != nil {
		return "", fmt.Errorf("decode the dialog: %w", err)
	}

	showLinuxDialogNotice(shownDialogSpec.Title)

	return `{"confirmed":false}`, nil
}

// chooseFolderInPanel shows a desktop notification, and returns as if the person canceled.
func chooseFolderInPanel(panelMessage string, chooseButtonTitle string) (string, bool, error) {
	panelTitle, _, _ := strings.Cut(panelMessage, "\n")
	showLinuxDialogNotice(panelTitle)

	return "", false, nil
}

// showLinuxDialogNotice shows the notice through notify-send. A desktop without notify-send shows nothing.
func showLinuxDialogNotice(dialogTitle string) {
	_ = exec.Command("notify-send", "--app-name=Fidi", dialogTitle, linuxDialogNotice).Run()
}

// clipboardCopyCommand returns wl-copy on Wayland, or xclip on X11.
func clipboardCopyCommand(ctx context.Context) (*exec.Cmd, error) {
	if wlCopyPath, err := exec.LookPath("wl-copy"); err == nil {
		return exec.CommandContext(ctx, wlCopyPath), nil
	}

	if xclipPath, err := exec.LookPath("xclip"); err == nil {
		return exec.CommandContext(ctx, xclipPath, "-selection", "clipboard"), nil
	}

	return nil, errors.New("install wl-clipboard or xclip, so Fidi can copy to the clipboard")
}
