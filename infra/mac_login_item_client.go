package infra

/*
#cgo CFLAGS: -x objective-c -fmodules
#cgo LDFLAGS: -framework ServiceManagement -framework Foundation
#import <Foundation/Foundation.h>
#import <ServiceManagement/ServiceManagement.h>
#include <stdlib.h>

// The values of SMAppServiceStatus. -1 means a macOS older than 13.
static int getMainAppLoginItemStatus(void) {
	if (@available(macOS 13.0, *)) {
		return (int)[SMAppService mainAppService].status;
	}

	return -1;
}

// setMainAppLoginItem returns NULL on success, or an error text that the caller frees.
static char *setMainAppLoginItem(int openAtLogin) {
	if (@available(macOS 13.0, *)) {
		NSError *error = nil;
		BOOL succeeded;

		if (openAtLogin) {
			succeeded = [[SMAppService mainAppService] registerAndReturnError:&error];
		} else {
			succeeded = [[SMAppService mainAppService] unregisterAndReturnError:&error];
		}

		if (succeeded) {
			return NULL;
		}

		return strdup(error.localizedDescription.UTF8String);
	}

	return strdup("Open at Login needs macOS 13 or later.");
}

static void openLoginItemSettings(void) {
	if (@available(macOS 13.0, *)) {
		[SMAppService openSystemSettingsLoginItems];
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

type MacLoginItemStatusEnum int

// The values of SMAppServiceStatus of macOS.
const (
	NotRegisteredMacLoginItemStatusEnum    MacLoginItemStatusEnum = 0
	EnabledMacLoginItemStatusEnum          MacLoginItemStatusEnum = 1
	RequiresApprovalMacLoginItemStatusEnum MacLoginItemStatusEnum = 2
	NotFoundMacLoginItemStatusEnum         MacLoginItemStatusEnum = 3
	UnsupportedMacLoginItemStatusEnum      MacLoginItemStatusEnum = -1
)

type MacLoginItemClientInterface interface {
	GetLoginItemStatus() MacLoginItemStatusEnum
	SetOpenAtLogin(openAtLogin bool) error
	OpenLoginItemSettings()
}

// MacLoginItemClient makes macOS open the running app at login, through SMAppService.
// It works only when the bridge runs from an app.
type MacLoginItemClient struct{}

func NewMacLoginItemClient() *MacLoginItemClient {
	return &MacLoginItemClient{}
}

func (macLoginItemClient *MacLoginItemClient) GetLoginItemStatus() MacLoginItemStatusEnum {
	return MacLoginItemStatusEnum(C.getMainAppLoginItemStatus())
}

func (macLoginItemClient *MacLoginItemClient) SetOpenAtLogin(openAtLogin bool) error {
	openAtLoginFlag := C.int(0)
	if openAtLogin {
		openAtLoginFlag = 1
	}

	loginItemErrorText := C.setMainAppLoginItem(openAtLoginFlag)
	if loginItemErrorText == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(loginItemErrorText))

	return errors.New(C.GoString(loginItemErrorText))
}

// OpenLoginItemSettings opens System Settings at General > Login Items.
func (macLoginItemClient *MacLoginItemClient) OpenLoginItemSettings() {
	C.openLoginItemSettings()
}
