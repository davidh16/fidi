package infra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

const defaultDialogConfirmButtonTitle = "OK"

// ErrDialogCanceled is the error of a dialog that the user closed with "Cancel".
var ErrDialogCanceled = errors.New("the dialog was canceled")

// DialogToneEnum puts a colored symbol before the title.
type DialogToneEnum string

const (
	NeutralDialogToneEnum DialogToneEnum = ""
	SuccessDialogToneEnum DialogToneEnum = "success"
	WarningDialogToneEnum DialogToneEnum = "warning"
	ErrorDialogToneEnum   DialogToneEnum = "error"
)

type DialogBlockKindEnum string

const (
	TextDialogBlockKindEnum    DialogBlockKindEnum = "text"
	NoteDialogBlockKindEnum    DialogBlockKindEnum = "note"
	StepsDialogBlockKindEnum   DialogBlockKindEnum = "steps"
	SectionDialogBlockKindEnum DialogBlockKindEnum = "section"
	StatusDialogBlockKindEnum  DialogBlockKindEnum = "status"
	ItemDialogBlockKindEnum    DialogBlockKindEnum = "item"
	CopyDialogBlockKindEnum    DialogBlockKindEnum = "copy"
)

// DialogSymbolEnum names an icon before the label of an item row. Each system draws it with its own icon.
type DialogSymbolEnum string

const (
	NoDialogSymbolEnum      DialogSymbolEnum = ""
	PersonDialogSymbolEnum  DialogSymbolEnum = "person"
	PeopleDialogSymbolEnum  DialogSymbolEnum = "people"
	AppDialogSymbolEnum     DialogSymbolEnum = "app"
	FolderDialogSymbolEnum  DialogSymbolEnum = "folder"
	ProjectDialogSymbolEnum DialogSymbolEnum = "project"
	CodeDialogSymbolEnum    DialogSymbolEnum = "code"
)

// filePanelKind says what a system file panel chooses. The C code of each system uses the same numbers.
type filePanelKind int

const (
	folderFilePanelKind   filePanelKind = 0
	openFileFilePanelKind filePanelKind = 1
	saveFileFilePanelKind filePanelKind = 2
)

// dialogInputKindEnum says which input a dialog shows under its blocks.
type dialogInputKindEnum string

const (
	noneDialogInputKindEnum   dialogInputKindEnum = "none"
	textDialogInputKindEnum   dialogInputKindEnum = "text"
	secretDialogInputKindEnum dialogInputKindEnum = "secret"
	numberDialogInputKindEnum dialogInputKindEnum = "number"
)

// Dialog is one dialog: a title, then its blocks from top to bottom, then the input and the buttons.
type Dialog struct {
	Title  string
	Tone   DialogToneEnum
	Blocks []DialogBlock
	// Empty means "OK".
	ConfirmButtonTitle string
	// ConfirmIsDestructive shows the confirm button in red, for an action that deletes something.
	ConfirmIsDestructive bool
}

// DialogBlock is one part of a dialog. Its kind says which fields it uses.
type DialogBlock struct {
	Kind        DialogBlockKindEnum `json:"kind"`
	Text        string              `json:"text,omitempty"`
	Steps       []string            `json:"steps,omitempty"`
	Heading     string              `json:"heading,omitempty"`
	Rows        []DialogBlock       `json:"rows,omitempty"`
	Label       string              `json:"label,omitempty"`
	Value       string              `json:"value,omitempty"`
	Done        bool                `json:"done,omitempty"`
	Symbol      DialogSymbolEnum    `json:"symbol,omitempty"`
	ActionTitle string              `json:"actionTitle,omitempty"`
	ActionId    string              `json:"actionID,omitempty"`
	// ActionIsDestructive shows the button of the row in red, for an action that deletes something.
	ActionIsDestructive bool `json:"actionIsDestructive,omitempty"`
}

// DialogText is a paragraph in the normal text size.
func DialogText(paragraphText string) DialogBlock {
	return DialogBlock{
		Kind: TextDialogBlockKindEnum,
		Text: paragraphText,
	}
}

// DialogNote is a paragraph in a smaller, grey text.
func DialogNote(noteText string) DialogBlock {
	return DialogBlock{
		Kind: NoteDialogBlockKindEnum,
		Text: noteText,
	}
}

// DialogSteps shows each step after a number in a circle.
func DialogSteps(stepTexts ...string) DialogBlock {
	return DialogBlock{
		Kind:  StepsDialogBlockKindEnum,
		Steps: stepTexts,
	}
}

