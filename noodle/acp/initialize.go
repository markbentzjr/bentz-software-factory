package acp

import (
	"context"
	"encoding/json"
	"fmt"
)

type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type InitializeResult struct {
	ProtocolVersion   int             `json:"protocolVersion"`
	AgentCapabilities json.RawMessage `json:"agentCapabilities,omitempty"`
	AgentInfo         json.RawMessage `json:"agentInfo,omitempty"`
}

func (c *Conn) Initialize(ctx context.Context, protocolVersion int) (*InitializeResult, error) {
	var params any
	if protocolVersion >= 2 {
		params = struct {
			ProtocolVersion int        `json:"protocolVersion"`
			Capabilities    struct{}   `json:"capabilities"`
			Info            ClientInfo `json:"info"`
		}{
			ProtocolVersion: protocolVersion,
			Capabilities:    struct{}{},
			Info:            ClientInfo{Name: "noodle", Version: "devin-integration"},
		}
	} else {
		params = struct {
			ProtocolVersion    int        `json:"protocolVersion"`
			ClientCapabilities struct{}   `json:"clientCapabilities"`
			ClientInfo         ClientInfo `json:"clientInfo"`
		}{
			ProtocolVersion:    protocolVersion,
			ClientCapabilities: struct{}{},
			ClientInfo:         ClientInfo{Name: "noodle", Version: "devin-integration"},
		}
	}

	raw, err := c.Call(ctx, "initialize", params)
	if err != nil {
		return nil, err
	}
	var wire struct {
		ProtocolVersion   int             `json:"protocolVersion"`
		AgentCapabilities json.RawMessage `json:"agentCapabilities"`
		Capabilities      json.RawMessage `json:"capabilities"`
		AgentInfo         json.RawMessage `json:"agentInfo"`
		Info              json.RawMessage `json:"info"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decode initialize result: %w", err)
	}
	result := &InitializeResult{
		ProtocolVersion:   wire.ProtocolVersion,
		AgentCapabilities: wire.AgentCapabilities,
		AgentInfo:         wire.AgentInfo,
	}
	if len(result.AgentCapabilities) == 0 {
		result.AgentCapabilities = wire.Capabilities
	}
	if len(result.AgentInfo) == 0 {
		result.AgentInfo = wire.Info
	}
	if result.ProtocolVersion == 0 {
		result.ProtocolVersion = protocolVersion
	}
	return result, nil
}
