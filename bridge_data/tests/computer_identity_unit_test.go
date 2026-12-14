package tests

import (
	"testing"

	"github.com/davidh16/fidi/bridge_data"

	"github.com/stretchr/testify/assert"
)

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
