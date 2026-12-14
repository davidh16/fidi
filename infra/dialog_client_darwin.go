package infra

/*
#cgo CFLAGS: -x objective-c -fmodules -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Foundation
#import <AppKit/AppKit.h>
#include <stdlib.h>

static const CGFloat dialogContentWidth = 420;
static const CGFloat dialogNumberFieldWidth = 100;
static const CGFloat dialogSliderKnobInset = 10;
static const CGFloat dialogRowInset = 12;

// FidiCopyButton copies clipboardValue to the clipboard when the person clicks it.
@interface FidiCopyButton : NSButton
@property (nonatomic, copy) NSString *clipboardValue;
@end

@implementation FidiCopyButton
@end

// FidiDialogController answers the buttons of a dialog, and keeps its slider and number field equal.
@interface FidiDialogController : NSObject <NSTextFieldDelegate>
@property (nonatomic) BOOL confirmed;
@property (nonatomic, copy) NSString *chosenActionID;
@property (nonatomic, strong) NSSlider *numberSlider;
@property (nonatomic, strong) NSTextField *numberField;
@property (nonatomic) long numberMinimum;
@property (nonatomic) long numberMaximum;
@property (nonatomic) long numberStep;
@end

static NSImage *dialogSymbolImage(NSString *symbolName, CGFloat pointSize, NSFontWeight symbolWeight) {
	NSImage *symbolImage = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil];

	return [symbolImage imageWithSymbolConfiguration:[NSImageSymbolConfiguration configurationWithPointSize:pointSize weight:symbolWeight]];
}

// The SF Symbol of each neutral symbol name that Go sends.
static NSString *sfSymbolNameOfDialogSymbol(NSString *dialogSymbol) {
	NSDictionary<NSString *, NSString *> *sfSymbolNamesByDialogSymbol = @{
		@"person": @"person.fill",
		@"people": @"person.2.fill",
		@"app": @"app.badge",
		@"folder": @"folder.fill",
		@"project": @"list.bullet.rectangle",
		@"code": @"chevron.left.forwardslash.chevron.right",
	};

	return sfSymbolNamesByDialogSymbol[dialogSymbol] ?: @"circle";
}

static NSImageView *makeDialogSymbolView(NSString *symbolName, CGFloat pointSize, NSColor *symbolColor) {
	NSImageView *symbolView = [NSImageView imageViewWithImage:dialogSymbolImage(symbolName, pointSize, NSFontWeightMedium)];
	symbolView.contentTintColor = symbolColor;
	[symbolView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];
	[symbolView setContentCompressionResistancePriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];

	return symbolView;
}

static NSString *formatDialogNumber(long dialogNumber) {
	NSNumberFormatter *numberFormatter = [[NSNumberFormatter alloc] init];
	numberFormatter.numberStyle = NSNumberFormatterDecimalStyle;
	numberFormatter.usesGroupingSeparator = YES;
	numberFormatter.groupingSeparator = @",";
	numberFormatter.groupingSize = 3;

	return [numberFormatter stringFromNumber:@(dialogNumber)];
}

// The digits of typedText, so "250,000" and "250 000" both give "250000".
static NSString *digitsOfDialogText(NSString *typedText) {
	NSCharacterSet *nonDigitCharacters = [[NSCharacterSet decimalDigitCharacterSet] invertedSet];

	return [[typedText componentsSeparatedByCharactersInSet:nonDigitCharacters] componentsJoinedByString:@""];
}

// "50k" for 50000, "1M" for 1000000.
static NSString *shortDialogNumber(long dialogNumber) {
	if (dialogNumber >= 1000000 && dialogNumber % 1000000 == 0) {
		return [NSString stringWithFormat:@"%ldM", dialogNumber / 1000000];
	}

	if (dialogNumber >= 1000 && dialogNumber % 1000 == 0) {
		return [NSString stringWithFormat:@"%ldk", dialogNumber / 1000];
	}

	return formatDialogNumber(dialogNumber);
}

@implementation FidiDialogController

- (void)confirmDialog:(id)sender {
	self.confirmed = YES;
	[NSApp stopModal];
}

- (void)cancelDialog:(id)sender {
	self.confirmed = NO;
	[NSApp stopModal];
}

- (void)chooseRowAction:(NSButton *)actionButton {
	self.chosenActionID = actionButton.identifier;
	self.confirmed = YES;
	[NSApp stopModal];
}

- (void)copyRowValue:(FidiCopyButton *)copyButton {
	[NSPasteboard.generalPasteboard clearContents];
	[NSPasteboard.generalPasteboard setString:copyButton.clipboardValue forType:NSPasteboardTypeString];

	copyButton.image = dialogSymbolImage(@"checkmark", 12, NSFontWeightSemibold);
	copyButton.contentTintColor = NSColor.systemGreenColor;

	// The dialog runs a modal loop, so the reset must run in the modal mode too.
	[self performSelector:@selector(resetCopyButton:)
		withObject:copyButton
		afterDelay:1.5
		inModes:@[NSModalPanelRunLoopMode, NSDefaultRunLoopMode]];
}

- (void)resetCopyButton:(FidiCopyButton *)copyButton {
	copyButton.image = dialogSymbolImage(@"doc.on.doc", 12, NSFontWeightRegular);
	copyButton.contentTintColor = NSColor.secondaryLabelColor;
}

- (void)moveNumberSlider:(NSSlider *)numberSlider {
	long snappedNumber = lround(numberSlider.doubleValue / self.numberStep) * self.numberStep;
	snappedNumber = MAX(self.numberMinimum, MIN(self.numberMaximum, snappedNumber));

	numberSlider.doubleValue = snappedNumber;
	self.numberField.stringValue = formatDialogNumber(snappedNumber);
}

- (void)controlTextDidChange:(NSNotification *)textChange {
	if (textChange.object != self.numberField) {
		return;
	}

	long typedNumber = digitsOfDialogText(self.numberField.stringValue).longLongValue;
	self.numberSlider.doubleValue = MAX(self.numberMinimum, MIN(self.numberMaximum, typedNumber));
}

@end

// addHiddenEditMenu gives the app the key equivalents Cmd+X, Cmd+C, Cmd+V, Cmd+A and Cmd+Z.
// A menu bar app has no main menu, and a text field gets these keys only from the Edit menu of the main menu.
static void addHiddenEditMenu(void) {
	if (NSApp.mainMenu != nil) {
		return;
	}

	NSMenu *editMenu = [[NSMenu alloc] initWithTitle:@"Edit"];
	[editMenu addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
	[editMenu addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
	[editMenu addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
	[editMenu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
	[editMenu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];

	NSMenuItem *editMenuItem = [[NSMenuItem alloc] initWithTitle:@"Edit" action:nil keyEquivalent:@""];
	editMenuItem.submenu = editMenu;

	NSMenu *mainMenu = [[NSMenu alloc] initWithTitle:@""];
	[mainMenu addItem:editMenuItem];
	NSApp.mainMenu = mainMenu;
}

// makeWrappingDialogLabel makes a label that wraps at labelWidth.
static NSTextField *makeWrappingDialogLabel(NSString *labelText, NSFont *labelFont, NSColor *labelColor, CGFloat labelWidth) {
	NSMutableParagraphStyle *paragraphStyle = [[NSMutableParagraphStyle alloc] init];
	paragraphStyle.lineSpacing = 2;

	NSTextField *dialogLabel = [NSTextField wrappingLabelWithString:@""];
	dialogLabel.attributedStringValue = [[NSAttributedString alloc] initWithString:labelText attributes:@{
		NSFontAttributeName: labelFont,
		NSForegroundColorAttributeName: labelColor,
		NSParagraphStyleAttributeName: paragraphStyle,
	}];
	dialogLabel.selectable = NO;
	dialogLabel.preferredMaxLayoutWidth = labelWidth;
	[dialogLabel.widthAnchor constraintEqualToConstant:labelWidth].active = YES;

	return dialogLabel;
}

static NSTextField *makeSingleLineDialogLabel(NSString *labelText, NSFont *labelFont, NSColor *labelColor) {
	NSTextField *dialogLabel = [NSTextField labelWithString:labelText];
	dialogLabel.font = labelFont;
	dialogLabel.textColor = labelColor;
	dialogLabel.lineBreakMode = NSLineBreakByTruncatingMiddle;

	return dialogLabel;
}

static NSView *makeDialogHeader(void) {
	NSImageView *appIconView = [NSImageView imageViewWithImage:NSApp.applicationIconImage];
	[appIconView.widthAnchor constraintEqualToConstant:30].active = YES;
	[appIconView.heightAnchor constraintEqualToConstant:30].active = YES;

	NSTextField *appNameLabel = makeSingleLineDialogLabel(@"Fidi", [NSFont systemFontOfSize:14 weight:NSFontWeightSemibold], NSColor.secondaryLabelColor);

	NSStackView *headerStack = [NSStackView stackViewWithViews:@[appIconView, appNameLabel]];
	headerStack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
	headerStack.spacing = 8;

	return headerStack;
}

// makeDialogTitle shows the title, with the symbol of the tone before it.
static NSView *makeDialogTitle(NSString *titleText, NSString *toneName) {
	NSString *toneSymbolName = nil;
	NSColor *toneColor = nil;

	if ([toneName isEqualToString:@"success"]) {
		toneSymbolName = @"checkmark.circle.fill";
		toneColor = NSColor.systemGreenColor;
	} else if ([toneName isEqualToString:@"warning"]) {
		toneSymbolName = @"exclamationmark.triangle.fill";
		toneColor = NSColor.systemOrangeColor;
	} else if ([toneName isEqualToString:@"error"]) {
		toneSymbolName = @"xmark.octagon.fill";
		toneColor = NSColor.systemRedColor;
	}

	NSFont *titleFont = [NSFont systemFontOfSize:18 weight:NSFontWeightBold];

	if (toneSymbolName == nil) {
		return makeWrappingDialogLabel(titleText, titleFont, NSColor.labelColor, dialogContentWidth);
	}

	NSImageView *toneSymbolView = makeDialogSymbolView(toneSymbolName, 18, toneColor);
	NSTextField *titleLabel = makeWrappingDialogLabel(titleText, titleFont, NSColor.labelColor, dialogContentWidth - 30);

	NSStackView *titleStack = [NSStackView stackViewWithViews:@[toneSymbolView, titleLabel]];
	titleStack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
	titleStack.alignment = NSLayoutAttributeFirstBaseline;
	titleStack.spacing = 8;

	return titleStack;
}

// makeDialogSteps shows each step after a number in a circle of the accent color.
static NSView *makeDialogSteps(NSArray<NSString *> *stepTexts) {
	NSStackView *stepsStack = [[NSStackView alloc] init];
	stepsStack.orientation = NSUserInterfaceLayoutOrientationVertical;
	stepsStack.alignment = NSLayoutAttributeLeading;
	stepsStack.spacing = 9;

	[stepTexts enumerateObjectsUsingBlock:^(NSString *stepText, NSUInteger stepIndex, BOOL *stop) {
		NSTextField *stepNumberLabel = makeSingleLineDialogLabel(
			[NSString stringWithFormat:@"%lu", (unsigned long)stepIndex + 1],
			[NSFont systemFontOfSize:11 weight:NSFontWeightBold],
			NSColor.whiteColor
		);
		stepNumberLabel.alignment = NSTextAlignmentCenter;
		stepNumberLabel.translatesAutoresizingMaskIntoConstraints = NO;

		NSView *stepNumberCircle = [[NSView alloc] init];
		stepNumberCircle.wantsLayer = YES;
		stepNumberCircle.layer.cornerRadius = 10;
		stepNumberCircle.layer.backgroundColor = NSColor.controlAccentColor.CGColor;
		stepNumberCircle.translatesAutoresizingMaskIntoConstraints = NO;
		[stepNumberCircle addSubview:stepNumberLabel];

		[NSLayoutConstraint activateConstraints:@[
			[stepNumberCircle.widthAnchor constraintEqualToConstant:20],
			[stepNumberCircle.heightAnchor constraintEqualToConstant:20],
			[stepNumberLabel.centerXAnchor constraintEqualToAnchor:stepNumberCircle.centerXAnchor],
			[stepNumberLabel.centerYAnchor constraintEqualToAnchor:stepNumberCircle.centerYAnchor],
		]];

		NSTextField *stepTextLabel = makeWrappingDialogLabel(stepText, [NSFont systemFontOfSize:13], NSColor.labelColor, dialogContentWidth - 30);

		// The circle is a little taller than the first line of text, so the text moves down to its middle.
		NSStackView *stepTextHolder = [NSStackView stackViewWithViews:@[stepTextLabel]];
		stepTextHolder.edgeInsets = NSEdgeInsetsMake(2, 0, 0, 0);

		NSStackView *stepRow = [NSStackView stackViewWithViews:@[stepNumberCircle, stepTextHolder]];
		stepRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
		stepRow.alignment = NSLayoutAttributeTop;
		stepRow.spacing = 10;

		[stepsStack addArrangedSubview:stepRow];
	}];

	return stepsStack;
}

static NSView *makeDialogRow(NSDictionary *rowBlock, FidiDialogController *dialogController) {
	NSString *rowKind = rowBlock[@"kind"];
	NSString *rowLabelText = rowBlock[@"label"] ?: @"";
	NSString *rowValueText = rowBlock[@"value"] ?: @"";
	NSString *rowActionTitle = rowBlock[@"actionTitle"] ?: @"";
	NSString *rowActionID = rowBlock[@"actionID"] ?: @"";
	NSString *rowSymbolName = rowBlock[@"symbol"] ?: @"";

	NSStackView *rowStack = [[NSStackView alloc] init];
	rowStack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
	rowStack.alignment = NSLayoutAttributeCenterY;
	rowStack.spacing = 8;
	rowStack.edgeInsets = NSEdgeInsetsMake(9, dialogRowInset, 9, dialogRowInset);
	[rowStack.widthAnchor constraintEqualToConstant:dialogContentWidth].active = YES;
	[rowStack.heightAnchor constraintGreaterThanOrEqualToConstant:36].active = YES;

	NSFont *rowLabelFont = [NSFont systemFontOfSize:13];
	NSFont *rowValueFont = [NSFont systemFontOfSize:12];

	if ([rowKind isEqualToString:@"status"]) {
		BOOL rowDone = [rowBlock[@"done"] boolValue];

		NSImageView *statusSymbolView = rowDone
			? makeDialogSymbolView(@"checkmark.circle.fill", 15, NSColor.systemGreenColor)
			: makeDialogSymbolView(@"circle", 15, NSColor.tertiaryLabelColor);
		[rowStack addView:statusSymbolView inGravity:NSStackViewGravityLeading];
	} else if (rowSymbolName.length > 0) {
		NSImageView *itemSymbolView = makeDialogSymbolView(sfSymbolNameOfDialogSymbol(rowSymbolName), 13, NSColor.secondaryLabelColor);
		[itemSymbolView.widthAnchor constraintEqualToConstant:20].active = YES;
		[rowStack addView:itemSymbolView inGravity:NSStackViewGravityLeading];
	}

	NSTextField *rowLabel = makeSingleLineDialogLabel(rowLabelText, rowLabelFont, NSColor.labelColor);
	[rowLabel setContentCompressionResistancePriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];
	[rowStack addView:rowLabel inGravity:NSStackViewGravityLeading];

	if (rowValueText.length > 0) {
		NSTextField *rowValueLabel = makeSingleLineDialogLabel(rowValueText, rowValueFont, NSColor.secondaryLabelColor);
		rowValueLabel.toolTip = rowValueText;
		rowValueLabel.alignment = NSTextAlignmentRight;
		[rowValueLabel setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
		[rowStack addView:rowValueLabel inGravity:NSStackViewGravityTrailing];
	}

	if ([rowKind isEqualToString:@"copy"]) {
		FidiCopyButton *copyButton = [FidiCopyButton buttonWithImage:dialogSymbolImage(@"doc.on.doc", 12, NSFontWeightRegular)
			target:dialogController
			action:@selector(copyRowValue:)];
		copyButton.clipboardValue = rowValueText;
		copyButton.bordered = NO;
		copyButton.toolTip = @"Copy";
		copyButton.contentTintColor = NSColor.secondaryLabelColor;
		[copyButton.widthAnchor constraintEqualToConstant:20].active = YES;
		[rowStack addView:copyButton inGravity:NSStackViewGravityTrailing];
	}

	if (rowActionTitle.length > 0) {
		NSButton *actionButton = [NSButton buttonWithTitle:rowActionTitle target:dialogController action:@selector(chooseRowAction:)];
		actionButton.identifier = rowActionID;
		actionButton.controlSize = NSControlSizeSmall;
		actionButton.font = [NSFont systemFontOfSize:NSFont.smallSystemFontSize];
		if ([rowBlock[@"actionIsDestructive"] boolValue]) {
			actionButton.hasDestructiveAction = YES;
			actionButton.contentTintColor = NSColor.systemRedColor;
		}
		[rowStack addView:actionButton inGravity:NSStackViewGravityTrailing];
	}

	return rowStack;
}

// makeDialogSection shows the rows in a rounded card, with a small heading above it.
static NSView *makeDialogSection(NSDictionary *sectionBlock, FidiDialogController *dialogController) {
	NSStackView *sectionStack = [[NSStackView alloc] init];
	sectionStack.orientation = NSUserInterfaceLayoutOrientationVertical;
	sectionStack.alignment = NSLayoutAttributeLeading;
	sectionStack.spacing = 6;

	NSString *headingText = sectionBlock[@"heading"] ?: @"";

	if (headingText.length > 0) {
		NSTextField *headingLabel = [NSTextField labelWithString:@""];
		headingLabel.attributedStringValue = [[NSAttributedString alloc] initWithString:headingText.uppercaseString attributes:@{
			NSFontAttributeName: [NSFont systemFontOfSize:11 weight:NSFontWeightSemibold],
			NSForegroundColorAttributeName: NSColor.secondaryLabelColor,
			NSKernAttributeName: @0.6,
		}];

		NSStackView *headingHolder = [NSStackView stackViewWithViews:@[headingLabel]];
		headingHolder.edgeInsets = NSEdgeInsetsMake(0, 4, 0, 0);
		[sectionStack addArrangedSubview:headingHolder];
	}

	NSStackView *rowsStack = [[NSStackView alloc] init];
	rowsStack.orientation = NSUserInterfaceLayoutOrientationVertical;
	rowsStack.alignment = NSLayoutAttributeTrailing;
	rowsStack.spacing = 0;
	rowsStack.translatesAutoresizingMaskIntoConstraints = NO;

	NSArray<NSDictionary *> *rowBlocks = sectionBlock[@"rows"] ?: @[];

	[rowBlocks enumerateObjectsUsingBlock:^(NSDictionary *rowBlock, NSUInteger rowIndex, BOOL *stop) {
		if (rowIndex > 0) {
			NSBox *rowSeparator = [[NSBox alloc] init];
			rowSeparator.boxType = NSBoxSeparator;
			[rowSeparator.widthAnchor constraintEqualToConstant:dialogContentWidth - dialogRowInset].active = YES;
			[rowsStack addArrangedSubview:rowSeparator];
		}

		[rowsStack addArrangedSubview:makeDialogRow(rowBlock, dialogController)];
	}];

	NSBox *sectionCard = [[NSBox alloc] init];
	sectionCard.boxType = NSBoxCustom;
	sectionCard.titlePosition = NSNoTitle;
	sectionCard.cornerRadius = 10;
	sectionCard.borderWidth = 1;
	sectionCard.borderColor = NSColor.separatorColor;
	sectionCard.fillColor = NSColor.controlBackgroundColor;
	sectionCard.contentViewMargins = NSMakeSize(0, 0);
	[sectionCard.contentView addSubview:rowsStack];

	[NSLayoutConstraint activateConstraints:@[
		[rowsStack.topAnchor constraintEqualToAnchor:sectionCard.contentView.topAnchor],
		[rowsStack.bottomAnchor constraintEqualToAnchor:sectionCard.contentView.bottomAnchor],
		[rowsStack.leadingAnchor constraintEqualToAnchor:sectionCard.contentView.leadingAnchor],
		[rowsStack.trailingAnchor constraintEqualToAnchor:sectionCard.contentView.trailingAnchor],
		[sectionCard.widthAnchor constraintEqualToConstant:dialogContentWidth],
	]];

	[sectionStack addArrangedSubview:sectionCard];

	return sectionStack;
}

// makeDialogNumberInput puts a slider and a number field in one row, and the marked numbers under the slider.
static NSView *makeDialogNumberInput(NSDictionary *dialogInput, FidiDialogController *dialogController) {
	const CGFloat markLabelHeight = 14;
	const CGFloat sliderRowHeight = 28;
	const CGFloat sliderWidth = dialogContentWidth - dialogNumberFieldWidth - 16;

	long numberMinimum = [dialogInput[@"numberMinimum"] longValue];
	long numberMaximum = [dialogInput[@"numberMaximum"] longValue];
	long numberInitial = [dialogInput[@"numberInitial"] longValue];

	NSView *numberInputView = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, dialogContentWidth, markLabelHeight + 4 + sliderRowHeight)];
	numberInputView.translatesAutoresizingMaskIntoConstraints = NO;
	[numberInputView.widthAnchor constraintEqualToConstant:dialogContentWidth].active = YES;
	[numberInputView.heightAnchor constraintEqualToConstant:markLabelHeight + 4 + sliderRowHeight].active = YES;

	NSSlider *numberSlider = [NSSlider sliderWithValue:numberInitial
		minValue:numberMinimum
		maxValue:numberMaximum
		target:dialogController
		action:@selector(moveNumberSlider:)];
	numberSlider.continuous = YES;
	numberSlider.frame = NSMakeRect(0, markLabelHeight + 4 + 2, sliderWidth, 24);
	[numberInputView addSubview:numberSlider];

	NSTextField *numberField = [NSTextField textFieldWithString:formatDialogNumber(numberInitial)];
	numberField.alignment = NSTextAlignmentRight;
	numberField.bezelStyle = NSTextFieldRoundedBezel;
	numberField.controlSize = NSControlSizeLarge;
	numberField.font = [NSFont monospacedDigitSystemFontOfSize:14 weight:NSFontWeightMedium];
	numberField.frame = NSMakeRect(dialogContentWidth - dialogNumberFieldWidth, markLabelHeight + 4, dialogNumberFieldWidth, sliderRowHeight);
	numberField.delegate = dialogController;
	[numberInputView addSubview:numberField];

	CGFloat sliderTrackWidth = sliderWidth - 2 * dialogSliderKnobInset;
	double numberSpan = MAX(1, (double)(numberMaximum - numberMinimum));

	for (NSNumber *markedNumber in dialogInput[@"markedNumbers"] ?: @[]) {
		CGFloat markCenterX = dialogSliderKnobInset + sliderTrackWidth * (markedNumber.longValue - numberMinimum) / numberSpan;

		NSTextField *markLabel = makeSingleLineDialogLabel(shortDialogNumber(markedNumber.longValue), [NSFont systemFontOfSize:10.5], NSColor.tertiaryLabelColor);
		markLabel.alignment = NSTextAlignmentCenter;
		markLabel.frame = NSMakeRect(markCenterX - 20, 0, 40, markLabelHeight);
		[numberInputView addSubview:markLabel];
	}

	dialogController.numberSlider = numberSlider;
	dialogController.numberField = numberField;
	dialogController.numberMinimum = numberMinimum;
	dialogController.numberMaximum = numberMaximum;
	dialogController.numberStep = MAX(1, [dialogInput[@"numberStep"] longValue]);

	return numberInputView;
}

static NSView *makeDialogButtonRow(NSDictionary *dialogSpec, FidiDialogController *dialogController) {
	NSButton *confirmButton = [NSButton buttonWithTitle:dialogSpec[@"confirmButtonTitle"] target:dialogController action:@selector(confirmDialog:)];
	confirmButton.keyEquivalent = @"\r";
	confirmButton.controlSize = NSControlSizeLarge;

	if ([dialogSpec[@"confirmIsDestructive"] boolValue]) {
		confirmButton.hasDestructiveAction = YES;
		confirmButton.bezelColor = NSColor.systemRedColor;
	}

	[confirmButton.widthAnchor constraintGreaterThanOrEqualToConstant:84].active = YES;

	NSStackView *buttonRow = [[NSStackView alloc] init];
	buttonRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
	buttonRow.spacing = 10;
	[buttonRow.widthAnchor constraintEqualToConstant:dialogContentWidth].active = YES;

	if ([dialogSpec[@"showsCancelButton"] boolValue]) {
		NSButton *cancelButton = [NSButton buttonWithTitle:@"Cancel" target:dialogController action:@selector(cancelDialog:)];
		cancelButton.keyEquivalent = @"\033";
		cancelButton.controlSize = NSControlSizeLarge;
		[cancelButton.widthAnchor constraintGreaterThanOrEqualToConstant:84].active = YES;
		[buttonRow addView:cancelButton inGravity:NSStackViewGravityTrailing];
	}

	[buttonRow addView:confirmButton inGravity:NSStackViewGravityTrailing];

	return buttonRow;
}

// makeDialogBlock makes the view of one block of the dialog. A row outside a section gets a section of its own.
static NSView *makeDialogBlock(NSDictionary *dialogBlock, FidiDialogController *dialogController) {
	NSString *blockKind = dialogBlock[@"kind"];

	if ([blockKind isEqualToString:@"text"]) {
		return makeWrappingDialogLabel(dialogBlock[@"text"], [NSFont systemFontOfSize:13], NSColor.labelColor, dialogContentWidth);
	}

	if ([blockKind isEqualToString:@"note"]) {
		return makeWrappingDialogLabel(dialogBlock[@"text"], [NSFont systemFontOfSize:12], NSColor.secondaryLabelColor, dialogContentWidth);
	}

	if ([blockKind isEqualToString:@"steps"]) {
		return makeDialogSteps(dialogBlock[@"steps"] ?: @[]);
	}

	if ([blockKind isEqualToString:@"section"]) {
		return makeDialogSection(dialogBlock, dialogController);
	}

	return makeDialogSection(@{@"rows": @[dialogBlock]}, dialogController);
}

// runDialog shows the dialog that dialogSpecJSON describes, on the main thread, and waits until the person closes it.
// It returns the result as JSON, and the caller frees it.
static char *runDialog(const char *dialogSpecJSON) {
	__block char *dialogResultJSON = NULL;

	dispatch_sync(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			addHiddenEditMenu();

			NSData *dialogSpecData = [NSData dataWithBytes:dialogSpecJSON length:strlen(dialogSpecJSON)];
			NSDictionary *dialogSpec = [NSJSONSerialization JSONObjectWithData:dialogSpecData options:0 error:nil];
			NSDictionary *dialogInput = dialogSpec[@"input"];
			NSString *inputKind = dialogInput[@"kind"] ?: @"none";

			FidiDialogController *dialogController = [[FidiDialogController alloc] init];

			NSStackView *contentStack = [[NSStackView alloc] init];
			contentStack.orientation = NSUserInterfaceLayoutOrientationVertical;
			contentStack.alignment = NSLayoutAttributeLeading;
			contentStack.spacing = 16;
			contentStack.edgeInsets = NSEdgeInsetsMake(24, 26, 22, 26);
			contentStack.translatesAutoresizingMaskIntoConstraints = NO;

			NSView *headerView = makeDialogHeader();
			[contentStack addArrangedSubview:headerView];
			[contentStack setCustomSpacing:14 afterView:headerView];

			[contentStack addArrangedSubview:makeDialogTitle(dialogSpec[@"title"], dialogSpec[@"tone"] ?: @"")];

			for (NSDictionary *dialogBlock in dialogSpec[@"blocks"] ?: @[]) {
				[contentStack addArrangedSubview:makeDialogBlock(dialogBlock, dialogController)];
			}

			NSTextField *inputField = nil;

			if ([inputKind isEqualToString:@"text"] || [inputKind isEqualToString:@"secret"]) {
				if ([inputKind isEqualToString:@"secret"]) {
					inputField = [[NSSecureTextField alloc] init];
				} else {
					inputField = [[NSTextField alloc] init];
				}

				inputField.stringValue = dialogInput[@"initialText"] ?: @"";
				inputField.placeholderString = dialogInput[@"placeholder"] ?: @"";
				inputField.bezelStyle = NSTextFieldRoundedBezel;
				inputField.controlSize = NSControlSizeLarge;
				inputField.font = [NSFont systemFontOfSize:14];
				inputField.lineBreakMode = NSLineBreakByTruncatingTail;
				[inputField.widthAnchor constraintEqualToConstant:dialogContentWidth].active = YES;
				[contentStack addArrangedSubview:inputField];
			} else if ([inputKind isEqualToString:@"number"]) {
				[contentStack addArrangedSubview:makeDialogNumberInput(dialogInput, dialogController)];
				inputField = dialogController.numberField;
			}

			[contentStack setCustomSpacing:22 afterView:contentStack.arrangedSubviews.lastObject];
			[contentStack addArrangedSubview:makeDialogButtonRow(dialogSpec, dialogController)];

			NSWindow *dialogWindow = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, dialogContentWidth + 52, 200)
				styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskFullSizeContentView
				backing:NSBackingStoreBuffered
				defer:NO];
			dialogWindow.releasedWhenClosed = NO;
			dialogWindow.titlebarAppearsTransparent = YES;
			dialogWindow.titleVisibility = NSWindowTitleHidden;
			dialogWindow.movableByWindowBackground = YES;
			dialogWindow.level = NSModalPanelWindowLevel;
			[dialogWindow standardWindowButton:NSWindowCloseButton].hidden = YES;
			[dialogWindow standardWindowButton:NSWindowMiniaturizeButton].hidden = YES;
			[dialogWindow standardWindowButton:NSWindowZoomButton].hidden = YES;

			[dialogWindow.contentView addSubview:contentStack];
			[NSLayoutConstraint activateConstraints:@[
				[contentStack.topAnchor constraintEqualToAnchor:dialogWindow.contentView.topAnchor],
				[contentStack.bottomAnchor constraintEqualToAnchor:dialogWindow.contentView.bottomAnchor],
				[contentStack.leadingAnchor constraintEqualToAnchor:dialogWindow.contentView.leadingAnchor],
				[contentStack.trailingAnchor constraintEqualToAnchor:dialogWindow.contentView.trailingAnchor],
			]];

			[dialogWindow setContentSize:contentStack.fittingSize];
			[dialogWindow center];

			if (inputField != nil) {
				dialogWindow.initialFirstResponder = inputField;
			}

			// Fidi has no window, so it must come to the front, or the dialog opens behind other windows.
			[NSApp activateIgnoringOtherApps:YES];
			[dialogWindow makeKeyAndOrderFront:nil];
			[NSApp runModalForWindow:dialogWindow];
			[dialogWindow orderOut:nil];

			NSDictionary *dialogResult = @{
				@"confirmed": @(dialogController.confirmed),
				@"actionID": dialogController.chosenActionID ?: @"",
				@"enteredText": inputField.stringValue ?: @"",
			};
			NSData *dialogResultData = [NSJSONSerialization dataWithJSONObject:dialogResult options:0 error:nil];
			dialogResultJSON = strdup([[NSString alloc] initWithData:dialogResultData encoding:NSUTF8StringEncoding].UTF8String);
		}
	});

	return dialogResultJSON;
}

// The kinds of file panel. They match the filePanelKind constants of dialog_client.go.
static const int folderFilePanelKind = 0;
static const int openFileFilePanelKind = 1;
static const int saveFileFilePanelKind = 2;

// choosePath shows an NSOpenPanel, or an NSSavePanel for saveFileFilePanelKind.
// It returns the POSIX path of the chosen item, or NULL when the person cancels. The caller frees the path.
static char *choosePath(int panelKind, const char *panelMessage, const char *chooseButtonTitle, const char *suggestedFileName) {
	__block char *chosenPath = NULL;

	dispatch_sync(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			addHiddenEditMenu();

			NSSavePanel *filePanel;

			if (panelKind == saveFileFilePanelKind) {
				filePanel = [NSSavePanel savePanel];
				filePanel.canCreateDirectories = YES;
				filePanel.nameFieldStringValue = [NSString stringWithUTF8String:suggestedFileName];
			} else {
				NSOpenPanel *openPanel = [NSOpenPanel openPanel];
				openPanel.canChooseDirectories = panelKind == folderFilePanelKind;
				openPanel.canChooseFiles = panelKind == openFileFilePanelKind;
				openPanel.allowsMultipleSelection = NO;
				filePanel = openPanel;
			}

			filePanel.message = [NSString stringWithUTF8String:panelMessage];
			filePanel.prompt = [NSString stringWithUTF8String:chooseButtonTitle];

			[NSApp activateIgnoringOtherApps:YES];

			if ([filePanel runModal] == NSModalResponseOK) {
				chosenPath = strdup(filePanel.URL.path.UTF8String);
			}
		}
	});

	return chosenPath;
}
*/
import "C"

