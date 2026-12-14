package infra

type LoginItemStatusEnum int

// The values of SMAppServiceStatus of macOS, of which Linux uses only NotRegistered and Enabled.
const (
	NotRegisteredLoginItemStatusEnum    LoginItemStatusEnum = 0
	EnabledLoginItemStatusEnum          LoginItemStatusEnum = 1
	RequiresApprovalLoginItemStatusEnum LoginItemStatusEnum = 2
	NotFoundLoginItemStatusEnum         LoginItemStatusEnum = 3
	UnsupportedLoginItemStatusEnum      LoginItemStatusEnum = -1
)

type LoginItemClientInterface interface {
	GetLoginItemStatus() LoginItemStatusEnum
	SetOpenAtLogin(openAtLogin bool) error
	OpenLoginItemSettings()
}
