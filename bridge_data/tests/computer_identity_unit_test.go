package tests

import (
	"testing"

	"github.com/davidh16/fidi/bridge_data"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadComputerIdentity_Success_WhenFirstStartSavesIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("FIDI_COMPUTER_ID", "")
	t.Setenv("FIDI_COMPUTER_NAME", "")

	firstComputerIdentity, err := bridge_data.LoadComputerIdentity()
	require.NoError(t, err)

	secondComputerIdentity, err := bridge_data.LoadComputerIdentity()
	require.NoError(t, err)

	bridgeSettingsFilePath, err := bridge_data.BridgeSettingsFilePath()
	require.NoError(t, err)

	savedSettingValuesByName, err := godotenv.Read(bridgeSettingsFilePath)
	require.NoError(t, err)

	assert.Len(t, firstComputerIdentity.ComputerId, 36)
	assert.NotEmpty(t, firstComputerIdentity.ComputerName)
	assert.Equal(t, firstComputerIdentity, secondComputerIdentity)
	assert.Equal(t, firstComputerIdentity.ComputerId, savedSettingValuesByName["FIDI_COMPUTER_ID"])
	assert.Equal(t, firstComputerIdentity.ComputerName, savedSettingValuesByName["FIDI_COMPUTER_NAME"])
}

func TestLoadComputerIdentity_Success_WhenIdentityIsSet(t *testing.T) {
	t.Setenv("FIDI_COMPUTER_ID", "computer-mac")
	t.Setenv("FIDI_COMPUTER_NAME", "mac")

	computerIdentity, err := bridge_data.LoadComputerIdentity()
	require.NoError(t, err)

	expectedComputerIdentity := &bridge_data.ComputerIdentity{
		ComputerId:   "computer-mac",
		ComputerName: "mac",
	}

	assert.Equal(t, expectedComputerIdentity, computerIdentity)
}

func TestComputerNameFromHostname_Success_WhenHostnameHasOtherCharacters(t *testing.T) {
	computerNamesByHostname := map[string]string{
		"Davids-MacBook-Pro.local": "davids-macbook-pro",
		"linux test box":           "linux-test-box",
		"--Ubuntu__2404--":         "ubuntu-2404",
		"ČĆŽ":                      "computer",
		"":                         "computer",
		"a123456789b123456789c123456789d123456789e1234": "a123456789b123456789c123456789d123456789",
	}

	for hostname, expectedComputerName := range computerNamesByHostname {
		assert.Equal(t, expectedComputerName, bridge_data.ComputerNameFromHostname(hostname), hostname)
	}
}
