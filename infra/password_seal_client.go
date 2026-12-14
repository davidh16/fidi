package infra

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/crypto/argon2"
)

// The Argon2id settings that turn a password into a key, which change only with a new header version.
const (
	passwordSealArgonPasses      = 3
	passwordSealArgonMemoryKiB   = 64 * 1024
	passwordSealArgonThreadCount = 4
	passwordSealKeyBytes         = 32
	passwordSealSaltBytes        = 16
)

// A generated seal password has sealPasswordGroupCount groups of sealPasswordGroupLength characters from sealPasswordAlphabet, with dashes between the groups.
const (
	sealPasswordAlphabet    = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	sealPasswordGroupCount  = 5
	sealPasswordGroupLength = 4
)

// ErrWrongPasswordOrDamagedSeal is the answer of OpenWithPassword when the password is wrong, or when the sealed bytes changed.
var ErrWrongPasswordOrDamagedSeal = errors.New("the password is wrong, or the file is damaged")

// ErrNotSealedWithPassword is the answer of OpenWithPassword for bytes that SealWithPassword did not make.
var ErrNotSealedWithPassword = errors.New("the file is not a sealed Fidi file")

// A sealed file starts with this text, in which the digit is the version of the format.
var passwordSealHeader = []byte("FIDI-SEALED-1\n")

type PasswordSealClientInterface interface {
	// GenerateSealPassword returns a random password for SealWithPassword, for example "7QK2-M9XD-4HBN-T0RW-E5ZC".
	GenerateSealPassword() (string, error)
	// SealWithPassword encrypts plainBytes with a key from password, with AES-256-GCM.
	SealWithPassword(plainBytes []byte, password string) ([]byte, error)
	// OpenWithPassword decrypts the bytes that SealWithPassword made.
	OpenWithPassword(sealedBytes []byte, password string) ([]byte, error)
}

// PasswordSealClient encrypts and decrypts the settings transfer files.
type PasswordSealClient struct{}

func NewPasswordSealClient() *PasswordSealClient {
	return &PasswordSealClient{}
}

func (passwordSealClient *PasswordSealClient) GenerateSealPassword() (string, error) {
	passwordGroups := make([]string, sealPasswordGroupCount)

	for groupIndex := range passwordGroups {
		randomGroupBytes := make([]byte, sealPasswordGroupLength)
		if _, err := rand.Read(randomGroupBytes); err != nil {
			return "", fmt.Errorf("make a random password: %w", err)
		}

		for characterIndex, randomByte := range randomGroupBytes {
			randomGroupBytes[characterIndex] = sealPasswordAlphabet[int(randomByte)%len(sealPasswordAlphabet)]
		}

		passwordGroups[groupIndex] = string(randomGroupBytes)
	}

	return strings.Join(passwordGroups, "-"), nil
}

// SealWithPassword ignores the case, the dashes and the spaces of the password, and returns the header, the salt, the nonce and the encrypted bytes.
func (passwordSealClient *PasswordSealClient) SealWithPassword(plainBytes []byte, password string) ([]byte, error) {
	passwordSalt := make([]byte, passwordSealSaltBytes)
	if _, err := rand.Read(passwordSalt); err != nil {
		return nil, fmt.Errorf("make a random salt: %w", err)
	}

	sealCipher, err := newPasswordSealCipher(password, passwordSalt)
	if err != nil {
		return nil, err
	}

	sealNonce := make([]byte, sealCipher.NonceSize())
	if _, err := rand.Read(sealNonce); err != nil {
		return nil, fmt.Errorf("make a random nonce: %w", err)
	}

	sealedPrefix := bytes.Join([][]byte{passwordSealHeader, passwordSalt, sealNonce}, nil)

	// The prefix is authenticated data.
	return sealCipher.Seal(sealedPrefix, sealNonce, plainBytes, sealedPrefix), nil
}

func (passwordSealClient *PasswordSealClient) OpenWithPassword(sealedBytes []byte, password string) ([]byte, error) {
	if !bytes.HasPrefix(sealedBytes, passwordSealHeader) {
		return nil, ErrNotSealedWithPassword
	}

	passwordSalt := sealedBytes[len(passwordSealHeader):min(len(sealedBytes), len(passwordSealHeader)+passwordSealSaltBytes)]
	if len(passwordSalt) < passwordSealSaltBytes {
		return nil, ErrWrongPasswordOrDamagedSeal
	}

	sealCipher, err := newPasswordSealCipher(password, passwordSalt)
	if err != nil {
		return nil, err
	}

	sealedPrefixBytes := len(passwordSealHeader) + passwordSealSaltBytes + sealCipher.NonceSize()
	if len(sealedBytes) < sealedPrefixBytes+sealCipher.Overhead() {
		return nil, ErrWrongPasswordOrDamagedSeal
	}

	sealedPrefix := sealedBytes[:sealedPrefixBytes]
	sealNonce := sealedBytes[sealedPrefixBytes-sealCipher.NonceSize() : sealedPrefixBytes]

	plainBytes, err := sealCipher.Open(
		nil,
		sealNonce,
		sealedBytes[sealedPrefixBytes:],
		sealedPrefix,
	)
	if err != nil {
		return nil, ErrWrongPasswordOrDamagedSeal
	}

	return plainBytes, nil
}

func newPasswordSealCipher(password string, passwordSalt []byte) (cipher.AEAD, error) {
	canonicalPassword := strings.Map(func(passwordRune rune) rune {
		if passwordRune == '-' || unicode.IsSpace(passwordRune) {
			return -1
		}

		return passwordRune
	}, strings.ToUpper(password))

	sealKey := argon2.IDKey(
		[]byte(canonicalPassword),
		passwordSalt,
		passwordSealArgonPasses,
		passwordSealArgonMemoryKiB,
		passwordSealArgonThreadCount,
		passwordSealKeyBytes,
	)

	blockCipher, err := aes.NewCipher(sealKey)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCM(blockCipher)
}
