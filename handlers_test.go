package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShortenHandler(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		body       string
		wantStatus int
	}{
		{"успешное сокращение", http.MethodPost, `{"url": "https://example.com/long/path"}`, http.StatusCreated},
		{"некорректный JSON", http.MethodPost, `{"url": "https://example`, http.StatusBadRequest},
		{"пустое тело запроса", http.MethodPost, ``, http.StatusBadRequest},
		{"JSON без поля url", http.MethodPost, `{"other": "value"}`, http.StatusBadRequest},
		{"пустой URL", http.MethodPost, `{"url": ""}`, http.StatusBadRequest},
		{"невалидный URL", http.MethodPost, `{"url": "not-a-url"}`, http.StatusBadRequest},
		{"GET вместо POST", http.MethodGet, `{"url": "https://example.com"}`, http.StatusMethodNotAllowed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shortener := NewURLShortener()
			handler := shortenHandler(shortener)

			req := httptest.NewRequest(tt.method, "/shorten", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()

			if res.StatusCode != tt.wantStatus {
				t.Errorf("статус = %d, ожидали %d", res.StatusCode, tt.wantStatus)
				return
			}

			if got := res.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q, ожидали %q", got, "application/json; charset=utf-8")
			}

			if res.StatusCode >= 400 {
				var apiErr apiError
				if err := json.NewDecoder(res.Body).Decode(&apiErr); err != nil {
					t.Fatalf("ответ не является валидным JSON: %v", err)
				}
				if apiErr.Error == "" {
					t.Error("в ответе на ошибку отсутствует описание (поле error)")
				}
			}

			if res.StatusCode == http.StatusMethodNotAllowed {
				if allow := res.Header.Get("Allow"); allow != http.MethodPost {
					t.Errorf("Allow = %q, ожидали %q", allow, http.MethodPost)
				}
			}
		})
	}
}

func TestShortenHandler_Success(t *testing.T) {
	shortener := NewURLShortener()
	handler := shortenHandler(shortener)

	const original = "https://example.com/long/path"
	req := httptest.NewRequest(http.MethodPost, "/shorten",
		strings.NewReader(`{"url": "`+original+`"}`))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	if res.StatusCode != http.StatusCreated {
		t.Fatalf("статус = %d, ожидали %d", res.StatusCode, http.StatusCreated)
	}

	var resp shortenResponse
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		t.Fatalf("не удалось декодировать ответ: %v", err)
	}
	if resp.OriginalURL != original {
		t.Errorf("original_url = %q, ожидали %q", resp.OriginalURL, original)
	}
	if len(resp.ShortURL) < 6 || len(resp.ShortURL) > 8 {
		t.Errorf("short_url должен состоять из 6-8 символов, получено %q", resp.ShortURL)
	}

	got, err := shortener.GetOriginal(resp.ShortURL)
	if err != nil {
		t.Fatalf("GetOriginal(%q): %v", resp.ShortURL, err)
	}
	if got != original {
		t.Errorf("GetOriginal(%q) = %q, ожидали %q", resp.ShortURL, got, original)
	}
}

func TestRedirectHandler(t *testing.T) {
	shortener := NewURLShortener()
	const target = "https://example.com/target/page"
	shortID, err := shortener.Shorten(target)
	if err != nil {
		t.Fatalf("Shorten(%q) неожиданная ошибка: %v", target, err)
	}

	tests := []struct {
		name         string
		method       string
		path         string
		wantStatus   int
		wantLocation string
	}{
		{"редирект по существующему ID", http.MethodGet, "/" + shortID, http.StatusFound, target},
		{"HEAD-запрос по существующему ID", http.MethodHead, "/" + shortID, http.StatusFound, target},
		{"несуществующий ID", http.MethodGet, "/nope00", http.StatusNotFound, ""},
		{"пустой идентификатор", http.MethodGet, "/", http.StatusNotFound, ""},
		{"путь из нескольких сегментов", http.MethodGet, "/some/other/path", http.StatusNotFound, ""},
		{"POST не поддерживается", http.MethodPost, "/" + shortID, http.StatusMethodNotAllowed, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := redirectHandler(shortener)

			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			res := rec.Result()
			defer res.Body.Close()

			if res.StatusCode != tt.wantStatus {
				t.Errorf("статус = %d, ожидали %d", res.StatusCode, tt.wantStatus)
			}
			if got := res.Header.Get("Location"); got != tt.wantLocation {
				t.Errorf("Location = %q, ожидали %q", got, tt.wantLocation)
			}
		})
	}
}