import (
	"context"
	"os/exec"
	"unsafe"
)

const openURLProgram = "open"

// showDialogWindow shows the dialog that dialogSpecJSON describes in an AppKit window, and returns the result as JSON.
func showDialogWindow(dialogSpecJSON string) (string, error) {
	dialogSpecCString := C.CString(dialogSpecJSON)
	defer C.free(unsafe.Pointer(dialogSpecCString))

	dialogResultCString := C.runDialog(dialogSpecCString)
	defer C.free(unsafe.Pointer(dialogResultCString))

	return C.GoString(dialogResultCString), nil
}

// choosePathInPanel shows an NSOpenPanel, or an NSSavePanel for saveFileFilePanelKind. It returns false when the person cancels.
func choosePathInPanel(panelKind filePanelKind, panelMessage string, chooseButtonTitle string, suggestedFileName string) (string, bool, error) {
	panelMessageCString := C.CString(panelMessage)
	defer C.free(unsafe.Pointer(panelMessageCString))

	chooseButtonTitleCString := C.CString(chooseButtonTitle)
	defer C.free(unsafe.Pointer(chooseButtonTitleCString))

	suggestedFileNameCString := C.CString(suggestedFileName)
	defer C.free(unsafe.Pointer(suggestedFileNameCString))

	chosenPath := C.choosePath(C.int(panelKind), panelMessageCString, chooseButtonTitleCString, suggestedFileNameCString)
	if chosenPath == nil {
		return "", false, nil
	}
	defer C.free(unsafe.Pointer(chosenPath))

	return C.GoString(chosenPath), true, nil
}

func clipboardCopyCommand(ctx context.Context) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, "pbcopy"), nil
}
