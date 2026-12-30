// Copyright 2026 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package summary // import "github.com/wabarc/wayback/summary"

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/wabarc/wayback/config"
)

func TestXinduSummary(t *testing.T) {
	t.Setenv("WAYBACK_LLM_PROVIDER", "Xindu")
	t.Setenv("WAYBACK_LLM_APIKEY", "test-key")
	t.Setenv("WAYBACK_LLM_BASE_URL", "https://other.example/v1")
	for _, model := range []string{"", "claude-opus-5-6", "gemini-4-argon"} {
		want := model
		if want == "" {
			want = "gpt-6.3-astra"
		}
		t.Run(want, func(t *testing.T) {
			t.Setenv("WAYBACK_LLM_MODEL", model)
			opts, err := config.NewParser().ParseEnvironmentVariables()
			if err != nil {
				t.Fatal(err)
			}
			x, ok := NewSummary(opts).(*Xindu)
			if !ok {
				t.Fatal("Xindu was not selected")
			}
			calls := 0
			x.client.Transport = chatTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.String() != "https://xindu.xyz/v1/chat/completions" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.Header.Get("Authorization") != "Bearer test-key" || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected request headers")
				}
				var body chatRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Model != want || len(body.Messages) != 2 ||
					body.Messages[0] != (chatMessage{Role: "system", Content: systemPrompt}) ||
					body.Messages[1] != (chatMessage{Role: "user", Content: "article"}) {
					t.Fatalf("unexpected chat request: %+v", body)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":" summary "}}]}`)),
				}, nil
			})
			got, err := x.Summarize(" article ")
			if err != nil || got != "summary" || calls != 1 {
				t.Fatalf("got %q, %v after %d calls", got, err, calls)
			}
		})
	}
}

func TestXinduRequiresExplicitKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unrelated-key")
	t.Setenv("WAYBACK_LLM_APIKEY", "  ")
	t.Setenv("WAYBACK_LLM_PROVIDER", "")
	opts, err := config.NewParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := NewSummary(opts).(*Legacy); !ok {
		t.Fatal("an unset provider must still use the local summarizer")
	}
	client := &http.Client{Transport: chatTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected network request without a key")
		return nil, nil
	})}
	if got, err := NewXindu(client, opts).Summarize("article"); err == nil || got != "" {
		t.Fatalf("got %q, %v without a key", got, err)
	}
}

func TestGatewayDoesNotFollowRedirects(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: chatTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": {"https://other.example/v1/chat/completions"}},
			Body:       http.NoBody,
		}, nil
	})}
	x := &Xindu{client: client, apiKey: "test-key", model: "test-model"}
	if got, err := x.Summarize("article"); err == nil || got != "" || calls != 1 {
		t.Fatalf("got %q, %v after %d calls", got, err, calls)
	}
	if client.CheckRedirect != nil {
		t.Fatal("modified caller's HTTP client")
	}
}
