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
		NSImageView *itemSymbolView = makeDialogSymbolView(rowSymbolName, 13, NSColor.secondaryLabelColor);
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

// runMacDialog shows the dialog that dialogSpecJSON describes, on the main thread, and waits until the person closes it.
// It returns the result as JSON, and the caller frees it.
static char *runMacDialog(const char *dialogSpecJSON) {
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

// chooseMacFolder returns the POSIX path of the chosen folder, or NULL when the person cancels. The caller frees the path.
static char *chooseMacFolder(const char *panelMessage, const char *chooseButtonTitle) {
	__block char *chosenFolderPath = NULL;

	dispatch_sync(dispatch_get_main_queue(), ^{
		@autoreleasepool {
			addHiddenEditMenu();

			NSOpenPanel *openPanel = [NSOpenPanel openPanel];
			openPanel.canChooseDirectories = YES;
			openPanel.canChooseFiles = NO;
			openPanel.allowsMultipleSelection = NO;
			openPanel.message = [NSString stringWithUTF8String:panelMessage];
			openPanel.prompt = [NSString stringWithUTF8String:chooseButtonTitle];

			[NSApp activateIgnoringOtherApps:YES];

			if ([openPanel runModal] == NSModalResponseOK) {
				chosenFolderPath = strdup(openPanel.URL.path.UTF8String);
			}
		}
	});

	return chosenFolderPath;
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"unsafe"
)

// The button title of a dialog that sets no ConfirmButtonTitle.
const defaultMacDialogConfirmButtonTitle = "OK"

// ErrMacDialogCanceled is the error of a dialog that the user closed with "Cancel".
var ErrMacDialogCanceled = errors.New("the dialog was canceled")

// MacDialogToneEnum puts a colored symbol before the title.
type MacDialogToneEnum string

const (
	NeutralMacDialogToneEnum MacDialogToneEnum = ""
	SuccessMacDialogToneEnum MacDialogToneEnum = "success"
	WarningMacDialogToneEnum MacDialogToneEnum = "warning"
	ErrorMacDialogToneEnum   MacDialogToneEnum = "error"
)

type MacDialogBlockKindEnum string

const (
	TextMacDialogBlockKindEnum    MacDialogBlockKindEnum = "text"
	NoteMacDialogBlockKindEnum    MacDialogBlockKindEnum = "note"
	StepsMacDialogBlockKindEnum   MacDialogBlockKindEnum = "steps"
	SectionMacDialogBlockKindEnum MacDialogBlockKindEnum = "section"
	StatusMacDialogBlockKindEnum  MacDialogBlockKindEnum = "status"
	ItemMacDialogBlockKindEnum    MacDialogBlockKindEnum = "item"
	CopyMacDialogBlockKindEnum    MacDialogBlockKindEnum = "copy"
)

// MacDialog is one dialog: a title, then its blocks from top to bottom, then the input and the buttons.
type MacDialog struct {
	Title  string
	Tone   MacDialogToneEnum
	Blocks []MacDialogBlock
	// Empty means "OK".
	ConfirmButtonTitle string
	// ConfirmIsDestructive shows the confirm button in red, for an action that deletes something.
	ConfirmIsDestructive bool
}

// MacDialogBlock is one part of a dialog. Its kind says which fields it uses.
type MacDialogBlock struct {
	Kind    MacDialogBlockKindEnum `json:"kind"`
	Text    string                 `json:"text,omitempty"`
	Steps   []string               `json:"steps,omitempty"`
	Heading string                 `json:"heading,omitempty"`
	Rows    []MacDialogBlock       `json:"rows,omitempty"`
	Label   string                 `json:"label,omitempty"`
	Value   string                 `json:"value,omitempty"`
	Done    bool                   `json:"done,omitempty"`
	// Symbol is the name of an SF Symbol before the label of an item row.
	Symbol      string `json:"symbol,omitempty"`
	ActionTitle string `json:"actionTitle,omitempty"`
	ActionID    string `json:"actionID,omitempty"`
}

// MacDialogText is a paragraph in the normal text size.
func MacDialogText(paragraphText string) MacDialogBlock {
	return MacDialogBlock{Kind: TextMacDialogBlockKindEnum, Text: paragraphText}
}

// MacDialogNote is a paragraph in a smaller, grey text.
func MacDialogNote(noteText string) MacDialogBlock {
	return MacDialogBlock{Kind: NoteMacDialogBlockKindEnum, Text: noteText}
}

// MacDialogSteps shows each step after a number in a circle.
func MacDialogSteps(stepTexts ...string) MacDialogBlock {
	return MacDialogBlock{Kind: StepsMacDialogBlockKindEnum, Steps: stepTexts}
}

// MacDialogSection shows the rows in a rounded card. An empty heading shows no heading.
func MacDialogSection(sectionHeading string, sectionRows ...MacDialogBlock) MacDialogBlock {
	return MacDialogBlock{Kind: SectionMacDialogBlockKindEnum, Heading: sectionHeading, Rows: sectionRows}
}

// MacDialogStatusRow shows a green checkmark when done, or an empty circle. statusNote shows on the right.
func MacDialogStatusRow(statusLabel string, done bool, statusNote string) MacDialogBlock {
	return MacDialogBlock{Kind: StatusMacDialogBlockKindEnum, Label: statusLabel, Done: done, Value: statusNote}
}

// MacDialogActionRow is a status row with a button on the right. The button closes the dialog, and ChooseAction returns actionID.
func MacDialogActionRow(statusLabel string, done bool, actionTitle string, actionID string) MacDialogBlock {
	return MacDialogBlock{
		Kind:        StatusMacDialogBlockKindEnum,
		Label:       statusLabel,
		Done:        done,
		ActionTitle: actionTitle,
		ActionID:    actionID,
	}
}

// MacDialogItemRow shows a label on the left and itemValue on the right. symbolName is an SF Symbol, or empty.
func MacDialogItemRow(symbolName string, itemLabel string, itemValue string) MacDialogBlock {
	return MacDialogBlock{Kind: ItemMacDialogBlockKindEnum, Symbol: symbolName, Label: itemLabel, Value: itemValue}
}

// MacDialogCopyRow shows clipboardValue on one line, with a button that copies it to the clipboard.
func MacDialogCopyRow(copyLabel string, clipboardValue string) MacDialogBlock {
	return MacDialogBlock{Kind: CopyMacDialogBlockKindEnum, Label: copyLabel, Value: clipboardValue}
}

type MacDialogTextField struct {
	InitialText string
	Placeholder string
}

// MacDialogNumberRange is the range of a slider. The slider moves in steps of Step, and the number field takes any whole number.
type MacDialogNumberRange struct {
	Minimum int
	Maximum int
	Step    int
	Initial int
	// MarkedNumbers get a label under the slider.
	MarkedNumbers []int
}

type MacDialogClientInterface interface {
	ChooseFolder(ctx context.Context, dialog MacDialog) (string, error)
	AskForText(ctx context.Context, dialog MacDialog, textField MacDialogTextField) (string, error)
	AskForSecretText(ctx context.Context, dialog MacDialog, textField MacDialogTextField) (string, error)
	AskForNumber(ctx context.Context, dialog MacDialog, numberRange MacDialogNumberRange) (int, error)
	AskForConfirmation(ctx context.Context, dialog MacDialog) error
	ChooseAction(ctx context.Context, dialog MacDialog) (string, error)
	ShowMessage(ctx context.Context, dialog MacDialog) error
	OpenURL(ctx context.Context, pageURL string) error
	CopyToClipboard(ctx context.Context, clipboardText string) error
}

// MacDialogClient shows the dialogs of Fidi in its own native macOS window.
// Call it only from a goroutine that is not on the main thread, because the dialogs run on the main thread.
type MacDialogClient struct{}

func NewMacDialogClient() *MacDialogClient {
	return &MacDialogClient{}
}

// ChooseFolder returns the POSIX path of the chosen folder, with a trailing slash.
// The panel shows the title and the text blocks of the dialog as its message.
func (macDialogClient *MacDialogClient) ChooseFolder(ctx context.Context, dialog MacDialog) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	panelMessageParts := []string{dialog.Title}

	for _, dialogBlock := range dialog.Blocks {
		if dialogBlock.Text != "" {
			panelMessageParts = append(panelMessageParts, dialogBlock.Text)
		}
	}

	panelMessage := C.CString(strings.Join(panelMessageParts, "\n"))
	defer C.free(unsafe.Pointer(panelMessage))

	chooseButtonTitle := C.CString(confirmButtonTitleOfMacDialog(dialog))
	defer C.free(unsafe.Pointer(chooseButtonTitle))

	chosenFolderPath := C.chooseMacFolder(panelMessage, chooseButtonTitle)
	if chosenFolderPath == nil {
		return "", ErrMacDialogCanceled
	}
	defer C.free(unsafe.Pointer(chosenFolderPath))

	return strings.TrimSuffix(C.GoString(chosenFolderPath), "/") + "/", nil
}