// DialogSection shows the rows in a rounded card. An empty heading shows no heading.
func DialogSection(sectionHeading string, sectionRows ...DialogBlock) DialogBlock {
	return DialogBlock{
		Kind:    SectionDialogBlockKindEnum,
		Heading: sectionHeading,
		Rows:    sectionRows,
	}
}

// DialogStatusRow shows a green checkmark when done, or an empty circle. statusNote shows on the right.
func DialogStatusRow(statusLabel string, done bool, statusNote string) DialogBlock {
	return DialogBlock{
		Kind:  StatusDialogBlockKindEnum,
		Label: statusLabel,
		Done:  done,
		Value: statusNote,
	}
}

// DialogActionRow is a status row with a button on the right. The button closes the dialog, and ChooseAction returns actionId.
func DialogActionRow(statusLabel string, done bool, actionTitle string, actionId string) DialogBlock {
	return DialogBlock{
		Kind:        StatusDialogBlockKindEnum,
		Label:       statusLabel,
		Done:        done,
		ActionTitle: actionTitle,
		ActionId:    actionId,
	}
}

// DialogItemRow shows a label on the left and itemValue on the right, with the icon of itemSymbol before the label.
func DialogItemRow(itemSymbol DialogSymbolEnum, itemLabel string, itemValue string) DialogBlock {
	return DialogBlock{
		Kind:   ItemDialogBlockKindEnum,
		Symbol: itemSymbol,
		Label:  itemLabel,
		Value:  itemValue,
	}
}

// DialogItemActionRow is an item row with a button on the right. The button closes the dialog, and ChooseAction returns actionId.
func DialogItemActionRow(itemSymbol DialogSymbolEnum, itemLabel string, actionTitle string, actionId string) DialogBlock {
	return DialogBlock{
		Kind:        ItemDialogBlockKindEnum,
		Symbol:      itemSymbol,
		Label:       itemLabel,
		ActionTitle: actionTitle,
		ActionId:    actionId,
	}
}

// DialogCopyRow shows clipboardValue on one line, with a button that copies it to the clipboard.
func DialogCopyRow(copyLabel string, clipboardValue string) DialogBlock {
	return DialogBlock{
		Kind:  CopyDialogBlockKindEnum,
		Label: copyLabel,
		Value: clipboardValue,
	}
}

type DialogTextField struct {
	InitialText string
	Placeholder string
}

// DialogNumberRange is the range of a slider. The slider moves in steps of Step, and the number field takes any whole number.
type DialogNumberRange struct {
	Minimum       int
	Maximum       int
	Step          int
	InitialNumber int
	// MarkedNumbers get a label under the slider.
	MarkedNumbers []int
}

type DialogClientInterface interface {
	ChooseFolder(ctx context.Context, dialog Dialog) (string, error)
	ChooseFileToOpen(ctx context.Context, dialog Dialog) (string, error)
	ChooseFileToSave(ctx context.Context, dialog Dialog, suggestedFileName string) (string, error)
	AskForText(ctx context.Context, dialog Dialog, textField DialogTextField) (string, error)
	AskForSecretText(ctx context.Context, dialog Dialog, textField DialogTextField) (string, error)
	AskForNumber(ctx context.Context, dialog Dialog, numberRange DialogNumberRange) (int, error)
	AskForConfirmation(ctx context.Context, dialog Dialog) error
	ChooseAction(ctx context.Context, dialog Dialog, showsCancelButton bool) (string, error)
	ShowMessage(ctx context.Context, dialog Dialog) error
	OpenURL(ctx context.Context, pageURL string) error
	CopyToClipboard(ctx context.Context, clipboardText string) error
}

// DialogClient shows the dialogs of Fidi in its own native window. Each system draws the window in its own file.
// Call it only from a goroutine that is not on the main thread.
type DialogClient struct{}

func NewDialogClient() *DialogClient {
	return &DialogClient{}
}

// ChooseFolder returns the path of the chosen folder, with a trailing slash.
// The panel shows the title and the text blocks of the dialog as its message.
func (dialogClient *DialogClient) ChooseFolder(ctx context.Context, dialog Dialog) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	chosenFolderPath, folderChosen, err := choosePathInPanel(folderFilePanelKind, filePanelMessageOfDialog(dialog), confirmButtonTitleOfDialog(dialog), "")
	if err != nil {
		return "", err
	}

	if !folderChosen {
		return "", ErrDialogCanceled
	}

	return strings.TrimSuffix(chosenFolderPath, "/") + "/", nil
}

