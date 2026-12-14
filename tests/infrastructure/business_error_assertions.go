//go:build integration

package infrastructure

import (
	"testing"

	"github.com/davidh16/fidi/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// RequireBusinessStatus fails the test when err is not a business error with expectedStatus.
func RequireBusinessStatus(t *testing.T, err error, expectedStatus int) {
	t.Helper()

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, expectedStatus, businessError.Status)
}

// RequireBusinessCategory fails the test when err is not a business error with expectedCategory.
func RequireBusinessCategory(t *testing.T, err error, expectedCategory string) {
	t.Helper()

	var businessError *services.BusinessError
	require.ErrorAs(t, err, &businessError)
	assert.Equal(t, expectedCategory, businessError.ErrorCategory)
}
