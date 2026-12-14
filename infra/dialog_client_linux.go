package infra

/*
#cgo pkg-config: gtk4 libadwaita-1 json-glib-1.0
#include <adwaita.h>
#include <json-glib/json-glib.h>
#include <stdlib.h>
#include <string.h>

static const int dialogContentWidth = 440;

// GtkDialogRequest carries one dialog from the calling thread to the GTK thread, and its result back.
typedef struct {
	const char *dialogSpecJSON;
	int panelKind;
	const char *panelTitle;
	const char *chooseButtonTitle;
	const char *suggestedFileName;
	char *resultText;
	gboolean done;
	GMutex mutex;
	GCond cond;
} GtkDialogRequest;

// GtkDialogState is the state of one open dialog window.
typedef struct {
	GtkDialogRequest *request;
	GtkWidget *window;
	GtkWidget *inputEditable;
	GtkWidget *numberScale;
	long numberMinimum;
	long numberMaximum;
	long numberStep;
	gboolean updatingNumber;
	gboolean confirmed;
	char *chosenActionID;
	gboolean finished;
} GtkDialogState;

// 0 while GTK starts, 1 when it runs, -1 when no display is available.
static int gtkStartState = 0;
static GMutex gtkStartMutex;
static GCond gtkStartCond;
static GBytes *dialogAppIconBytes = NULL;

static const char *dialogStyleCSS =
	".fidi-step-number { background-color: @accent_bg_color; color: @accent_fg_color; border-radius: 999px;"
	"  min-width: 22px; min-height: 22px; font-weight: 700; font-size: 11px; }"
	".fidi-status-done { background-color: @success_bg_color; color: @success_fg_color; border-radius: 999px; }"
	".fidi-status-todo { border: 1.5px solid alpha(currentColor, 0.3); border-radius: 999px; }"
	".fidi-copied { color: @success_color; }"
	"button.fidi-destructive { background-color: @destructive_bg_color; color: @destructive_fg_color; }"
	".fidi-dialog-buttons button { min-width: 84px; }";

static void setDialogAppIcon(const void *iconBytes, int iconByteCount) {
	dialogAppIconBytes = g_bytes_new(iconBytes, iconByteCount);
}

// runGtkMainLoop starts GTK on the calling thread, and runs its main loop there until the process ends.
static void runGtkMainLoop(void) {
	g_set_prgname("fidi");
	gboolean gtkStarted = gtk_init_check();

	if (gtkStarted) {
		adw_init();

		GtkCssProvider *styleProvider = gtk_css_provider_new();
		gtk_css_provider_load_from_string(styleProvider, dialogStyleCSS);
		gtk_style_context_add_provider_for_display(gdk_display_get_default(), GTK_STYLE_PROVIDER(styleProvider), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
	}

	g_mutex_lock(&gtkStartMutex);
	gtkStartState = gtkStarted ? 1 : -1;
	g_cond_broadcast(&gtkStartCond);
	g_mutex_unlock(&gtkStartMutex);

	if (!gtkStarted) {
		return;
	}

	g_main_loop_run(g_main_loop_new(NULL, FALSE));
}

static int waitForGtk(void) {
	g_mutex_lock(&gtkStartMutex);
	while (gtkStartState == 0) {
		g_cond_wait(&gtkStartCond, &gtkStartMutex);
	}
	int startState = gtkStartState;
	g_mutex_unlock(&gtkStartMutex);

	return startState;
}

static void finishDialogRequest(GtkDialogRequest *dialogRequest, char *resultText) {
	g_mutex_lock(&dialogRequest->mutex);
	dialogRequest->resultText = resultText;
	dialogRequest->done = TRUE;
	g_cond_signal(&dialogRequest->cond);
	g_mutex_unlock(&dialogRequest->mutex);
}

// sendToGtkThread runs showOnGtkThread on the GTK thread, and waits until it finishes the request.
static char *sendToGtkThread(GtkDialogRequest *dialogRequest, GSourceFunc showOnGtkThread) {
	g_mutex_init(&dialogRequest->mutex);
	g_cond_init(&dialogRequest->cond);

	g_main_context_invoke(NULL, showOnGtkThread, dialogRequest);

	g_mutex_lock(&dialogRequest->mutex);
	while (!dialogRequest->done) {
		g_cond_wait(&dialogRequest->cond, &dialogRequest->mutex);
	}
	g_mutex_unlock(&dialogRequest->mutex);

	g_mutex_clear(&dialogRequest->mutex);
	g_cond_clear(&dialogRequest->cond);

	return dialogRequest->resultText;
}

static const char *jsonText(JsonObject *jsonObject, const char *memberName) {
	return json_object_get_string_member_with_default(jsonObject, memberName, "");
}

static JsonArray *jsonArray(JsonObject *jsonObject, const char *memberName) {
	if (!json_object_has_member(jsonObject, memberName)) {
		return NULL;
	}

	return json_object_get_array_member(jsonObject, memberName);
}

static char *formatDialogNumber(long dialogNumber) {
	char numberDigits[32];
	snprintf(numberDigits, sizeof numberDigits, "%ld", dialogNumber);

	GString *formattedNumber = g_string_new(NULL);
	int digitCount = strlen(numberDigits);

	for (int digitIndex = 0; digitIndex < digitCount; digitIndex++) {
		if (digitIndex > 0 && (digitCount - digitIndex) % 3 == 0) {
			g_string_append_c(formattedNumber, ',');
		}

		g_string_append_c(formattedNumber, numberDigits[digitIndex]);
	}

	return g_string_free(formattedNumber, FALSE);
}

// "50k" for 50000, "1M" for 1000000.
static char *shortDialogNumber(long dialogNumber) {
	if (dialogNumber >= 1000000 && dialogNumber % 1000000 == 0) {
		return g_strdup_printf("%ldM", dialogNumber / 1000000);
	}

	if (dialogNumber >= 1000 && dialogNumber % 1000 == 0) {
		return g_strdup_printf("%ldk", dialogNumber / 1000);
	}

	return formatDialogNumber(dialogNumber);
}

static long numberOfDialogText(const char *typedText) {
	long typedNumber = 0;

	for (const char *textCharacter = typedText; *textCharacter != '\0'; textCharacter++) {
		if (*textCharacter >= '0' && *textCharacter <= '9') {
			typedNumber = typedNumber * 10 + (*textCharacter - '0');
		}
	}

	return typedNumber;
}

// The Adwaita icon of each neutral symbol name that Go sends.
static const char *adwaitaIconNameOfDialogSymbol(const char *dialogSymbol) {
	if (strcmp(dialogSymbol, "person") == 0) return "avatar-default-symbolic";
	if (strcmp(dialogSymbol, "people") == 0) return "system-users-symbolic";
	if (strcmp(dialogSymbol, "app") == 0) return "application-x-executable-symbolic";
	if (strcmp(dialogSymbol, "folder") == 0) return "folder-symbolic";
	if (strcmp(dialogSymbol, "project") == 0) return "view-list-bullet-symbolic";
	if (strcmp(dialogSymbol, "code") == 0) return "utilities-terminal-symbolic";

	return "radio-symbolic";
}

static GtkWidget *makeWrappingDialogLabel(const char *labelText, const char *cssClassName) {
	GtkWidget *dialogLabel = gtk_label_new(labelText);
	gtk_label_set_wrap(GTK_LABEL(dialogLabel), TRUE);
	gtk_label_set_wrap_mode(GTK_LABEL(dialogLabel), PANGO_WRAP_WORD_CHAR);
	gtk_label_set_xalign(GTK_LABEL(dialogLabel), 0);
	gtk_widget_set_halign(dialogLabel, GTK_ALIGN_FILL);

	if (cssClassName != NULL) {
		gtk_widget_add_css_class(dialogLabel, cssClassName);
	}

	return dialogLabel;
}

// makeStatusCircle shows a green circle with a checkmark when done, or an empty circle.
static GtkWidget *makeStatusCircle(gboolean done, int circleSize) {
	GtkWidget *statusCircle = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 0);
	gtk_widget_set_size_request(statusCircle, circleSize, circleSize);
	gtk_widget_set_valign(statusCircle, GTK_ALIGN_CENTER);
	gtk_widget_set_halign(statusCircle, GTK_ALIGN_CENTER);
	gtk_widget_set_hexpand(statusCircle, FALSE);

	if (!done) {
		gtk_widget_add_css_class(statusCircle, "fidi-status-todo");
		return statusCircle;
	}

	gtk_widget_add_css_class(statusCircle, "fidi-status-done");

	GtkWidget *checkmarkImage = gtk_image_new_from_icon_name("object-select-symbolic");
	gtk_image_set_pixel_size(GTK_IMAGE(checkmarkImage), circleSize * 6 / 10);
	gtk_widget_set_hexpand(checkmarkImage, TRUE);
	gtk_widget_set_halign(checkmarkImage, GTK_ALIGN_CENTER);
	gtk_widget_set_hexpand(statusCircle, FALSE);
	gtk_widget_set_valign(checkmarkImage, GTK_ALIGN_CENTER);
	gtk_box_append(GTK_BOX(statusCircle), checkmarkImage);

	return statusCircle;
}

static GtkWidget *makeDialogHeader(void) {
	GtkWidget *headerBox = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
	GtkWidget *appIconImage = NULL;

	if (dialogAppIconBytes != NULL) {
		GdkTexture *appIconTexture = gdk_texture_new_from_bytes(dialogAppIconBytes, NULL);

		if (appIconTexture != NULL) {
			appIconImage = gtk_image_new_from_paintable(GDK_PAINTABLE(appIconTexture));
			g_object_unref(appIconTexture);
		}
	}

	if (appIconImage == NULL) {
		appIconImage = gtk_image_new_from_icon_name("application-x-executable");
	}

	gtk_image_set_pixel_size(GTK_IMAGE(appIconImage), 32);
	gtk_box_append(GTK_BOX(headerBox), appIconImage);

	GtkWidget *appNameLabel = gtk_label_new("Fidi");
	gtk_widget_add_css_class(appNameLabel, "heading");
	gtk_widget_add_css_class(appNameLabel, "dim-label");
	gtk_box_append(GTK_BOX(headerBox), appNameLabel);

	return headerBox;
}

// makeDialogTitle shows the title, with the symbol of the tone before it.
static GtkWidget *makeDialogTitle(const char *titleText, const char *toneName) {
	GtkWidget *titleBox = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 10);
	GtkWidget *toneWidget = NULL;

	if (strcmp(toneName, "success") == 0) {
		toneWidget = makeStatusCircle(TRUE, 26);
	} else if (strcmp(toneName, "warning") == 0 || strcmp(toneName, "error") == 0) {
		gboolean isWarning = strcmp(toneName, "warning") == 0;

		toneWidget = gtk_image_new_from_icon_name(isWarning ? "dialog-warning-symbolic" : "dialog-error-symbolic");
		gtk_image_set_pixel_size(GTK_IMAGE(toneWidget), 26);
		gtk_widget_add_css_class(toneWidget, isWarning ? "warning" : "error");
	}

	if (toneWidget != NULL) {
		gtk_widget_set_valign(toneWidget, GTK_ALIGN_START);
		gtk_box_append(GTK_BOX(titleBox), toneWidget);
	}

	GtkWidget *titleLabel = makeWrappingDialogLabel(titleText, "title-2");
	gtk_widget_set_hexpand(titleLabel, TRUE);
	gtk_box_append(GTK_BOX(titleBox), titleLabel);

	return titleBox;
}

// makeDialogSteps shows each step after a number in a circle of the accent color.
static GtkWidget *makeDialogSteps(JsonArray *stepTexts) {
	GtkWidget *stepsBox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);

	for (guint stepIndex = 0; stepTexts != NULL && stepIndex < json_array_get_length(stepTexts); stepIndex++) {
		char *stepNumberText = g_strdup_printf("%u", stepIndex + 1);
		GtkWidget *stepNumberLabel = gtk_label_new(stepNumberText);
		g_free(stepNumberText);

		gtk_widget_add_css_class(stepNumberLabel, "fidi-step-number");
		gtk_widget_set_valign(stepNumberLabel, GTK_ALIGN_START);

		GtkWidget *stepRow = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
		gtk_box_append(GTK_BOX(stepRow), stepNumberLabel);

		GtkWidget *stepTextLabel = makeWrappingDialogLabel(json_array_get_string_element(stepTexts, stepIndex), NULL);
		gtk_widget_set_hexpand(stepTextLabel, TRUE);
		gtk_widget_set_margin_top(stepTextLabel, 1);
		gtk_box_append(GTK_BOX(stepRow), stepTextLabel);

		gtk_box_append(GTK_BOX(stepsBox), stepRow);
	}

	return stepsBox;
}

static gboolean resetCopyButton(gpointer copyButtonPointer) {
	GtkWidget *copyButton = GTK_WIDGET(copyButtonPointer);

	gtk_button_set_icon_name(GTK_BUTTON(copyButton), "edit-copy-symbolic");
	gtk_widget_remove_css_class(copyButton, "fidi-copied");
	g_object_unref(copyButton);

	return G_SOURCE_REMOVE;
}

static void copyRowValue(GtkButton *copyButton, gpointer unused) {
	const char *clipboardValue = g_object_get_data(G_OBJECT(copyButton), "fidi-clipboard-value");
	gdk_clipboard_set_text(gtk_widget_get_clipboard(GTK_WIDGET(copyButton)), clipboardValue);

	gtk_button_set_icon_name(copyButton, "object-select-symbolic");
	gtk_widget_add_css_class(GTK_WIDGET(copyButton), "fidi-copied");
	g_timeout_add(1500, resetCopyButton, g_object_ref(copyButton));
}

static void finishDialog(GtkDialogState *dialogState) {
	if (dialogState->finished) {
		return;
	}

	dialogState->finished = TRUE;

	const char *enteredText = "";
	if (dialogState->inputEditable != NULL) {
		enteredText = gtk_editable_get_text(GTK_EDITABLE(dialogState->inputEditable));
	}

	JsonBuilder *resultBuilder = json_builder_new();
	json_builder_begin_object(resultBuilder);
	json_builder_set_member_name(resultBuilder, "confirmed");
	json_builder_add_boolean_value(resultBuilder, dialogState->confirmed);
	json_builder_set_member_name(resultBuilder, "actionID");
	json_builder_add_string_value(resultBuilder, dialogState->chosenActionID != NULL ? dialogState->chosenActionID : "");
	json_builder_set_member_name(resultBuilder, "enteredText");
	json_builder_add_string_value(resultBuilder, enteredText);
	json_builder_end_object(resultBuilder);

	JsonNode *resultNode = json_builder_get_root(resultBuilder);
	char *resultText = json_to_string(resultNode, FALSE);
	json_node_unref(resultNode);
	g_object_unref(resultBuilder);

	finishDialogRequest(dialogState->request, resultText);
}

static void closeDialog(GtkDialogState *dialogState, gboolean confirmed) {
	dialogState->confirmed = confirmed;
	finishDialog(dialogState);
	gtk_window_destroy(GTK_WINDOW(dialogState->window));
}

static void confirmDialog(GtkButton *confirmButton, gpointer dialogStatePointer) {
	closeDialog(dialogStatePointer, TRUE);
}

static void cancelDialog(GtkButton *cancelButton, gpointer dialogStatePointer) {
	closeDialog(dialogStatePointer, FALSE);
}

static void chooseRowAction(GtkButton *actionButton, gpointer dialogStatePointer) {
	GtkDialogState *dialogState = dialogStatePointer;

	dialogState->chosenActionID = g_strdup(g_object_get_data(G_OBJECT(actionButton), "fidi-action-id"));
	closeDialog(dialogState, TRUE);
}

// The close button and Esc close the window, which cancels the dialog.
static gboolean cancelDialogOnClose(GtkWindow *dialogWindow, gpointer dialogStatePointer) {
	GtkDialogState *dialogState = dialogStatePointer;

	dialogState->confirmed = FALSE;
	finishDialog(dialogState);

	return FALSE;
}

static void freeDialogState(GtkWidget *dialogWindow, gpointer dialogStatePointer) {
	GtkDialogState *dialogState = dialogStatePointer;

	g_free(dialogState->chosenActionID);
	g_free(dialogState);
}

static GtkWidget *makeDialogRow(JsonObject *rowBlock, GtkDialogState *dialogState) {
	const char *rowKind = jsonText(rowBlock, "kind");
	const char *rowValueText = jsonText(rowBlock, "value");
	const char *rowActionTitle = jsonText(rowBlock, "actionTitle");
	const char *rowSymbolName = jsonText(rowBlock, "symbol");

	GtkWidget *dialogRow = adw_action_row_new();
	adw_preferences_row_set_use_markup(ADW_PREFERENCES_ROW(dialogRow), FALSE);
	adw_preferences_row_set_title(ADW_PREFERENCES_ROW(dialogRow), jsonText(rowBlock, "label"));

	if (strcmp(rowKind, "status") == 0) {
		adw_action_row_add_prefix(ADW_ACTION_ROW(dialogRow), makeStatusCircle(json_object_get_boolean_member_with_default(rowBlock, "done", FALSE), 20));
	} else if (rowSymbolName[0] != '\0') {
		GtkWidget *symbolImage = gtk_image_new_from_icon_name(adwaitaIconNameOfDialogSymbol(rowSymbolName));
		gtk_widget_add_css_class(symbolImage, "dim-label");
		adw_action_row_add_prefix(ADW_ACTION_ROW(dialogRow), symbolImage);
	}

	if (rowValueText[0] != '\0') {
		GtkWidget *rowValueLabel = gtk_label_new(rowValueText);
		gtk_label_set_ellipsize(GTK_LABEL(rowValueLabel), PANGO_ELLIPSIZE_MIDDLE);
		gtk_label_set_max_width_chars(GTK_LABEL(rowValueLabel), 30);
		gtk_label_set_xalign(GTK_LABEL(rowValueLabel), 1);
		gtk_widget_set_tooltip_text(rowValueLabel, rowValueText);
		gtk_widget_add_css_class(rowValueLabel, "dim-label");
		adw_action_row_add_suffix(ADW_ACTION_ROW(dialogRow), rowValueLabel);
	}

	if (strcmp(rowKind, "copy") == 0) {
		GtkWidget *copyButton = gtk_button_new_from_icon_name("edit-copy-symbolic");
		gtk_widget_add_css_class(copyButton, "flat");
		gtk_widget_set_valign(copyButton, GTK_ALIGN_CENTER);
		gtk_widget_set_tooltip_text(copyButton, "Copy");
		g_object_set_data_full(G_OBJECT(copyButton), "fidi-clipboard-value", g_strdup(rowValueText), g_free);
		g_signal_connect(copyButton, "clicked", G_CALLBACK(copyRowValue), NULL);
		adw_action_row_add_suffix(ADW_ACTION_ROW(dialogRow), copyButton);
	}

	if (rowActionTitle[0] != '\0') {
		GtkWidget *actionButton = gtk_button_new_with_label(rowActionTitle);
		gtk_widget_set_valign(actionButton, GTK_ALIGN_CENTER);
		g_object_set_data_full(G_OBJECT(actionButton), "fidi-action-id", g_strdup(jsonText(rowBlock, "actionID")), g_free);
		if (json_object_get_boolean_member_with_default(rowBlock, "actionIsDestructive", FALSE)) {
			gtk_widget_add_css_class(actionButton, "fidi-destructive");
		}
		g_signal_connect(actionButton, "clicked", G_CALLBACK(chooseRowAction), dialogState);
		adw_action_row_add_suffix(ADW_ACTION_ROW(dialogRow), actionButton);
	}

	return dialogRow;
}

static GtkWidget *makeBoxedList(void) {
	GtkWidget *boxedList = gtk_list_box_new();
	gtk_list_box_set_selection_mode(GTK_LIST_BOX(boxedList), GTK_SELECTION_NONE);
	gtk_widget_add_css_class(boxedList, "boxed-list");

	return boxedList;
}

// makeDialogSection shows the rows in a rounded card, with a small heading above it.
static GtkWidget *makeDialogSection(JsonObject *sectionBlock, GtkDialogState *dialogState) {
	GtkWidget *sectionBox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
	const char *headingText = jsonText(sectionBlock, "heading");

	if (headingText[0] != '\0') {
		GtkWidget *headingLabel = gtk_label_new(headingText);
		gtk_label_set_xalign(GTK_LABEL(headingLabel), 0);
		gtk_widget_add_css_class(headingLabel, "heading");
		gtk_box_append(GTK_BOX(sectionBox), headingLabel);
	}

	GtkWidget *rowsList = makeBoxedList();
	JsonArray *rowBlocks = jsonArray(sectionBlock, "rows");

	for (guint rowIndex = 0; rowBlocks != NULL && rowIndex < json_array_get_length(rowBlocks); rowIndex++) {
		gtk_list_box_append(GTK_LIST_BOX(rowsList), makeDialogRow(json_array_get_object_element(rowBlocks, rowIndex), dialogState));
	}

	gtk_box_append(GTK_BOX(sectionBox), rowsList);

	return sectionBox;
}

static void moveNumberSlider(GtkRange *numberScale, gpointer dialogStatePointer) {
	GtkDialogState *dialogState = dialogStatePointer;

	if (dialogState->updatingNumber) {
		return;
	}

	long snappedNumber = (long)(gtk_range_get_value(numberScale) / dialogState->numberStep + 0.5) * dialogState->numberStep;
	snappedNumber = CLAMP(snappedNumber, dialogState->numberMinimum, dialogState->numberMaximum);

	char *formattedNumber = formatDialogNumber(snappedNumber);

	dialogState->updatingNumber = TRUE;
	gtk_range_set_value(numberScale, snappedNumber);
	gtk_editable_set_text(GTK_EDITABLE(dialogState->inputEditable), formattedNumber);
	dialogState->updatingNumber = FALSE;

	g_free(formattedNumber);
}

static void typeNumber(GtkEditable *numberEntry, gpointer dialogStatePointer) {
	GtkDialogState *dialogState = dialogStatePointer;

	if (dialogState->updatingNumber) {
		return;
	}

	long typedNumber = numberOfDialogText(gtk_editable_get_text(numberEntry));

	dialogState->updatingNumber = TRUE;
	gtk_range_set_value(GTK_RANGE(dialogState->numberScale), CLAMP(typedNumber, dialogState->numberMinimum, dialogState->numberMaximum));
	dialogState->updatingNumber = FALSE;
}

// makeDialogNumberInput puts a slider and a number field in one row, and the marked numbers under the slider.
static GtkWidget *makeDialogNumberInput(JsonObject *dialogInput, GtkDialogState *dialogState) {
	dialogState->numberMinimum = json_object_get_int_member_with_default(dialogInput, "numberMinimum", 0);
	dialogState->numberMaximum = json_object_get_int_member_with_default(dialogInput, "numberMaximum", 100);
	dialogState->numberStep = MAX(1, json_object_get_int_member_with_default(dialogInput, "numberStep", 1));
	long numberInitial = json_object_get_int_member_with_default(dialogInput, "numberInitial", dialogState->numberMinimum);

	GtkWidget *numberScale = gtk_scale_new_with_range(GTK_ORIENTATION_HORIZONTAL, dialogState->numberMinimum, dialogState->numberMaximum, dialogState->numberStep);
	gtk_scale_set_draw_value(GTK_SCALE(numberScale), FALSE);
	gtk_range_set_value(GTK_RANGE(numberScale), numberInitial);
	gtk_widget_set_hexpand(numberScale, TRUE);
	gtk_widget_set_valign(numberScale, GTK_ALIGN_START);

	JsonArray *markedNumbers = jsonArray(dialogInput, "markedNumbers");

	for (guint markIndex = 0; markedNumbers != NULL && markIndex < json_array_get_length(markedNumbers); markIndex++) {
		long markedNumber = json_array_get_int_element(markedNumbers, markIndex);
		char *markText = shortDialogNumber(markedNumber);
		gtk_scale_add_mark(GTK_SCALE(numberScale), markedNumber, GTK_POS_BOTTOM, markText);
		g_free(markText);
	}

	char *formattedNumber = formatDialogNumber(numberInitial);
	GtkWidget *numberEntry = gtk_entry_new();
	gtk_editable_set_text(GTK_EDITABLE(numberEntry), formattedNumber);
	g_free(formattedNumber);

	gtk_entry_set_alignment(GTK_ENTRY(numberEntry), 1);
	gtk_editable_set_width_chars(GTK_EDITABLE(numberEntry), 9);
	gtk_editable_set_max_width_chars(GTK_EDITABLE(numberEntry), 9);
	gtk_widget_set_hexpand(numberEntry, FALSE);
	gtk_entry_set_activates_default(GTK_ENTRY(numberEntry), TRUE);
	gtk_widget_set_valign(numberEntry, GTK_ALIGN_START);

	dialogState->numberScale = numberScale;
	dialogState->inputEditable = numberEntry;

	g_signal_connect(numberScale, "value-changed", G_CALLBACK(moveNumberSlider), dialogState);
	g_signal_connect(numberEntry, "changed", G_CALLBACK(typeNumber), dialogState);

	GtkWidget *numberInputBox = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 16);
	gtk_box_append(GTK_BOX(numberInputBox), numberScale);
	gtk_box_append(GTK_BOX(numberInputBox), numberEntry);

	return numberInputBox;
}

static GtkWidget *makeDialogTextInput(JsonObject *dialogInput, gboolean isSecret, GtkDialogState *dialogState) {
	GtkWidget *entryRow = isSecret ? adw_password_entry_row_new() : adw_entry_row_new();
	adw_preferences_row_set_use_markup(ADW_PREFERENCES_ROW(entryRow), FALSE);
	adw_preferences_row_set_title(ADW_PREFERENCES_ROW(entryRow), jsonText(dialogInput, "placeholder"));
	gtk_editable_set_text(GTK_EDITABLE(entryRow), jsonText(dialogInput, "initialText"));
	adw_entry_row_set_activates_default(ADW_ENTRY_ROW(entryRow), TRUE);

	dialogState->inputEditable = entryRow;

	GtkWidget *entryList = makeBoxedList();
	gtk_list_box_append(GTK_LIST_BOX(entryList), entryRow);

	return entryList;
}

static GtkWidget *makeDialogButtonRow(JsonObject *dialogSpec, GtkDialogState *dialogState) {
	GtkWidget *buttonRow = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
	gtk_widget_set_halign(buttonRow, GTK_ALIGN_END);
	gtk_widget_add_css_class(buttonRow, "fidi-dialog-buttons");

	if (json_object_get_boolean_member_with_default(dialogSpec, "showsCancelButton", FALSE)) {
		GtkWidget *cancelButton = gtk_button_new_with_label("Cancel");
		g_signal_connect(cancelButton, "clicked", G_CALLBACK(cancelDialog), dialogState);
		gtk_box_append(GTK_BOX(buttonRow), cancelButton);
	}

	GtkWidget *confirmButton = gtk_button_new_with_label(jsonText(dialogSpec, "confirmButtonTitle"));
	gboolean confirmIsDestructive = json_object_get_boolean_member_with_default(dialogSpec, "confirmIsDestructive", FALSE);
	gtk_widget_add_css_class(confirmButton, confirmIsDestructive ? "fidi-destructive" : "suggested-action");
	g_signal_connect(confirmButton, "clicked", G_CALLBACK(confirmDialog), dialogState);
	gtk_box_append(GTK_BOX(buttonRow), confirmButton);

	gtk_window_set_default_widget(GTK_WINDOW(dialogState->window), confirmButton);

	return buttonRow;
}

// makeDialogBlock makes the widget of one block of the dialog. A row outside a section gets a section of its own.
static GtkWidget *makeDialogBlock(JsonObject *dialogBlock, GtkDialogState *dialogState) {
	const char *blockKind = jsonText(dialogBlock, "kind");

	if (strcmp(blockKind, "text") == 0) {
		return makeWrappingDialogLabel(jsonText(dialogBlock, "text"), NULL);
	}

	if (strcmp(blockKind, "note") == 0) {
		return makeWrappingDialogLabel(jsonText(dialogBlock, "text"), "dim-label");
	}

	if (strcmp(blockKind, "steps") == 0) {
		return makeDialogSteps(jsonArray(dialogBlock, "steps"));
	}

	if (strcmp(blockKind, "section") == 0) {
		return makeDialogSection(dialogBlock, dialogState);
	}

	GtkWidget *rowList = makeBoxedList();
	gtk_list_box_append(GTK_LIST_BOX(rowList), makeDialogRow(dialogBlock, dialogState));

	return rowList;
}

// showDialogOnGtkThread builds the window that the request describes, and shows it. The window finishes the request when it closes.
static gboolean showDialogOnGtkThread(gpointer dialogRequestPointer) {
	GtkDialogRequest *dialogRequest = dialogRequestPointer;

	JsonParser *specParser = json_parser_new();
	if (!json_parser_load_from_data(specParser, dialogRequest->dialogSpecJSON, -1, NULL)) {
		g_object_unref(specParser);
		finishDialogRequest(dialogRequest, g_strdup("{\"confirmed\":false}"));
		return G_SOURCE_REMOVE;
	}

	JsonObject *dialogSpec = json_node_get_object(json_parser_get_root(specParser));
	JsonObject *dialogInput = json_object_get_object_member(dialogSpec, "input");
	const char *inputKind = jsonText(dialogInput, "kind");

	GtkDialogState *dialogState = g_new0(GtkDialogState, 1);
	dialogState->request = dialogRequest;

	GtkWidget *dialogWindow = adw_window_new();
	dialogState->window = dialogWindow;
	gtk_window_set_title(GTK_WINDOW(dialogWindow), jsonText(dialogSpec, "title"));
	gtk_window_set_icon_name(GTK_WINDOW(dialogWindow), "fidi");
	gtk_window_set_resizable(GTK_WINDOW(dialogWindow), FALSE);
	gtk_window_set_default_size(GTK_WINDOW(dialogWindow), dialogContentWidth + 48, -1);

	GtkWidget *contentBox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 16);
	gtk_widget_set_margin_start(contentBox, 24);
	gtk_widget_set_margin_end(contentBox, 24);
	gtk_widget_set_margin_top(contentBox, 12);
	gtk_widget_set_margin_bottom(contentBox, 24);

	gtk_box_append(GTK_BOX(contentBox), makeDialogHeader());
	gtk_box_append(GTK_BOX(contentBox), makeDialogTitle(jsonText(dialogSpec, "title"), jsonText(dialogSpec, "tone")));

	JsonArray *dialogBlocks = jsonArray(dialogSpec, "blocks");

	for (guint blockIndex = 0; dialogBlocks != NULL && blockIndex < json_array_get_length(dialogBlocks); blockIndex++) {
		gtk_box_append(GTK_BOX(contentBox), makeDialogBlock(json_array_get_object_element(dialogBlocks, blockIndex), dialogState));
	}

	if (strcmp(inputKind, "text") == 0 || strcmp(inputKind, "secret") == 0) {
		gtk_box_append(GTK_BOX(contentBox), makeDialogTextInput(dialogInput, strcmp(inputKind, "secret") == 0, dialogState));
	} else if (strcmp(inputKind, "number") == 0) {
		gtk_box_append(GTK_BOX(contentBox), makeDialogNumberInput(dialogInput, dialogState));
	}

	GtkWidget *buttonRow = makeDialogButtonRow(dialogSpec, dialogState);
	gtk_widget_set_margin_top(buttonRow, 8);
	gtk_box_append(GTK_BOX(contentBox), buttonRow);

	g_object_unref(specParser);

	// The clamp keeps the wrapping labels at the dialog width, so a long text makes the window taller, not wider.
	GtkWidget *contentClamp = adw_clamp_new();
	adw_clamp_set_maximum_size(ADW_CLAMP(contentClamp), dialogContentWidth);
	adw_clamp_set_tightening_threshold(ADW_CLAMP(contentClamp), dialogContentWidth);
	adw_clamp_set_child(ADW_CLAMP(contentClamp), contentBox);

	GtkWidget *headerBar = adw_header_bar_new();
	adw_header_bar_set_show_title(ADW_HEADER_BAR(headerBar), FALSE);
	adw_header_bar_set_decoration_layout(ADW_HEADER_BAR(headerBar), ":close");

	GtkWidget *toolbarView = adw_toolbar_view_new();
	adw_toolbar_view_add_top_bar(ADW_TOOLBAR_VIEW(toolbarView), headerBar);
	adw_toolbar_view_set_content(ADW_TOOLBAR_VIEW(toolbarView), contentClamp);
	adw_toolbar_view_set_extend_content_to_top_edge(ADW_TOOLBAR_VIEW(toolbarView), TRUE);
	adw_window_set_content(ADW_WINDOW(dialogWindow), toolbarView);

	GtkEventController *escapeController = gtk_shortcut_controller_new();
	gtk_shortcut_controller_add_shortcut(
		GTK_SHORTCUT_CONTROLLER(escapeController),
		gtk_shortcut_new(gtk_keyval_trigger_new(GDK_KEY_Escape, 0), gtk_named_action_new("window.close"))
	);
	gtk_widget_add_controller(dialogWindow, escapeController);

	g_signal_connect(dialogWindow, "close-request", G_CALLBACK(cancelDialogOnClose), dialogState);
	g_signal_connect(dialogWindow, "destroy", G_CALLBACK(freeDialogState), dialogState);

	if (dialogState->numberScale != NULL) {
		gtk_window_set_focus(GTK_WINDOW(dialogWindow), dialogState->numberScale);
	} else if (dialogState->inputEditable != NULL) {
		gtk_window_set_focus(GTK_WINDOW(dialogWindow), dialogState->inputEditable);
	}

	gtk_window_present(GTK_WINDOW(dialogWindow));

	return G_SOURCE_REMOVE;
}

// The kinds of file panel. They match the filePanelKind constants of dialog_client.go.
static const int folderFilePanelKind = 0;
static const int openFileFilePanelKind = 1;
static const int saveFileFilePanelKind = 2;

static void finishPathChoice(GObject *fileDialog, GAsyncResult *fileDialogResult, gpointer dialogRequestPointer) {
	GtkDialogRequest *dialogRequest = dialogRequestPointer;
	GFile *chosenFile;

	if (dialogRequest->panelKind == saveFileFilePanelKind) {
		chosenFile = gtk_file_dialog_save_finish(GTK_FILE_DIALOG(fileDialog), fileDialogResult, NULL);
	} else if (dialogRequest->panelKind == openFileFilePanelKind) {
		chosenFile = gtk_file_dialog_open_finish(GTK_FILE_DIALOG(fileDialog), fileDialogResult, NULL);
	} else {
		chosenFile = gtk_file_dialog_select_folder_finish(GTK_FILE_DIALOG(fileDialog), fileDialogResult, NULL);
	}

	char *chosenPath = NULL;

	if (chosenFile != NULL) {
		chosenPath = g_file_get_path(chosenFile);
		g_object_unref(chosenFile);
	}

	g_object_unref(fileDialog);
	finishDialogRequest(dialogRequest, chosenPath);
}

static gboolean choosePathOnGtkThread(gpointer dialogRequestPointer) {
	GtkDialogRequest *dialogRequest = dialogRequestPointer;

	GtkFileDialog *fileDialog = gtk_file_dialog_new();
	gtk_file_dialog_set_title(fileDialog, dialogRequest->panelTitle);
	gtk_file_dialog_set_accept_label(fileDialog, dialogRequest->chooseButtonTitle);

	if (dialogRequest->panelKind == saveFileFilePanelKind) {
		gtk_file_dialog_set_initial_name(fileDialog, dialogRequest->suggestedFileName);
		gtk_file_dialog_save(fileDialog, NULL, NULL, finishPathChoice, dialogRequest);
	} else if (dialogRequest->panelKind == openFileFilePanelKind) {
		gtk_file_dialog_open(fileDialog, NULL, NULL, finishPathChoice, dialogRequest);
	} else {
		gtk_file_dialog_select_folder(fileDialog, NULL, NULL, finishPathChoice, dialogRequest);
	}

	return G_SOURCE_REMOVE;
}

static char *runGtkDialog(const char *dialogSpecJSON) {
	GtkDialogRequest dialogRequest = {0};
	dialogRequest.dialogSpecJSON = dialogSpecJSON;

	return sendToGtkThread(&dialogRequest, showDialogOnGtkThread);
}

// chooseGtkPath returns the path of the chosen item, or NULL when the person cancels.
static char *chooseGtkPath(int panelKind, const char *panelTitle, const char *chooseButtonTitle, const char *suggestedFileName) {
	GtkDialogRequest dialogRequest = {0};
	dialogRequest.panelKind = panelKind;
	dialogRequest.panelTitle = panelTitle;
	dialogRequest.chooseButtonTitle = chooseButtonTitle;
	dialogRequest.suggestedFileName = suggestedFileName;

	return sendToGtkThread(&dialogRequest, choosePathOnGtkThread);
}
*/
import "C"

