package httpjson

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("key"); got != "secret" {
			t.Errorf("query key = %q, want %q", got, "secret")
		}
		var in map[string]string
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("decoding request body: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"echo": in["msg"]})
	}))
	defer srv.Close()

	req, err := NewRequest(t.Context(), http.MethodPost, srv.URL, url.Values{"key": {"secret"}}, map[string]string{"msg": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Echo string }
	if err := Do(srv.Client(), req, http.StatusCreated, &out); err != nil {
		t.Fatalf("Do: %v", err)
	}
	if out.Echo != "hi" {
		t.Errorf("Echo = %q, want %q", out.Echo, "hi")
	}
}

func TestDoUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()

	req, err := NewRequest(t.Context(), http.MethodGet, srv.URL, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = Do(srv.Client(), req, http.StatusOK, nil)

	se, ok := errors.AsType[*StatusError](err)
	if !ok {
		t.Fatalf("Do error = %v, want *StatusError", err)
	}
	if se.StatusCode != http.StatusUnauthorized || se.Body != "nope" {
		t.Errorf("StatusError = %+v", se)
	}
}

func TestDoHidesURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // Every request now fails to connect.

	req, err := NewRequest(t.Context(), http.MethodGet, srv.URL+"/bot-token/x", url.Values{"api_key": {"secret"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = Do(http.DefaultClient, req, http.StatusOK, nil)
	if err == nil {
		t.Fatal("Do succeeded against a closed server")
	}
	if msg := err.Error(); strings.Contains(msg, "secret") || strings.Contains(msg, "bot-token") {
		t.Errorf("error leaks the request URL: %s", msg)
	}
}
