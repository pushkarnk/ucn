package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/gorilla/mux"
)

var greetingID atomic.Uint64

func newApp() http.Handler {
	router := mux.NewRouter()
	router.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"status": "Hello, Ubuntu!", "service": "go-sample"})
	}).Methods(http.MethodGet)
	router.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]string{"status": "healthy"})
	}).Methods(http.MethodGet)
	router.HandleFunc("/api/greeting", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id":      greetingID.Add(1),
			"content": formatGreeting(r.URL.Query().Get("name")),
		})
	}).Methods(http.MethodGet)
	return router
}

func formatGreeting(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "World"
	}
	runes := []rune(name)
	runes[0] = unicode.ToUpper(runes[0])
	return "Hello, " + string(runes) + "!"
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
