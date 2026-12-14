package tests

import (
	"testing"

	"github.com/davidh16/fidi/infra"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSealPassword = "correct horse battery staple"

func TestSealWithPassword_Success_WhenSealedBytesAreOpened(t *testing.T) {
	sealedBytes, err := infra.NewPasswordSealClient().SealWithPassword([]byte(`{"settings":"secret"}`), testSealPassword)
	require.NoError(t, err)
	assert.NotContains(t, string(sealedBytes), "secret")

	openedBytes, err := infra.NewPasswordSealClient().OpenWithPassword(sealedBytes, testSealPassword)
	require.NoError(t, err)

	assert.Equal(t, `{"settings":"secret"}`, string(openedBytes))
}

func TestOpenWithPassword_Failure_WhenPasswordIsWrong(t *testing.T) {
	sealedBytes, err := infra.NewPasswordSealClient().SealWithPassword([]byte("settings"), testSealPassword)
	require.NoError(t, err)

	_, err = infra.NewPasswordSealClient().OpenWithPassword(sealedBytes, "wrong password")
	assert.ErrorIs(t, err, infra.ErrWrongPasswordOrDamagedSeal)
}

func TestOpenWithPassword_Failure_WhenAnyByteChanged(t *testing.T) {
	sealedBytes, err := infra.NewPasswordSealClient().SealWithPassword([]byte("settings"), testSealPassword)
	require.NoError(t, err)

	for _, changedByteIndex := range []int{len("FIDI-SEALED-1\n"), len(sealedBytes) - 1} {
		changedSealedBytes := append([]byte{}, sealedBytes...)
		changedSealedBytes[changedByteIndex] ^= 1

		_, err := infra.NewPasswordSealClient().OpenWithPassword(changedSealedBytes, testSealPassword)
		assert.ErrorIs(t, err, infra.ErrWrongPasswordOrDamagedSeal)
	}
}

func TestOpenWithPassword_Failure_WhenFileIsNotSealed(t *testing.T) {
	_, err := infra.NewPasswordSealClient().OpenWithPassword([]byte("LINEAR_CLAUDE_CLIENT_ID=abc\n"), testSealPassword)
	assert.ErrorIs(t, err, infra.ErrNotSealedWithPassword)

	_, err = infra.NewPasswordSealClient().OpenWithPassword([]byte("FIDI-SEALED-1\nshort"), testSealPassword)
	assert.ErrorIs(t, err, infra.ErrWrongPasswordOrDamagedSeal)
}

func TestGenerateSealPassword_Success_WhenPasswordsAreMade(t *testing.T) {
	firstPassword, err := infra.NewPasswordSealClient().GenerateSealPassword()
	require.NoError(t, err)

	secondPassword, err := infra.NewPasswordSealClient().GenerateSealPassword()
	require.NoError(t, err)

	assert.Regexp(t, `^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){4}$`, firstPassword)
	assert.NotEqual(t, firstPassword, secondPassword)
}

func TestOpenWithPassword_Success_WhenPasswordCaseAndSeparatorsDiffer(t *testing.T) {
	sealedBytes, err := infra.NewPasswordSealClient().SealWithPassword([]byte("settings"), "7QK2-M9XD-4HBN-T0RW-E5ZC")
	require.NoError(t, err)

	openedBytes, err := infra.NewPasswordSealClient().OpenWithPassword(sealedBytes, " 7qk2 m9xd4hbn-t0rw-e5zc\n")
	require.NoError(t, err)

	assert.Equal(t, "settings", string(openedBytes))
}
