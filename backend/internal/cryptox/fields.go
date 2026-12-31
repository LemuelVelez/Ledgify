package cryptox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"
)

// Seal stores the random GCM nonce followed by the authenticated ciphertext.
// Associated data binds the ciphertext to the owning record and field.
func Seal(key []byte, plaintext, associatedData string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil { return nil, err }
	gcm, err := cipher.NewGCM(block)
	if err != nil { return nil, err }
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil { return nil, err }
	return gcm.Seal(nonce, nonce, []byte(plaintext), []byte(associatedData)), nil
}

func Open(key, encrypted []byte, associatedData string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil { return "", err }
	gcm, err := cipher.NewGCM(block)
	if err != nil { return "", err }
	if len(encrypted) < gcm.NonceSize()+gcm.Overhead() { return "", errors.New("invalid encrypted field") }
	plaintext, err := gcm.Open(nil, encrypted[:gcm.NonceSize()], encrypted[gcm.NonceSize():], []byte(associatedData))
	return string(plaintext), err
}

func Lookup(key []byte, domain, value string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(domain))
	mac.Write([]byte{0})
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
var localMobile = regexp.MustCompile(`^09[0-9]{9}$`)

func NormalizePhone(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" { return "", nil }
	if localMobile.MatchString(value) { value = "+63" + value[1:] }
	if !e164.MatchString(value) { return "", errors.New("phone must be E.164 or a Philippine mobile number") }
	return value, nil
}