import (
	"context"
	_ "embed"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"unsafe"
)

const openURLProgram = "xdg-open"

// The Linux dialogs show this icon in their header, because Linux has no app bundle to take the icon from.
//
//go:embed icons/fidi_app_icon.png
var fidiAppIcon []byte

var (
	startGtkOnce  sync.Once
	gtkStartError error
)

// startGtk starts the GTK thread once, and returns an error when the desktop has no display.
func startGtk() error {
	startGtkOnce.Do(func() {
		C.setDialogAppIcon(unsafe.Pointer(&fidiAppIcon[0]), C.int(len(fidiAppIcon)))

		go func() {
			// GTK must run all its calls on the thread that started it.
			runtime.LockOSThread()
			C.runGtkMainLoop()
		}()

		if C.waitForGtk() < 0 {
			gtkStartError = errors.New("the dialogs need a graphical desktop, and none was found")
		}
	})

	return gtkStartError
}

// showDialogWindow shows the dialog that dialogSpecJSON describes in a GTK window, and returns the result as JSON.
func showDialogWindow(dialogSpecJSON string) (string, error) {
	if err := startGtk(); err != nil {
		return "", err
	}

	dialogSpecCString := C.CString(dialogSpecJSON)
	defer C.free(unsafe.Pointer(dialogSpecCString))

	dialogResultCString := C.runGtkDialog(dialogSpecCString)
	defer C.g_free(C.gpointer(dialogResultCString))

	return C.GoString(dialogResultCString), nil
}

// choosePathInPanel shows the GTK file dialog of panelKind. It returns false when the person cancels.
func choosePathInPanel(panelKind filePanelKind, panelMessage string, chooseButtonTitle string, suggestedFileName string) (string, bool, error) {
	if err := startGtk(); err != nil {
		return "", false, err
	}

	panelTitle, _, _ := strings.Cut(panelMessage, "\n")

	panelTitleCString := C.CString(panelTitle)
	defer C.free(unsafe.Pointer(panelTitleCString))

	chooseButtonTitleCString := C.CString(chooseButtonTitle)
	defer C.free(unsafe.Pointer(chooseButtonTitleCString))

	suggestedFileNameCString := C.CString(suggestedFileName)
	defer C.free(unsafe.Pointer(suggestedFileNameCString))

	chosenPath := C.chooseGtkPath(C.int(panelKind), panelTitleCString, chooseButtonTitleCString, suggestedFileNameCString)
	if chosenPath == nil {
		return "", false, nil
	}
	defer C.g_free(C.gpointer(chosenPath))

	return C.GoString(chosenPath), true, nil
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
