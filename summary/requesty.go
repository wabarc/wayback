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
var _ Summarizer = (*Requesty)(nil)

// Requesty represents a text summarization client for Requesty LLM service.
type Requesty struct {
	client *http.Client
	apiKey string
	model  string
}

// NewRequesty creates a `Requesty` instance with the specified `http.Client` and options.
// If the `http.Client` instance is `nil`, the default client is used. This function returns a pointer
// to the newly created `Requesty` instance and an error, if any.
func NewRequesty(c *http.Client, opts *config.Options) *Requesty {
	if c == nil {
		c = ingress.Client()
	}
	model := opts.LLMModel()
	if model == "" {
		model = "openai/gpt-4o-mini"
	}

	return &Requesty{
		client: c,
		apiKey: opts.LLMApiKey(),
		model:  model,
	}
}

// Summarize generates a summary of the input text using Requesty's AI models.
// Returns the generated summary as a string and an error, if any.
func (rq *Requesty) Summarize(s string) (string, error) {
	const endpoint = "https://router.requesty.ai/v1/chat/completions"
	return summarizeChat(rq.client, "requesty", endpoint, rq.apiKey, rq.model, s)
}
