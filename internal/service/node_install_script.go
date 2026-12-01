package service

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"panel/internal/domain"
)

//go:embed templates/agent-install.sh.tmpl
var agentInstallScriptTmpl string

func sanitizeMasterURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "https://YOUR_PANEL_DOMAIN", nil
	}
	if strings.ContainsAny(trimmed, "\r\n'\"\\`$;|&<>") {
		return "", fmt.Errorf("%w: invalid masterUrl characters", domain.ErrInvalidInput)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: masterUrl must be a valid http/https URL", domain.ErrInvalidInput)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

// RenderInstallScript renders a systemd deployment template without embedding plaintext tokens or hardcoded hosts.
func (s *NodeService) RenderInstallScript(ctx context.Context, id uint, masterURL string) (string, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	safeURL, err := sanitizeMasterURL(masterURL)
	if err != nil {
		return "", err
	}

	safeName := strings.ReplaceAll(strings.ReplaceAll(node.Name, "\r", ""), "\n", " ")
	replacer := strings.NewReplacer(
		"__NODE_NAME__", safeName,
		"__NODE_ID__", strconv.FormatUint(uint64(node.ID), 10),
		"__TOKEN_PREFIX__", node.TokenPrefix,
		"__MASTER_URL__", safeURL,
	)
	tmpl := strings.ReplaceAll(agentInstallScriptTmpl, "\r\n", "\n")
	return replacer.Replace(tmpl), nil
}