func TestRouter_ShortenThenRedirect(t *testing.T) {
	shortener := NewURLShortener()
	server := httptest.NewServer(newRouter(shortener))
	defer server.Close()

	client := server.Client()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}

	const original = "https://example.com/router/flow"

	resp, err := client.Post(server.URL+"/shorten", "application/json",
		strings.NewReader(`{"url": "`+original+`"}`))
	if err != nil {
		t.Fatalf("POST /shorten: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /shorten: статус = %d, ожидали %d", resp.StatusCode, http.StatusCreated)
	}

	var created shortenResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("не удалось декодировать ответ POST /shorten: %v", err)
	}
	if created.OriginalURL != original {
		t.Errorf("original_url = %q, ожидали %q", created.OriginalURL, original)
	}

	redirect, err := client.Get(server.URL + "/" + created.ShortURL)
	if err != nil {
		t.Fatalf("GET /%s: %v", created.ShortURL, err)
	}
	defer redirect.Body.Close()

	if redirect.StatusCode != http.StatusFound {
		t.Errorf("GET /%s: статус = %d, ожидали %d (302 Found)",
			created.ShortURL, redirect.StatusCode, http.StatusFound)
	}
	if got := redirect.Header.Get("Location"); got != original {
		t.Errorf("Location = %q, ожидали %q", got, original)
	}
}

func TestRouter(t *testing.T) {
	shortener := NewURLShortener()
	savedID, err := shortener.Shorten("https://example.com/router/target")
	if err != nil {
		t.Fatalf("Shorten неожиданная ошибка: %v", err)
	}

	server := httptest.NewServer(newRouter(shortener))
	defer server.Close()

	client := server.Client()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}

	tests := []struct {
		name         string
		method       string
		path         string
		body         string
		wantStatus   int
		wantLocation string
	}{
		{"POST /shorten с корректным URL", http.MethodPost, "/shorten",
			`{"url": "https://example.com/a"}`, http.StatusCreated, ""},
		{"POST /shorten с некорректным JSON", http.MethodPost, "/shorten",
			`{invalid`, http.StatusBadRequest, ""},
		{"GET /shorten — неверный метод", http.MethodGet, "/shorten", "", http.StatusMethodNotAllowed, ""},
		{"GET по сохранённому ID", http.MethodGet, "/" + savedID, "",
			http.StatusFound, "https://example.com/router/target"},
		{"GET по несуществующему ID", http.MethodGet, "/missing", "", http.StatusNotFound, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}

			req, err := http.NewRequest(tt.method, server.URL+tt.path, body)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v", tt.method, tt.path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != tt.wantStatus {
				t.Errorf("статус = %d, ожидали %d", resp.StatusCode, tt.wantStatus)
			}
			if got := resp.Header.Get("Location"); got != tt.wantLocation {
				t.Errorf("Location = %q, ожидали %q", got, tt.wantLocation)
			}
		})
	}
}

type errWriter struct{}

func (errWriter) Header() http.Header { return http.Header{} }
func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("соединение оборвано")
}
func (errWriter) WriteHeader(status int) {}

func TestWriteJSON_WriteError(t *testing.T) {
	orig := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(orig)

	writeJSON(errWriter{}, http.StatusOK, shortenResponse{
		ShortURL:    "abcdef",
		OriginalURL: "https://example.com",
	})
}