// ChooseFileToOpen returns the path of a file that exists.
// The panel shows the title and the text blocks of the dialog as its message.
func (dialogClient *DialogClient) ChooseFileToOpen(ctx context.Context, dialog Dialog) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	chosenFilePath, fileChosen, err := choosePathInPanel(openFileFilePanelKind, filePanelMessageOfDialog(dialog), confirmButtonTitleOfDialog(dialog), "")
	if err != nil {
		return "", err
	}

	if !fileChosen {
		return "", ErrDialogCanceled
	}

	return chosenFilePath, nil
}

// ChooseFileToSave returns the path of a new file, or of a file that the person agreed to replace. The name field starts with suggestedFileName.
// The panel shows the title and the text blocks of the dialog as its message.
func (dialogClient *DialogClient) ChooseFileToSave(ctx context.Context, dialog Dialog, suggestedFileName string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	chosenFilePath, fileChosen, err := choosePathInPanel(saveFileFilePanelKind, filePanelMessageOfDialog(dialog), confirmButtonTitleOfDialog(dialog), suggestedFileName)
	if err != nil {
		return "", err
	}

	if !fileChosen {
		return "", ErrDialogCanceled
	}

	return chosenFilePath, nil
}

// AskForText returns the trimmed text of the field.
func (dialogClient *DialogClient) AskForText(ctx context.Context, dialog Dialog, textField DialogTextField) (string, error) {
	dialogResult, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind:        textDialogInputKindEnum,
		InitialText: textField.InitialText,
		Placeholder: textField.Placeholder,
	}, true)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(dialogResult.EnteredText), nil
}

// AskForSecretText shows dots instead of the typed text, for a token or a password.
func (dialogClient *DialogClient) AskForSecretText(ctx context.Context, dialog Dialog, textField DialogTextField) (string, error) {
	dialogResult, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind:        secretDialogInputKindEnum,
		InitialText: textField.InitialText,
		Placeholder: textField.Placeholder,
	}, true)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(dialogResult.EnteredText), nil
}

// AskForNumber returns the number of the field, also outside the range.
// An empty field gives 0.
func (dialogClient *DialogClient) AskForNumber(ctx context.Context, dialog Dialog, numberRange DialogNumberRange) (int, error) {
	dialogResult, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind:          numberDialogInputKindEnum,
		NumberMinimum: numberRange.Minimum,
		NumberMaximum: numberRange.Maximum,
		NumberStep:    numberRange.Step,
		NumberInitial: numberRange.InitialNumber,
		MarkedNumbers: numberRange.MarkedNumbers,
	}, true)
	if err != nil {
		return 0, err
	}

	numberDigits := strings.Map(keepDigit, dialogResult.EnteredText)
	if numberDigits == "" {
		return 0, nil
	}

	typedNumber, err := strconv.Atoi(numberDigits)
	if err != nil {
		return 0, fmt.Errorf("read the typed number %q: %w", numberDigits, err)
	}

	return typedNumber, nil
}

// AskForConfirmation returns ErrDialogCanceled when the user does not confirm.
func (dialogClient *DialogClient) AskForConfirmation(ctx context.Context, dialog Dialog) error {
	_, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind: noneDialogInputKindEnum,
	}, true)

	return err
}

// ChooseAction shows the dialog, and returns the action ID of the row button that the person clicked.
// The confirm button gives an empty action ID. The cancel button gives ErrDialogCanceled.
func (dialogClient *DialogClient) ChooseAction(ctx context.Context, dialog Dialog, showsCancelButton bool) (string, error) {
	dialogResult, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind: noneDialogInputKindEnum,
	}, showsCancelButton)
	if err != nil {
		return "", err
	}

	return dialogResult.ActionId, nil
}

// ShowMessage shows the dialog with only its confirm button.
func (dialogClient *DialogClient) ShowMessage(ctx context.Context, dialog Dialog) error {
	_, err := runDialog(ctx, dialog, dialogInputSpec{
		Kind: noneDialogInputKindEnum,
	}, false)

	return err
}