// AskForText returns the trimmed text of the field.
func (macDialogClient *MacDialogClient) AskForText(ctx context.Context, dialog MacDialog, textField MacDialogTextField) (string, error) {
	dialogResult, err := runMacDialog(ctx, dialog, macDialogInput{
		Kind:        "text",
		InitialText: textField.InitialText,
		Placeholder: textField.Placeholder,
	}, true)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(dialogResult.EnteredText), nil
}

// AskForSecretText shows dots instead of the typed text, for a token or a password.
func (macDialogClient *MacDialogClient) AskForSecretText(ctx context.Context, dialog MacDialog, textField MacDialogTextField) (string, error) {
	dialogResult, err := runMacDialog(ctx, dialog, macDialogInput{
		Kind:        "secret",
		InitialText: textField.InitialText,
		Placeholder: textField.Placeholder,
	}, true)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(dialogResult.EnteredText), nil
}

// AskForNumber returns the number of the field. It can be outside the range, because the person can type any number.
// An empty field gives 0.
func (macDialogClient *MacDialogClient) AskForNumber(ctx context.Context, dialog MacDialog, numberRange MacDialogNumberRange) (int, error) {
	dialogResult, err := runMacDialog(ctx, dialog, macDialogInput{
		Kind:          "number",
		NumberMinimum: numberRange.Minimum,
		NumberMaximum: numberRange.Maximum,
		NumberStep:    numberRange.Step,
		NumberInitial: numberRange.Initial,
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

// AskForConfirmation returns ErrMacDialogCanceled when the user does not confirm.
func (macDialogClient *MacDialogClient) AskForConfirmation(ctx context.Context, dialog MacDialog) error {
	_, err := runMacDialog(ctx, dialog, macDialogInput{Kind: "none"}, true)

	return err
}

// ChooseAction shows the dialog with only its confirm button, and returns the action ID of the row button that the person clicked.
// The confirm button gives an empty action ID.
func (macDialogClient *MacDialogClient) ChooseAction(ctx context.Context, dialog MacDialog) (string, error) {
	dialogResult, err := runMacDialog(ctx, dialog, macDialogInput{Kind: "none"}, false)
	if err != nil {
		return "", err
	}

	return dialogResult.ActionID, nil
}

// ShowMessage shows the dialog with only its confirm button.
func (macDialogClient *MacDialogClient) ShowMessage(ctx context.Context, dialog MacDialog) error {
	_, err := runMacDialog(ctx, dialog, macDialogInput{Kind: "none"}, false)

	return err
}

// macDialogInput is the input under the blocks of one dialog. Kind is "none", "text", "secret" or "number".
type macDialogInput struct {
	Kind          string `json:"kind"`
	InitialText   string `json:"initialText,omitempty"`
	Placeholder   string `json:"placeholder,omitempty"`
	NumberMinimum int    `json:"numberMinimum,omitempty"`
	NumberMaximum int    `json:"numberMaximum,omitempty"`
	NumberStep    int    `json:"numberStep,omitempty"`
	NumberInitial int    `json:"numberInitial,omitempty"`
	MarkedNumbers []int  `json:"markedNumbers,omitempty"`
}

// macDialogSpec is the JSON that the native code reads to build the dialog.
type macDialogSpec struct {
	Title                string            `json:"title"`
	Tone                 MacDialogToneEnum `json:"tone"`
	Blocks               []MacDialogBlock  `json:"blocks"`
	ConfirmButtonTitle   string            `json:"confirmButtonTitle"`
	ConfirmIsDestructive bool              `json:"confirmIsDestructive"`
	ShowsCancelButton    bool              `json:"showsCancelButton"`
	Input                macDialogInput    `json:"input"`
}

// macDialogResult is the JSON that the native code returns when the dialog closes.
type macDialogResult struct {
	Confirmed   bool   `json:"confirmed"`
	ActionID    string `json:"actionID"`
	EnteredText string `json:"enteredText"`
}

// runMacDialog shows one dialog and returns its result. A canceled dialog returns ErrMacDialogCanceled.
// A context that ends while the dialog is open does not close the dialog.
func runMacDialog(ctx context.Context, dialog MacDialog, dialogInput macDialogInput, showsCancelButton bool) (macDialogResult, error) {
	if err := ctx.Err(); err != nil {
		return macDialogResult{}, err
	}

	dialogSpecJSON, err := json.Marshal(macDialogSpec{
		Title:                dialog.Title,
		Tone:                 dialog.Tone,
		Blocks:               dialog.Blocks,
		ConfirmButtonTitle:   confirmButtonTitleOfMacDialog(dialog),
		ConfirmIsDestructive: dialog.ConfirmIsDestructive,
		ShowsCancelButton:    showsCancelButton,
		Input:                dialogInput,
	})
	if err != nil {
		return macDialogResult{}, fmt.Errorf("encode the dialog: %w", err)
	}

	dialogSpecCString := C.CString(string(dialogSpecJSON))
	defer C.free(unsafe.Pointer(dialogSpecCString))

	dialogResultCString := C.runMacDialog(dialogSpecCString)
	defer C.free(unsafe.Pointer(dialogResultCString))

	var dialogResult macDialogResult

	if err := json.Unmarshal([]byte(C.GoString(dialogResultCString)), &dialogResult); err != nil {
		return macDialogResult{}, fmt.Errorf("decode the dialog result: %w", err)
	}

	if !dialogResult.Confirmed {
		return macDialogResult{}, ErrMacDialogCanceled
	}

	return dialogResult, nil
}

func confirmButtonTitleOfMacDialog(dialog MacDialog) string {
	if dialog.ConfirmButtonTitle == "" {
		return defaultMacDialogConfirmButtonTitle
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
