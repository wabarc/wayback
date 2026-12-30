// Copyright 2026 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package summary // import "github.com/wabarc/wayback/summary"

import (
	"net/http"

	"github.com/wabarc/wayback/config"
	"github.com/wabarc/wayback/ingress"
)

// Interface guard
var _ Summarizer = (*OpenRouter)(nil)

// OpenRouter represents a text summarization client for OpenRouter LLM service.
type OpenRouter struct {
	client *http.Client
	apiKey string
	model  string
}

// NewOpenRouter creates a `OpenRouter` instance with the specified `http.Client` and options.
// If the `http.Client` instance is `nil`, the default client is used. This function returns a pointer
// to the newly created `OpenRouter` instance and an error, if any.
func NewOpenRouter(c *http.Client, opts *config.Options) *OpenRouter {
	if c == nil {
		c = ingress.Client()
	}
	model := opts.LLMModel()
	if model == "" {
		model = "openrouter/auto"
	}

	return &OpenRouter{
		client: c,
		apiKey: opts.LLMApiKey(),
		model:  model,
	}
}

// Summarize generates a summary of the input text using OpenRouter's AI models.
// Returns the generated summary as a string and an error, if any.
func (or *OpenRouter) Summarize(s string) (string, error) {
	const endpoint = "https://openrouter.ai/api/v1/chat/completions"
	return summarizeChat(or.client, "openrouter", endpoint, or.apiKey, or.model, s)
}
