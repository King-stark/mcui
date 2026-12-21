package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
)

const redactedPlaceholder = "[REDACTED]"

type ctxKey string

const tokenScopeContextKey ctxKey = "mcui_api_token_scope"

func withTokenScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, tokenScopeContextKey, scope)
}

func isRestrictedTokenRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	scope, _ := r.Context().Value(tokenScopeContextKey).(string)
	return scope == service.TokenScopeReadonly || scope == service.TokenScopeMonitor
}

func redactClientsForReadonly(list []model.Client) []model.Client {
	out := make([]model.Client, len(list))
	for i, cl := range list {
		if cl.UUID != "" {
			cl.UUID = redactedPlaceholder
		}
		if cl.Password != "" {
			cl.Password = redactedPlaceholder
		}
		if cl.SubID != "" {
			cl.SubID = redactedPlaceholder
		}
		out[i] = cl
	}
	return out
}

func redactInboundsForReadonly(list []model.Inbound) []model.Inbound {
	out := make([]model.Inbound, len(list))
	for i, ib := range list {
		ib.Settings = redactJSONSecrets(ib.Settings)
		ib.StreamSettings = redactJSONSecrets(ib.StreamSettings)
		out[i] = ib
	}
	return out
}

func redactXrayConfigForReadonly(cfg *service.NodeXrayConfigView) *service.NodeXrayConfigView {
	if cfg == nil {
		return nil
	}
	clone := *cfg
	clone.Outbounds = redactRawMessageSecrets(cfg.Outbounds)
	clone.DNS = redactRawMessageSecrets(cfg.DNS)
	clone.Reverse = redactRawMessageSecrets(cfg.Reverse)
	return &clone
}

func redactSingboxConfigForReadonly(cfg *service.SingboxConfigView) *service.SingboxConfigView {
	if cfg == nil {
		return nil
	}
	clone := *cfg
	clone.Endpoints = redactRawMessageSecrets(cfg.Endpoints)
	clone.Outbounds = redactRawMessageSecrets(cfg.Outbounds)
	clone.DNS = redactRawMessageSecrets(cfg.DNS)
	return &clone
}

func redactRawMessageSecrets(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	return json.RawMessage(redactJSONSecrets(string(raw)))
}

func redactJSONSecrets(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return raw
	}
	redacted := redactAnySecretsWithParent(parsed, "")
	b, err := json.Marshal(redacted)
	if err != nil {
		return raw
	}
	return string(b)
}

func redactAnySecretsWithParent(v any, parentKey string) any {
	switch typed := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			if isSecretFieldKey(k, parentKey) {
				if s, ok := val.(string); ok && s != "" {
					out[k] = redactedPlaceholder
					continue
				}
			}
			out[k] = redactAnySecretsWithParent(val, k)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactAnySecretsWithParent(item, parentKey)
		}
		return out
	default:
		return v
	}
}

func isSecretFieldKey(key, parentKey string) bool {
	lk := strings.ToLower(strings.TrimSpace(key))
	switch lk {
	case "password",
		"pass",
		"privatekey",
		"private_key",
		"presharedkey",
		"pre_shared_key",
		"secret",
		"secretkey",
		"secret_key",
		"decryption",
		"uuid",
		"passphrase",
		"token",
		"apitoken",
		"api_token",
		"bottoken",
		"bot_token":
		return true
	case "id":
		lp := strings.ToLower(strings.TrimSpace(parentKey))
		return lp == "clients" || lp == "users"
	default:
		return false
	}
}
