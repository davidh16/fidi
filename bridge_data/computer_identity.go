package bridge_data

import "strings"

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
