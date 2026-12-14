package menubar

import (
	"context"
	"errors"
	"strings"

	"github.com/davidh16/fidi/infra"
	"github.com/davidh16/fidi/services"
)

// showDialogError shows failureTitle and the error in a dialog. A canceled dialog shows nothing.
func (bridgeMenu *BridgeMenu) showDialogError(menuCtx context.Context, failureTitle string, err error) {
	if errors.Is(err, infra.ErrDialogCanceled) {
		return
	}

	bridgeMenu.appLogger.Warn().Err(err).Msg(failureTitle)

	bridgeMenu.showMessage(menuCtx, infra.Dialog{
		Title:  failureTitle,
		Tone:   infra.ErrorDialogToneEnum,
		Blocks: errorDialogBlocks(err),
	})
}

// showMessage shows dialog with only its confirm button, and logs a dialog that fails.
func (bridgeMenu *BridgeMenu) showMessage(menuCtx context.Context, dialog infra.Dialog) {
	if err := bridgeMenu.dialogClient.ShowMessage(menuCtx, dialog); err != nil {
		bridgeMenu.appLogger.Warn().Err(err).Msg("failed to show the dialog")
	}
}

// errorDialogBlocks shows the message of the error and its cause. It leaves out the general message of an internal error.
func errorDialogBlocks(err error) []infra.DialogBlock {
	var businessError *services.BusinessError
	if !errors.As(err, &businessError) || businessError.OriginalError == nil {
		return []infra.DialogBlock{infra.DialogText(sentenceCase(err.Error()))}
	}

	if businessError.Message == services.InternalErrMessage {
		return []infra.DialogBlock{infra.DialogNote("Cause: " + businessError.OriginalError.Error())}
	}

	return []infra.DialogBlock{
		infra.DialogText(sentenceCase(err.Error())),
		infra.DialogNote("Cause: " + businessError.OriginalError.Error()),
	}
}

// sentenceCase starts the text with a capital letter. Go error texts start in lowercase, and a dialog shows them as sentences.
func sentenceCase(sentenceText string) string {
	if sentenceText == "" {
		return sentenceText
	}

	return strings.ToUpper(sentenceText[:1]) + sentenceText[1:]
}
