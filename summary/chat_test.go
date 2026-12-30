// Copyright 2026 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package summary // import "github.com/wabarc/wayback/summary"

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type chatTransport func(*http.Request) (*http.Response, error)

func (fn chatTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	return fn(r)
}

func TestGatewaySummaryResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"error object", `{"error":{"message":"private-detail"}}`, ""},
		{"error string", `{"error":"private-detail"}`, ""},
		{"error with choices", `{"error":{"code":429},"choices":[{"message":{"content":"partial"}}]}`, ""},
		{"missing choices", `{}`, ""},
		{"empty choices", `{"choices":[]}`, ""},
		{"blank content", `{"choices":[{"message":{"content":"  "}}]}`, ""},
		{"null error", `{"error":null,"choices":[{"message":{"content":" summary "}}]}`, "summary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: chatTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			for _, gateway := range []Summarizer{
				&OpenRouter{client: client, apiKey: "test-key", model: "test-model"},
				&Requesty{client: client, apiKey: "test-key", model: "test-model"},
				&Xindu{client: client, apiKey: "test-key", model: "test-model"},
			} {
				got, err := gateway.Summarize("original article")
				if got != tc.want || (err != nil) != (tc.want == "") {
					t.Errorf("%T: got %q, %v, want %q (error on empty result)", gateway, got, err, tc.want)
				}
				if err != nil && strings.Contains(err.Error(), "private-detail") {
					t.Errorf("%T: upstream error details leaked", gateway)
				}
			}
		})
	}
}
