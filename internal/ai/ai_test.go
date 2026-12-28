package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fjacquet/talent/internal/ai"
)

// A false service: no test ever calls a real one.
func server(t *testing.T, answer func(w http.ResponseWriter, body string)) *ai.Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s %s %s", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		answer(w, string(body))
	}))
	t.Cleanup(s.Close)
	return ai.New(s.URL+"/v1/", "m", "k")
}

func say(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
}

func TestSuggest(t *testing.T) {
	var sent struct {
		Model    string
		Messages []struct{ Role, Content string }
	}
	c := server(t, func(w http.ResponseWriter, body string) {
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Error(err)
		}
		say(w, "Sure:\n```json\n{\"0\": \"Food\", \"1\": \"Car\", \"x\": \"Food\"}\n```")
	})
	got, err := c.Suggest(context.Background(), []string{"Food", "Car"}, []string{"Some Shop", "A \"Garage\""})
	if err != nil || len(got) != 2 || got[0] != "Food" || got[1] != "Car" {
		t.Fatal(got, err)
	}
	asked := sent.Messages[0].Content
	if sent.Model != "m" || len(sent.Messages) != 1 || !strings.Contains(asked, `["Food","Car"]`) ||
		!strings.Contains(asked, `{"0":"Some Shop","1":"A \"Garage\""}`) {
		t.Fatalf("%+v", sent)
	}
}

func TestSuggestFails(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter, string){
		"refused":   func(w http.ResponseWriter, _ string) { http.Error(w, "secret words", http.StatusUnauthorized) },
		"not json":  func(w http.ResponseWriter, _ string) { io.WriteString(w, "<html>") },
		"no object": func(w http.ResponseWriter, _ string) { say(w, "I cannot") },
		"too large": func(w http.ResponseWriter, _ string) { say(w, `{"0":"`+strings.Repeat("a", 1<<17)+`"}`) },
	} {
		_, err := server(t, answer).Suggest(context.Background(), []string{"Food"}, []string{"Shop"})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A redirect would carry the question elsewhere: the other server hears nothing.
func TestSuggestFollowsNoRedirect(t *testing.T) {
	var heard atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		heard.Add(1)
		say(w, `{"0":"Food"}`)
	}))
	t.Cleanup(other.Close)
	c := server(t, func(w http.ResponseWriter, _ string) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	if _, err := c.Suggest(context.Background(), []string{"Food"}, []string{"Shop"}); err == nil || heard.Load() != 0 {
		t.Fatal(err, heard.Load())
	}
}
