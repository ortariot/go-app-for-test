package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
)

const serverAddr = ":8080"

type shortenRequest struct {
	URL string `json:"url"`
}

type shortenResponse struct {
	ShortURL    string `json:"short_url"`
	OriginalURL string `json:"original_url"`
}

type apiError struct {
	Error string `json:"error"`
}

func shortenHandler(shortener *URLShortener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "метод не поддерживается, используйте POST"})
			return
		}

		var req shortenRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "некорректный JSON"})
			return
		}

		shortID, err := shortener.Shorten(req.URL)
		if err != nil {
			if errors.Is(err, ErrInvalidURL) {
				writeJSON(w, http.StatusBadRequest, apiError{Error: "невалидный URL: адрес должен быть корректным http/https URL"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "внутренняя ошибка сервера"})
			return
		}

		writeJSON(w, http.StatusCreated, shortenResponse{
			ShortURL:    shortID,
			OriginalURL: req.URL,
		})
	}
}

func redirectHandler(shortener *URLShortener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "метод не поддерживается, используйте GET"})
			return
		}

		shortID := strings.TrimPrefix(r.URL.Path, "/")
		if shortID == "" || strings.Contains(shortID, "/") {
			http.NotFound(w, r)
			return
		}

		originalURL, err := shortener.GetOriginal(shortID)
		if err != nil {
			if errors.Is(err, ErrURLNotFound) {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "внутренняя ошибка сервера"})
			return
		}

		http.Redirect(w, r, originalURL, http.StatusFound)
	}
}

func newRouter(shortener *URLShortener) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/shorten", shortenHandler(shortener))
	mux.HandleFunc("/", redirectHandler(shortener))
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("не удалось записать JSON-ответ: %v", err)
	}
}

func main() {
	shortener := NewURLShortener()

	log.Printf("URL shortener запущен, сервер слушает на %s", serverAddr)
	if err := http.ListenAndServe(serverAddr, newRouter(shortener)); err != nil {
		log.Fatalf("ошибка запуска сервера: %v", err)
	}
}
