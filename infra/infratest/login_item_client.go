package infratest

import "github.com/davidh16/fidi/infra"

// FakeLoginItemClient keeps the login item status in memory.
type FakeLoginItemClient struct {
	LoginItemStatus infra.LoginItemStatusEnum
}

func (fakeLoginItem *FakeLoginItemClient) GetLoginItemStatus() infra.LoginItemStatusEnum {
	return fakeLoginItem.LoginItemStatus
}

func (fakeLoginItem *FakeLoginItemClient) SetOpenAtLogin(openAtLogin bool) error {
	fakeLoginItem.LoginItemStatus = infra.NotRegisteredLoginItemStatusEnum

	if openAtLogin {
		fakeLoginItem.LoginItemStatus = infra.EnabledLoginItemStatusEnum
	}

	return nil
}

func (fakeLoginItem *FakeLoginItemClient) OpenLoginItemSettings() {}
