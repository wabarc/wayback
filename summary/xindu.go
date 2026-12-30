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
var _ Summarizer = (*Xindu)(nil)

// Xindu summarizes articles using the Xindu Chat Completions API.
type Xindu struct {
	client *http.Client
	apiKey string
	model  string
}

// NewXindu creates a summarizer using the configured LLM key and model.
func NewXindu(c *http.Client, opts *config.Options) *Xindu {
	if c == nil {
		c = ingress.Client()
	}
	model := opts.LLMModel()
	if model == "" {
		model = "gpt-6.3-astra"
	}

	return &Xindu{
		client: c,
		apiKey: opts.LLMApiKey(),
		model:  model,
	}
}

// Summarize returns a summary of the supplied article.
func (x *Xindu) Summarize(s string) (string, error) {
	const endpoint = "https://xindu.xyz/v1/chat/completions"
	return summarizeChat(x.client, "xindu", endpoint, x.apiKey, x.model, s)
}
