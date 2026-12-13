package infra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// The title of every dialog of the bridge.
const macDialogTitle = "Fidi"

// ErrMacDialogCanceled is the error of a dialog that the user closed with "Cancel".
var ErrMacDialogCanceled = errors.New("the dialog was canceled")

type MacDialogClientInterface interface {
	ChooseFolder(ctx context.Context, dialogPrompt string) (string, error)
	AskForText(ctx context.Context, dialogPrompt string, initialAnswer string) (string, error)
	AskForSecretText(ctx context.Context, dialogPrompt string) (string, error)
	AskForConfirmation(ctx context.Context, dialogPrompt string, confirmButtonTitle string) error
	ShowMessage(ctx context.Context, dialogMessage string) error
	OpenURL(ctx context.Context, pageURL string) error
	CopyToClipboard(ctx context.Context, clipboardText string) error
}

// MacDialogClient shows macOS dialogs through osascript, so the bridge needs no window library.
type MacDialogClient struct{}

func NewMacDialogClient() *MacDialogClient {
	return &MacDialogClient{}
}

// ChooseFolder returns the POSIX path of the chosen folder, with a trailing slash.
func (macDialogClient *MacDialogClient) ChooseFolder(ctx context.Context, dialogPrompt string) (string, error) {
	return runAppleScript(ctx, `POSIX path of (choose folder with prompt (item 1 of argv))`, dialogPrompt)
}

// AskForText shows initialAnswer in the text field, ready to edit.
func (macDialogClient *MacDialogClient) AskForText(ctx context.Context, dialogPrompt string, initialAnswer string) (string, error) {
	return runAppleScript(
		ctx,
		`text returned of (display dialog (item 1 of argv) default answer (item 3 of argv) with title (item 2 of argv))`,
		dialogPrompt,
		macDialogTitle,
		initialAnswer,
	)
}

// AskForSecretText shows dots instead of the typed text, for a token or a password.
func (macDialogClient *MacDialogClient) AskForSecretText(ctx context.Context, dialogPrompt string) (string, error) {
	return runAppleScript(
		ctx,
		`text returned of (display dialog (item 1 of argv) default answer "" with title (item 2 of argv) with hidden answer)`,
		dialogPrompt,
		macDialogTitle,
	)
}

// AskForConfirmation returns ErrMacDialogCanceled when the user does not confirm.
func (macDialogClient *MacDialogClient) AskForConfirmation(ctx context.Context, dialogPrompt string, confirmButtonTitle string) error {
	_, err := runAppleScript(
		ctx,
		`display dialog (item 1 of argv) with title (item 2 of argv) buttons {"Cancel", item 3 of argv} default button 2 cancel button 1 with icon caution`,
		dialogPrompt,
		macDialogTitle,
		confirmButtonTitle,
	)

	return err
}

func (macDialogClient *MacDialogClient) ShowMessage(ctx context.Context, dialogMessage string) error {
	_, err := runAppleScript(
		ctx,
		`display dialog (item 1 of argv) with title (item 2 of argv) buttons {"OK"} default button 1`,
		dialogMessage,
		macDialogTitle,
	)

	return err
}

// runAppleScript runs appleScriptStatement with scriptArgs as argv, and returns its trimmed output.
// The arguments go in argv, so no text of the user becomes AppleScript code.
func runAppleScript(ctx context.Context, appleScriptStatement string, scriptArgs ...string) (string, error) {
	osascriptArgs := []string{
		"-e", "on run argv",
		// The dialog of a menu bar program opens behind other windows unless osascript comes to the front.
		"-e", "tell me to activate",
		"-e", appleScriptStatement,
		"-e", "end run",
	}

	osascriptCommand := exec.CommandContext(ctx, "osascript", append(osascriptArgs, scriptArgs...)...)

	var osascriptStdout bytes.Buffer
	var osascriptStderr bytes.Buffer

	osascriptCommand.Stdout = &osascriptStdout
	osascriptCommand.Stderr = &osascriptStderr

	if err := osascriptCommand.Run(); err != nil {
		// AppleScript reports "User canceled" with the error number -128.
		if strings.Contains(osascriptStderr.String(), "(-128)") {
			return "", ErrMacDialogCanceled
		}

		return "", fmt.Errorf("osascript: %w: %s", err, strings.TrimSpace(osascriptStderr.String()))
	}

	return strings.TrimSpace(osascriptStdout.String()), nil
}

// OpenURL opens pageURL in the default browser.
func (macDialogClient *MacDialogClient) OpenURL(ctx context.Context, pageURL string) error {
	openCommandOutput, err := exec.CommandContext(ctx, "open", pageURL).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open %s: %w: %s", pageURL, err, strings.TrimSpace(string(openCommandOutput)))
	}

	return nil
}

func (macDialogClient *MacDialogClient) CopyToClipboard(ctx context.Context, clipboardText string) error {
	copyCommand := exec.CommandContext(ctx, "pbcopy")
	copyCommand.Stdin = strings.NewReader(clipboardText)

	if err := copyCommand.Run(); err != nil {
		return fmt.Errorf("pbcopy: %w", err)
	}

	return nil
}
