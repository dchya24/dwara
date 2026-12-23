// Package crypt encrypts upstream secrets at rest (AES-256-GCM) and derives
// the pepper used to hash client API keys.
package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

type Box struct {
	aead   cipher.AEAD
	pepper []byte
}

func New(secret string) (*Box, error) {
	if secret == "" {
		return nil, errors.New("crypt: empty secret")
	}
	key := sha256.Sum256([]byte("dwara-enc:" + secret))
	blk, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	pep := sha256.Sum256([]byte("dwara-pepper:" + secret))
	return &Box{aead: aead, pepper: pep[:]}, nil
}

// Seal returns nonce||ciphertext.
func (b *Box) Seal(plain []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b.aead.Seal(nonce, nonce, plain, nil)
}

func (b *Box) Open(data []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(data) < n {
		return nil, errors.New("crypt: ciphertext too short")
	}
	return b.aead.Open(nil, data[:n], data[n:], nil)
}

// HMAC returns hex-free raw HMAC-SHA256 of msg keyed with the pepper.
func (b *Box) HMAC(msg string) []byte {
	m := hmac.New(sha256.New, b.pepper)
	m.Write([]byte(msg))
	return m.Sum(nil)
}
