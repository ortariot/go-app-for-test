package main

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

const base64URLAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func TestURLShortener_Shorten(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		wantErr bool
	}{
		{"валидный HTTP URL", "http://example.com", false},
		{"валидный HTTPS URL", "https://google.com/search?q=test", false},
		{"URL с портом и параметрами", "http://localhost:8080/some/path?query=1", false},
		{"URL с фрагментом", "https://example.com/docs/page#section", false},
		{"невалидный URL", "not-a-url", true},
		{"пустая строка", "", true},
		{"URL без схемы", "example.com/long/path", true},
		{"неподдерживаемая схема ftp", "ftp://files.example.com/doc.pdf", true},
		{"URL без хоста", "http:///only/path", true},
		{"пробел в хосте", "http://exa mple.com", true},
	}

	shortener := NewURLShortener()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shortID, err := shortener.Shorten(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("ошибка = %v, ожидали ошибку = %v", err, tt.wantErr)
				return
			}

			if tt.wantErr {
				if !errors.Is(err, ErrInvalidURL) {
					t.Errorf("ожидали обёрнутую ошибку %v, получено %v", ErrInvalidURL, err)
				}
				return
			}

			if len(shortID) < 6 || len(shortID) > 8 {
				t.Errorf("короткий ID слишком короткий: %s", shortID)
			}

			original, err := shortener.GetOriginal(shortID)
			if err != nil {
				t.Fatalf("GetOriginal(%q) неожиданная ошибка: %v", shortID, err)
			}
			if original != tt.url {
				t.Errorf("GetOriginal(%q) = %q, ожидали %q", shortID, original, tt.url)
			}
		})
	}
}

func TestURLShortener_Shorten_SameURL(t *testing.T) {
	shortener := NewURLShortener()
	const original = "https://example.com/very/long/path"

	first, err := shortener.Shorten(original)
	if err != nil {
		t.Fatalf("Shorten(%q) неожиданная ошибка: %v", original, err)
	}
	second, err := shortener.Shorten(original)
	if err != nil {
		t.Fatalf("Shorten(%q) неожиданная ошибка: %v", original, err)
	}

	if first != second {
		t.Errorf("повторное сокращение должно вернуть тот же ID: %q и %q", first, second)
	}
}

func TestURLShortener_Shorten_Collision(t *testing.T) {
	shortener := NewURLShortener()

	shortener.gen = func() string { return "collid1" }
	if _, err := shortener.Shorten("https://example.com/first"); err != nil {
		t.Fatalf("Shorten неожиданная ошибка: %v", err)
	}

	calls := 0
	shortener.gen = func() string {
		calls++
		if calls == 1 {
			return "collid1"
		}
		return "uniqu1"
	}

	shortID, err := shortener.Shorten("https://example.com/second")
	if err != nil {
		t.Fatalf("Shorten вернул ошибку при коллизии: %v", err)
	}
	if shortID != "uniqu1" {
		t.Errorf("при коллизии должен быть выбран свободный ID, получено %q", shortID)
	}
	if calls != 2 {
		t.Errorf("генератор должен вызываться до получения свободного ID, вызовов: %d", calls)
	}

	stored := map[string]string{
		"collid1": "https://example.com/first",
		"uniqu1":  "https://example.com/second",
	}
	for id, want := range stored {
		got, err := shortener.GetOriginal(id)
		if err != nil {
			t.Fatalf("GetOriginal(%q): %v", id, err)
		}
		if got != want {
			t.Errorf("GetOriginal(%q) = %q, ожидали %q", id, got, want)
		}
	}
}

func TestURLShortener_GetOriginal(t *testing.T) {
	shortener := NewURLShortener()
	const original = "https://example.com/saved"
	savedID, err := shortener.Shorten(original)
	if err != nil {
		t.Fatalf("Shorten(%q) неожиданная ошибка: %v", original, err)
	}

	tests := []struct {
		name    string
		shortID string
		want    string
		wantErr bool
	}{
		{"существующий ID", savedID, original, false},
		{"несуществующий ID", "zzzzzz", "", true},
		{"пустой ID", "", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := shortener.GetOriginal(tt.shortID)
			if (err != nil) != tt.wantErr {
				t.Errorf("ошибка = %v, ожидали ошибку = %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && !errors.Is(err, ErrURLNotFound) {
				t.Errorf("ожидали обёрнутую ошибку %v, получено %v", ErrURLNotFound, err)
			}
			if got != tt.want {
				t.Errorf("GetOriginal(%q) = %q, ожидали %q", tt.shortID, got, tt.want)
			}
		})
	}
}

func TestURLShortener_Uniqueness(t *testing.T) {
	const total = 1000

	shortener := NewURLShortener()
	ids := make(map[string]string, total)

	for i := 0; i < total; i++ {
		original := fmt.Sprintf("https://example.com/page/%d", i)

		id, err := shortener.Shorten(original)
		if err != nil {
			t.Fatalf("Shorten(%q) неожиданная ошибка: %v", original, err)
		}
		if prev, dup := ids[id]; dup {
			t.Fatalf("идентификатор %q назначен сразу двум URL: %q и %q", id, prev, original)
		}
		ids[id] = original
	}

	if got := len(shortener.urls); got != total {
		t.Errorf("в хранилище %d записей, ожидали %d", got, total)
	}
}

func TestURLShortener_ConcurrentAccess(t *testing.T) {
	const goroutines = 50
	const perGoroutine = 20

	shortener := NewURLShortener()

	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				original := fmt.Sprintf("https://example.com/%d/%d", g, i)

				id, err := shortener.Shorten(original)
				if err != nil {
					errCh <- fmt.Errorf("Shorten(%q): %w", original, err)
					return
				}

				got, err := shortener.GetOriginal(id)
				if err != nil {
					errCh <- fmt.Errorf("GetOriginal(%q): %w", id, err)
					return
				}
				if got != original {
					errCh <- fmt.Errorf("GetOriginal(%q) = %q, ожидали %q", id, got, original)
					return
				}
			}
		}(g)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	if got := len(shortener.urls); got != goroutines*perGoroutine {
		t.Errorf("в хранилище %d записей, ожидали %d", got, goroutines*perGoroutine)
	}
}

func TestGenerateShortID(t *testing.T) {
	const total = 1000

	seen := make(map[string]struct{}, total)
	for i := 0; i < total; i++ {
		id := generateShortID()

		if len(id) < 6 || len(id) > 8 {
			t.Fatalf("ID должен состоять из 6-8 символов, получено %q (%d символов)", id, len(id))
		}
		for _, r := range id {
			if !strings.ContainsRune(base64URLAlphabet, r) {
				t.Fatalf("ID %q содержит символ %q вне допустимого алфавита", id, r)
			}
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("дубликат ID: %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestIsValidURL(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{"http URL", "http://example.com", true},
		{"https URL с путём и запросом", "https://google.com/search?q=test", true},
		{"localhost с портом", "http://localhost:8080/api", true},
		{"IP-хост", "https://192.168.1.1/page", true},
		{"пустая строка", "", false},
		{"без схемы", "example.com/path", false},
		{"не URL", "not-a-url", false},
		{"ftp схема", "ftp://example.com", false},
		{"mail схема", "mailto:user@example.com", false},
		{"только схема", "http://", false},
		{"схема без хоста, но с путём", "http:///path", false},
		{"пробел в хосте", "http://exa mple.com", false},
		{"сломанный URL", "://broken", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isValidURL(tt.url); got != tt.want {
				t.Errorf("isValidURL(%q) = %v, ожидали %v", tt.url, got, tt.want)
			}
		})
	}
}
