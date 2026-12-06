package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

var (
	ErrInvalidURL  = errors.New("невалидный URL")
	ErrURLNotFound = errors.New("короткий идентификатор не найден")
)

const shortIDBytes = 6

type URLShortener struct {
	urls map[string]string

	gen func() string

	mu sync.RWMutex
}

func NewURLShortener() *URLShortener {
	return &URLShortener{
		urls: make(map[string]string),
		gen:  generateShortID,
	}
}

func (us *URLShortener) Shorten(originalURL string) (string, error) {
	if !isValidURL(originalURL) {
		return "", fmt.Errorf("%w: %q", ErrInvalidURL, originalURL)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	for id, existing := range us.urls {
		if existing == originalURL {
			return id, nil
		}
	}

	for {
		id := us.gen()
		if _, exists := us.urls[id]; !exists {
			us.urls[id] = originalURL
			return id, nil
		}
	}
}

func (us *URLShortener) GetOriginal(shortID string) (string, error) {
	us.mu.RLock()
	defer us.mu.RUnlock()

	originalURL, ok := us.urls[shortID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrURLNotFound, shortID)
	}
	return originalURL, nil
}

func generateShortID() string {
	buf := make([]byte, shortIDBytes)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func isValidURL(str string) bool {
	u, err := url.Parse(str)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" {
		return false
	}

	return !strings.ContainsAny(u.Host, " \t\r\n")
}
