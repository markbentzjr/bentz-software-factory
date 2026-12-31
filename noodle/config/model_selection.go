package config

import (
	"fmt"
	"strings"
)

type ModelOption struct {
	Model string `json:"model"`
	Label string `json:"label"`
}

type ModelPoolDefinition struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Models        []string `json:"models"`
	MaxConcurrent int      `json:"max_concurrent"`
}

var devinModelChain = []ModelOption{
	{Model: "swe-2-1-medium", Label: "SWE-2.1 Medium (medium thinking)"},
	{Model: "swe-2-medium", Label: "SWE-2 Medium"},
	{Model: "gpt-6-luna-medium", Label: "GPT-6 Luna Medium Thinking"},
}

var devinModelPoolDefinitions = []ModelPoolDefinition{
	{
		Key:           "swe",
		Label:         "SWE",
		Models:        []string{"swe-2-1-medium", "swe-2-medium"},
		MaxConcurrent: 2,
	},
	{
		Key:           "gpt",
		Label:         "GPT-6 Luna",
		Models:        []string{"gpt-6-luna-medium"},
		MaxConcurrent: 2,
	},
}

func DevinModelOptions() []ModelOption {
	return append([]ModelOption(nil), devinModelChain...)
}

func DevinModelPools() []ModelPoolDefinition {
	pools := make([]ModelPoolDefinition, 0, len(devinModelPoolDefinitions))
	for _, pool := range devinModelPoolDefinitions {
		pool.Models = append([]string(nil), pool.Models...)
		pools = append(pools, pool)
	}
	return pools
}

func DevinModelPoolFor(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(model, "swe-"):
		return "swe"
	case strings.HasPrefix(model, "gpt-6-luna-"):
		return "gpt"
	default:
		return ""
	}
}

func DevinRoutingPolicy(model string) (ModelPolicy, error) {
	model = strings.TrimSpace(model)
	for index, option := range devinModelChain {
		if model != option.Model {
			continue
		}
		fallbacks := make([]string, 0, len(devinModelChain)-index-1)
		for _, fallback := range devinModelChain[index+1:] {
			fallbacks = append(fallbacks, fallback.Model)
		}
		return ModelPolicy{
			Provider:       "devin",
			Model:          option.Model,
			FallbackModels: fallbacks,
		}, nil
	}
	return ModelPolicy{}, fmt.Errorf("unsupported Devin model %q", model)
}
