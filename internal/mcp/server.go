package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"dermlog/internal/store"
)

const (
	supportedProtocolLatest = "2025-03-26"
	supportedProtocolLegacy = "2024-11-05"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// HandleMCP implements Streamable HTTP transport for MCP (JSON-RPC 2.0 over POST /mcp).
func (s *Server) HandleMCP(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)

	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
		// proceed below
	default:
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	user, err := s.authenticateBearer(r)
	if err != nil {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="dermlog", resource_metadata="%s"`, s.metadataURL()))
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized", "error_description": "Valid Bearer token required"})
		return
	}

	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "Parse error"},
		})
		return
	}

	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var batch []rpcRequest
		if err := json.Unmarshal(raw, &batch); err != nil {
			writeJSON(w, http.StatusBadRequest, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32600, Message: "Invalid JSON-RPC batch"},
			})
			return
		}
		resps := make([]rpcResponse, 0, len(batch))
		for _, item := range batch {
			if resp := s.dispatchRPC(r.Context(), user, item); resp != nil {
				resps = append(resps, *resp)
			}
		}
		if len(resps) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, resps)
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32600, Message: "Invalid JSON-RPC request"},
		})
		return
	}
	resp := s.dispatchRPC(r.Context(), user, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) authenticateBearer(r *http.Request) (*store.User, error) {
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if hdr == "" {
		return nil, store.ErrNotFound
	}
	scheme, token, ok := strings.Cut(hdr, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
		return nil, store.ErrNotFound
	}
	user, _, err := s.store.GetUserByAPIToken(r.Context(), strings.TrimSpace(token))
	return user, err
}

func (s *Server) dispatchRPC(ctx context.Context, user *store.User, req rpcRequest) *rpcResponse {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"

	// Notifications do not receive a JSON-RPC response body.
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		proto := supportedProtocolLatest
		if params.ProtocolVersion == supportedProtocolLegacy {
			proto = supportedProtocolLegacy
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools":   map[string]any{},
					"prompts": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "dermlog-mcp",
					"version": "1.0.0",
				},
				"instructions": "DermLog tracks the user's eczema journal, severity scores (skin 1-10 where 10=clear; itch/redness/dryness 0-10), moisturizing, sleep, medications, substances, body areas, and custom situation switches. Always call get_user_context first before logging so you reuse the user's exact custom switch names and recent meds. Entries created via log_eczema_entry are automatically tagged 'Agent Filled'. Summarize what you plan to log and confirm with the user if important details are ambiguous. Never diagnose medical conditions or prescribe treatments.",
			},
		}

	case "ping":
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "prompts/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"prompts": []map[string]any{
					{
						"name":        "daily_checkin",
						"description": "Ask the user how their skin and day are going, then save their eczema journal entry (tagged Agent Filled).",
					},
				},
			},
		}

	case "prompts/get":
		var params struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &params)
		if params.Name != "daily_checkin" {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "Unknown prompt: " + params.Name},
			}
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"description": "Daily eczema check-in workflow for DermLog",
				"messages": []map[string]any{
					{
						"role": "user",
						"content": map[string]any{
							"type": "text",
							"text": "Call get_user_context on DermLog first. Then ask me briefly: 'Hey! How's your skin and day going?' Skin severity scale is 1=clear/perfect to 10=severe flare. Ask casually about moisturizing, itch/redness/dryness, sleep, cycle phase/HRV/resting HR if relevant, meds/substances, and any of my custom switches. Everything is optional. Once I answer, save it with log_eczema_entry (which automatically tags it as Agent Filled).",
						},
					},
				},
			},
		}

	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "Invalid tools/call params"},
			}
		}
		result, isErr := s.callTool(ctx, user, params.Name, params.Arguments)
		out := map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": result},
			},
			"isError": isErr,
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: out}

	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: "Method not found: " + req.Method},
		}
	}
}
