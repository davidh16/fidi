package bridge_data

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
)

const (
	computerIdSettingName   = "FIDI_COMPUTER_ID"
	computerNameSettingName = "FIDI_COMPUTER_NAME"
)

// The relay accepts a computer name of at most this many characters.
const maxComputerNameLength = 40

// The computer name when the hostname gives no letter or digit.
const fallbackComputerName = "computer"

// ComputerIdentity names this computer in the relay. The relay refuses a second computer with the same name.
type ComputerIdentity struct {
	// ComputerId is random, and does not change after the first start. An export must not copy it.
	ComputerId string
	// ComputerName is also the name of the label of this computer in Linear.
	ComputerName string
}

// LoadComputerIdentity returns the ID and the name of this computer.
// At the first start, it makes a random ID and a name from the hostname, and saves them in the settings file.
func LoadComputerIdentity() (*ComputerIdentity, error) {
	computerIdentity := &ComputerIdentity{
		ComputerId:   os.Getenv(computerIdSettingName),
		ComputerName: os.Getenv(computerNameSettingName),
	}

	if computerIdentity.ComputerId != "" && computerIdentity.ComputerName != "" {
		return computerIdentity, nil
	}

	if computerIdentity.ComputerId == "" {
		computerIdentity.ComputerId = uuid.NewString()
	}

	if computerIdentity.ComputerName == "" {
		// A hostname that cannot be read gives the fallback name.
		hostname, _ := os.Hostname()
		computerIdentity.ComputerName = ComputerNameFromHostname(hostname)
	}

	if err := SaveBridgeSettings(map[string]string{
		computerIdSettingName:   computerIdentity.ComputerId,
		computerNameSettingName: computerIdentity.ComputerName,
	}); err != nil {
		return nil, fmt.Errorf("save the identity of this computer: %w", err)
	}

	os.Setenv(computerIdSettingName, computerIdentity.ComputerId)
	os.Setenv(computerNameSettingName, computerIdentity.ComputerName)

	return computerIdentity, nil
}

// ComputerNameFromHostname makes a name that the relay and Linear accept: lowercase letters, digits and single dashes.
// "Davids-MacBook-Pro.local" gives "davids-macbook-pro".
func ComputerNameFromHostname(hostname string) string {
	hostnameFirstPart, _, _ := strings.Cut(hostname, ".")

	var computerNameBuilder strings.Builder
	lastCharacterIsDash := true

	for _, hostnameCharacter := range strings.ToLower(hostnameFirstPart) {
		characterIsKept := (hostnameCharacter >= 'a' && hostnameCharacter <= 'z') || (hostnameCharacter >= '0' && hostnameCharacter <= '9')

		if characterIsKept {
			computerNameBuilder.WriteRune(hostnameCharacter)
			lastCharacterIsDash = false

			continue
		}

		if !lastCharacterIsDash {
			computerNameBuilder.WriteRune('-')
			lastCharacterIsDash = true
		}
	}

	computerName := computerNameBuilder.String()
	if len(computerName) > maxComputerNameLength {
		computerName = computerName[:maxComputerNameLength]
	}

	computerName = strings.Trim(computerName, "-")
	if computerName == "" {
		return fallbackComputerName
	}

	return computerName
}

// ForgetComputerId removes the ID of this computer. LoadComputerIdentity then makes a new ID. The name stays.
func ForgetComputerId() error {
	if err := SaveBridgeSettings(map[string]string{computerIdSettingName: ""}); err != nil {
		return fmt.Errorf("remove the ID of this computer: %w", err)
	}

	os.Setenv(computerIdSettingName, "")

	return nil
}
