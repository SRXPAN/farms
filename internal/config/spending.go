package config

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// PaidFallback is the owner's permission to send a task of the silent local model to the paid one. Without it such a
// task waits, whoever started it.
func (c Config) PaidFallback() bool { return c.Value("LLM_PAID_FALLBACK") == "true" }

// runsElsewhere reports an Ollama model that only looks local: a tag with «cloud» is computed on the servers of Ollama.
func (e LLMEndpoint) runsElsewhere() bool {
	at := strings.LastIndex(e.Model, ":")
	return e.Provider == ProviderOllama && at >= 0 && strings.HasSuffix(strings.ToLower(e.Model[at+1:]), "cloud")
}

// Spending is what the owner allows the paid model to cost. Zero prices mean «unknown».
type Spending struct {
	Input, Output, Cap float64 // USD: per million tokens and per month
	Priced             bool    // the price belongs to the model in use
	Daily, Video       int64
}

const (
	defaultDailyTokens = 500000
	defaultVideoTokens = 96000
)

// Spending reads and checks the limits. A wrong number is an error of its own: it must not stop a farm without a paid model.
func (c Config) Spending() (Spending, error) {
	s := Spending{Daily: defaultDailyTokens, Video: defaultVideoTokens}
	for _, f := range []struct {
		key, title string
		to         *float64
	}{{"LLM_INPUT_USD_PER_MILLION", "ціна запиту", &s.Input}, {"LLM_OUTPUT_USD_PER_MILLION", "ціна відповіді", &s.Output}, {"LLM_MONTHLY_CAP_USD", "межа на місяць", &s.Cap}} {
		if raw := c.Value(f.key); raw != "" {
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(n) || n < 0 || n > 100000 {
				return s, errors.New(f.title + ": потрібне число від 0 до 100000, дробова частина через крапку")
			}
			*f.to = n
		}
	}
	for _, f := range []struct {
		key, title string
		to         *int64
	}{{"LLM_DAILY_TOKEN_LIMIT", "межа на добу", &s.Daily}, {"LLM_VIDEO_TOKEN_LIMIT", "межа на одне відео", &s.Video}} {
		if raw := c.Value(f.key); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				return s, errors.New(f.title + ": потрібне ціле число токенів, 0 зупиняє платні запити")
			}
			*f.to = n
		}
	}
	known := c.Value("LLM_INPUT_USD_PER_MILLION") != "" && c.Value("LLM_OUTPUT_USD_PER_MILLION") != ""
	s.Priced = known && c.Value("LLM_PRICED_MODEL") == c.LLMModel
	if c.Value("LLM_MONTHLY_CAP_USD") != "" && !known {
		return s, errors.New("щоб рахувати долари, вкажіть обидві ціни моделі")
	}
	return s, nil
}