// OpenURL opens pageURL in the default browser.
func (dialogClient *DialogClient) OpenURL(ctx context.Context, pageURL string) error {
	openCommandOutput, err := exec.CommandContext(ctx, openURLProgram, pageURL).CombinedOutput()
	if err != nil {
		return fmt.Errorf("open %s: %w: %s", pageURL, err, strings.TrimSpace(string(openCommandOutput)))
	}

	return nil
}

func (dialogClient *DialogClient) CopyToClipboard(ctx context.Context, clipboardText string) error {
	copyCommand, err := clipboardCopyCommand(ctx)
	if err != nil {
		return err
	}

	copyCommand.Stdin = strings.NewReader(clipboardText)

	if err := copyCommand.Run(); err != nil {
		return fmt.Errorf("%s: %w", copyCommand.Path, err)
	}

	return nil
}

// dialogInputSpec is the input under the blocks of one dialog.
type dialogInputSpec struct {
	Kind          dialogInputKindEnum `json:"kind"`
	InitialText   string              `json:"initialText,omitempty"`
	Placeholder   string              `json:"placeholder,omitempty"`
	NumberMinimum int                 `json:"numberMinimum,omitempty"`
	NumberMaximum int                 `json:"numberMaximum,omitempty"`
	NumberStep    int                 `json:"numberStep,omitempty"`
	NumberInitial int                 `json:"numberInitial,omitempty"`
	MarkedNumbers []int               `json:"markedNumbers,omitempty"`
}

// dialogSpec is the JSON that the native code reads to build the dialog.
type dialogSpec struct {
	Title                string          `json:"title"`
	Tone                 DialogToneEnum  `json:"tone"`
	Blocks               []DialogBlock   `json:"blocks"`
	ConfirmButtonTitle   string          `json:"confirmButtonTitle"`
	ConfirmIsDestructive bool            `json:"confirmIsDestructive"`
	ShowsCancelButton    bool            `json:"showsCancelButton"`
	Input                dialogInputSpec `json:"input"`
}

// dialogResultSpec is the JSON that the native code returns when the dialog closes.
type dialogResultSpec struct {
	Confirmed   bool   `json:"confirmed"`
	ActionId    string `json:"actionID"`
	EnteredText string `json:"enteredText"`
}

// runDialog shows one dialog and returns its result. A canceled dialog returns ErrDialogCanceled.
// A context that ends while the dialog is open does not close the dialog.
func runDialog(ctx context.Context, dialog Dialog, dialogInput dialogInputSpec, showsCancelButton bool) (dialogResultSpec, error) {
	if err := ctx.Err(); err != nil {
		return dialogResultSpec{}, err
	}

	dialogSpecJSON, err := json.Marshal(dialogSpec{
		Title:                dialog.Title,
		Tone:                 dialog.Tone,
		Blocks:               dialog.Blocks,
		ConfirmButtonTitle:   confirmButtonTitleOfDialog(dialog),
		ConfirmIsDestructive: dialog.ConfirmIsDestructive,
		ShowsCancelButton:    showsCancelButton,
		Input:                dialogInput,
	})
	if err != nil {
		return dialogResultSpec{}, fmt.Errorf("encode the dialog: %w", err)
	}

	dialogResultJSON, err := showDialogWindow(string(dialogSpecJSON))
	if err != nil {
		return dialogResultSpec{}, err
	}

	var dialogResult dialogResultSpec

	if err := json.Unmarshal([]byte(dialogResultJSON), &dialogResult); err != nil {
		return dialogResultSpec{}, fmt.Errorf("decode the dialog result: %w", err)
	}

	if !dialogResult.Confirmed {
		return dialogResultSpec{}, ErrDialogCanceled
	}

	return dialogResult, nil
}

// filePanelMessageOfDialog joins the title and the text blocks of dialog, one on each line.
func filePanelMessageOfDialog(dialog Dialog) string {
	panelMessageParts := []string{dialog.Title}

	for _, dialogBlock := range dialog.Blocks {
		if dialogBlock.Text != "" {
			panelMessageParts = append(panelMessageParts, dialogBlock.Text)
		}
	}

	return strings.Join(panelMessageParts, "\n")
}

func confirmButtonTitleOfDialog(dialog Dialog) string {
	if dialog.ConfirmButtonTitle == "" {
		return defaultDialogConfirmButtonTitle
	}

	return dialog.ConfirmButtonTitle
}

// keepDigit is a mapping for strings.Map that drops every rune that is not a digit.
func keepDigit(textRune rune) rune {
	if textRune >= '0' && textRune <= '9' {
		return textRune
	}

	return -1
}
