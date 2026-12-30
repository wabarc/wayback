// Copyright 2026 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package summary // import "github.com/wabarc/wayback/summary"

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const systemPrompt = `You are a digital archivist and information synthesizer, your expertise lies in distilling "noise" from legacy web data into high-signal summaries.

Rules:
- Summary point must be anchored by specific verbatim quotes
- Ignore UI elements (navbars, footers) and focus on the core content
- Be objective, clinical, and precise. Strip away marketing fluff to reveal the underlying data
- Summary must be in the same language as the source content
- Do NOT repeat ideas from previous snapshots unless conditions have materially changed

FORMATTING RULES (STRICT):
- STRICTOR PROHIBITION: Do not use Markdown bolding (**text**)
- Use ONLY plain text without any formatting
- Use simple line breaks to separate points
- Do NOT use headers or bold labels

The output should be a maximum of 280 plain paragraphs.`

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatContent struct {
	Type string
	Text string
}

type chatChoice struct {
	Message  chatMessage   `json:"message,omitempty"`
	Role     string        `json:"role"`
	Contents []chatContent `json:"content"`
}

type chatResponse struct {
	Error   *json.RawMessage `json:"error,omitempty"`
	Message chatChoice       `json:"message,omitempty"`
	ID      string           `json:"id"`
	Choices []chatChoice     `json:"choices,omitempty"`
}

// summarizeChat sends one article to a fixed OpenAI-compatible gateway.
func summarizeChat(c *http.Client, provider, endpoint, key, model, s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("text not found")
	}

	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("%s: missing WAYBACK_LLM_APIKEY", provider)
	}

	body := chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt}, // nolint: goconst
			{Role: "user", Content: s},              // nolint: goconst
		},
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to marshal json: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(buf))
	if err != nil {
		return "", fmt.Errorf("failed to make request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	// A redirect could replay both the article and the credential to another endpoint.
	client := *c
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()

	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%s api error: status %d", provider, res.StatusCode)
	}

	var cr chatResponse
	if err := json.NewDecoder(res.Body).Decode(&cr); err != nil {
		return "", fmt.Errorf("failed to decode body: %v", err)
	}

	// Some gateways report failures in a 200 response. Never log the upstream
	// message: it may include parts of the request or account information.
	if cr.Error != nil {
		return "", fmt.Errorf("%s: provider returned an error", provider)
	}
	if len(cr.Choices) == 0 || strings.TrimSpace(cr.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("%s api error: missing summary", provider)
	}

	return strings.TrimSpace(cr.Choices[0].Message.Content), nil
}
