package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	newApp().ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s returned %d", path, response.Code)
	}
	return response
}

func body(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestServiceInformation(t *testing.T) {
	want := map[string]any{"status": "Hello, Ubuntu!", "service": "go-sample"}
	if got := body(t, get(t, "/")); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %v, want %v", got, want)
	}
}

func TestHealth(t *testing.T) {
	want := map[string]any{"status": "healthy"}
	if got := body(t, get(t, "/health")); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %v, want %v", got, want)
	}
}

func TestGreeting(t *testing.T) {
	got := body(t, get(t, "/api/greeting?name=ada"))
	if got["content"] != "Hello, Ada!" || got["id"].(float64) < 1 {
		t.Fatalf("unexpected greeting: %v", got)
	}
}

func TestBlankGreeting(t *testing.T) {
	if got := body(t, get(t, "/api/greeting?name=%20%20")); got["content"] != "Hello, World!" {
		t.Fatalf("unexpected greeting: %v", got)
	}
}

func TestDefaultGreeting(t *testing.T) {
	if got := formatGreeting(""); got != "Hello, World!" {
		t.Fatalf("greeting = %q", got)
	}
}
