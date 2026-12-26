package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"panel/internal/domain"
	"panel/internal/pkg/jsonc"
)

func (s *ConfigService) GetRawConfig(ctx context.Context) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.configMgr.ReadRawConfig()
}

func (s *ConfigService) ValidateRawConfig(ctx context.Context, rawJSON []byte) error {
	return s.configMgr.ValidateConfig(ctx, rawJSON)
}

func (s *ConfigService) SaveAndApplyRawConfig(ctx context.Context, rawJSON []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveAndApplyRawConfigLocked(ctx, rawJSON)
}

func (s *ConfigService) saveAndApplyRawConfigLocked(ctx context.Context, rawJSON []byte) error {
	if err := s.validateRawConfigInboundOwnershipLocked(ctx, rawJSON); err != nil {
		return err
	}
	s.recordSnapshotBeforeWrite(ctx, "保存并应用原生 JSON 配置")
	if err := s.configMgr.WriteConfig(ctx, rawJSON); err != nil {
		return err
	}

	if err := s.syncFromRawJSONLocked(ctx, rawJSON); err != nil {
		return fmt.Errorf("sync from raw config failed: %w", err)
	}
	if s.supervisor != nil {
		if err := s.supervisor.Reload(ctx); err != nil {
			s.InvalidateProbeCache()
			return err
		}
	}
	s.InvalidateProbeCache()
	s.invalidateAllNodeCaches()
	return nil
}

func (s *ConfigService) validateRawConfigInboundOwnershipLocked(ctx context.Context, rawJSON []byte) error {
	if s.inboundRepo == nil {
		return nil
	}
	cleaned := jsonc.StripJSONC(rawJSON)
	var root map[string]interface{}
	if err := json.Unmarshal(cleaned, &root); err != nil {
		return fmt.Errorf("%w: parse raw config json failed: %w", domain.ErrInvalidConfig, err)
	}
	inboundsRaw, ok := root["inbounds"].([]interface{})
	if !ok {
		return nil
	}
	return s.validateRawInboundsOwnershipLocked(ctx, inboundsRaw)
}

func (s *ConfigService) validateRawInboundsOwnershipLocked(ctx context.Context, inboundsRaw []interface{}) error {
	if s.inboundRepo == nil {
		return nil
	}
	for _, inRaw := range inboundsRaw {
		ib, ok := inRaw.(map[string]interface{})
		if !ok {
			continue
		}
		tag, _ := ib["tag"].(string)
		if tag == "" || tag == "api" {
			continue
		}
		existing, err := s.inboundRepo.GetByTag(ctx, tag)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("lookup inbound %q failed: %w", tag, err)
		}
		if existing != nil && !existing.IsLocal() {
			return fmt.Errorf("%w: inbound tag %q belongs to remote node %d and cannot be modified via local raw config", domain.ErrInvalidInput, tag, existing.NodeID)
		}
	}
	return nil
}

func (s *ConfigService) SyncFromFile(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := s.configMgr.ReadRawConfig()
	if err != nil || len(raw) == 0 {
		return nil
	}
	return s.syncFromRawJSONLocked(ctx, raw)
}

func (s *ConfigService) syncFromRawJSONLocked(ctx context.Context, rawJSON []byte) error {
	cleaned := jsonc.StripJSONC(rawJSON)

	var root map[string]interface{}
	if err := json.Unmarshal(cleaned, &root); err != nil {
		return fmt.Errorf("%w: parse raw config json failed: %w", domain.ErrInvalidConfig, err)
	}

	inboundsRaw, ok := root["inbounds"].([]interface{})
	if !ok {
		return nil
	}

	// Pre-check all tags so a remote inbound collision rejects cleanly without partial DB writes.
	if err := s.validateRawInboundsOwnershipLocked(ctx, inboundsRaw); err != nil {
		return err
	}

	for _, inRaw := range inboundsRaw {
		ib, ok := inRaw.(map[string]interface{})
		if !ok {
			continue
		}
		tag, _ := ib["tag"].(string)
		if tag == "" || tag == "api" {
			continue
		}

		port := 0
		if pFloat, ok := ib["port"].(float64); ok {
			port = int(pFloat)
		}
		listen, _ := ib["listen"].(string)
		protocol, _ := ib["protocol"].(string)

		var existing *domain.Inbound
		if s.inboundRepo != nil {
			var err error
			existing, err = s.inboundRepo.GetByTag(ctx, tag)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return fmt.Errorf("lookup inbound %q failed: %w", tag, err)
			}
		}

		if strings.EqualFold(protocol, "vless") {
			if settingsMap, ok := ib["settings"].(map[string]interface{}); ok {
				rawFlow, _ := settingsMap["flow"].(string)
				if strings.TrimSpace(rawFlow) == "" {
					if existing != nil {
						var prevSettings map[string]interface{}
						if err := json.Unmarshal([]byte(existing.SettingsJSON), &prevSettings); err == nil {
							if pf, ok := prevSettings["flow"].(string); ok && strings.TrimSpace(pf) != "" {
								settingsMap["flow"] = strings.TrimSpace(pf)
							}
						}
					} else {
						hasClientWithFlow := false
						hasAnyClient := false
						if clientsRaw, ok := extractRawInboundCredList(settingsMap); ok && len(clientsRaw) > 0 {
							hasAnyClient = true
							for _, cRaw := range clientsRaw {
								if cMap, ok := cRaw.(map[string]interface{}); ok {
									if cf, _ := cMap["flow"].(string); strings.TrimSpace(cf) != "" {
										hasClientWithFlow = true
										break
									}
								}
							}
						}
						if hasAnyClient && !hasClientWithFlow {
							settingsMap["flow"] = "none"
						}
					}
				}
			}
		}

		if existing != nil {
			mergePanelOnlyStreamFields(ib["streamSettings"], existing.StreamSettings)
		}

		settingsBytes, err := json.Marshal(ib["settings"])
		if err != nil {
			return fmt.Errorf("marshal settings for inbound %q failed: %w", tag, err)
		}
		streamBytes, err := json.Marshal(ib["streamSettings"])
		if err != nil {
			return fmt.Errorf("marshal streamSettings for inbound %q failed: %w", tag, err)
		}
		sniffingBytes, err := json.Marshal(ib["sniffing"])
		if err != nil {
			return fmt.Errorf("marshal sniffing for inbound %q failed: %w", tag, err)
		}

		if s.inboundRepo != nil {
			if existing != nil {
				existing.Port = port
				existing.Listen = listen
				existing.Protocol = protocol
				existing.SettingsJSON = string(settingsBytes)
				existing.StreamSettings = string(streamBytes)
				existing.SniffingJSON = string(sniffingBytes)
				if err := s.inboundRepo.Update(ctx, existing); err != nil {
					return fmt.Errorf("update inbound %q failed: %w", tag, err)
				}
			} else {
				newSubExposed := true
				newIn := &domain.Inbound{
					Tag:            tag,
					Port:           port,
					Listen:         listen,
					Protocol:       protocol,
					SettingsJSON:   string(settingsBytes),
					StreamSettings: string(streamBytes),
					SniffingJSON:   string(sniffingBytes),
					Remark:         tag,
					Enabled:        true,
					SubExposed:     &newSubExposed,
					CreatedAt:      time.Now(),
					UpdatedAt:      time.Now(),
				}
				if err := s.inboundRepo.Create(ctx, newIn); err != nil {
					return fmt.Errorf("create inbound %q failed: %w", tag, err)
				}
			}
		}

		// 收集每个 inbound 下的动态用户凭据（clients 非 nil 优先于 users，且仅同步支持动态用户的协议）
		if s.userRepo != nil && domain.SupportsDynamicUser(protocol) {
			if settingsMap, ok := ib["settings"].(map[string]interface{}); ok {
				if clientsRaw, ok := extractRawInboundCredList(settingsMap); ok {
					for _, cRaw := range clientsRaw {
						cMap, ok := cRaw.(map[string]interface{})
						if !ok {
							continue
						}
						email, _ := cMap["email"].(string)
						uuidStr, _ := cMap["id"].(string)
						if uuidStr == "" {
							uuidStr, _ = cMap["password"].(string)
						}
						flow, _ := cMap["flow"].(string)

						if email == "" || uuidStr == "" {
							continue
						}

						existingUser, err := s.userRepo.GetByEmail(ctx, email)
						if err != nil && !errors.Is(err, domain.ErrNotFound) {
							return fmt.Errorf("lookup user %q failed: %w", email, err)
						}
						if existingUser != nil {
							existingUser.UUID = uuidStr
							tags := existingUser.GetInboundTagList()
							if !existingUser.HasInbound(tag) {
								tags = append(tags, tag)
								existingUser.InboundTags = strings.Join(tags, ",")
							}
							if err := s.userRepo.Update(ctx, existingUser); err != nil {
								return fmt.Errorf("update user %q failed: %w", email, err)
							}
						} else {
							tokenBytes := make([]byte, 16)
							if _, err := rand.Read(tokenBytes); err != nil {
								return fmt.Errorf("generate sub token for user %q failed: %w", email, err)
							}
							subToken := hex.EncodeToString(tokenBytes)

							newUser := &domain.User{
								UUID:        uuidStr,
								Email:       email,
								InboundTag:  tag,
								InboundTags: tag,
								Flow:        flow,
								SubToken:    subToken,
								Enabled:     true,
								CreatedAt:   time.Now(),
								UpdatedAt:   time.Now(),
							}
							if err := s.userRepo.Create(ctx, newUser); err != nil {
								return fmt.Errorf("create user %q failed: %w", email, err)
							}
						}
					}
				}
			}
		}
	}
	return nil
}

// lookupMapValueFold returns exact key match when present and non-nil, else first sorted case-insensitive non-nil match.
func lookupMapValueFold(m map[string]interface{}, key string) (interface{}, bool) {
	if v, ok := m[key]; ok && v != nil {
		return v, true
	}
	var matched []string
	for k, v := range m {
		if k != key && strings.EqualFold(k, key) && v != nil {
			matched = append(matched, k)
		}
	}
	sort.Strings(matched)
	if len(matched) > 0 {
		return m[matched[0]], true
	}
	return nil, false
}

// extractRawInboundCredList matches Xray-core runtime precedence:
// non-nil "clients" (including empty []) wins over "users"; falls back to "users" only when "clients" is absent or nil.
func extractRawInboundCredList(settingsMap map[string]interface{}) ([]interface{}, bool) {
	if settingsMap == nil {
		return nil, false
	}
	if raw, ok := lookupMapValueFold(settingsMap, "clients"); ok {
		list, ok := raw.([]interface{})
		return list, ok
	}
	if raw, ok := lookupMapValueFold(settingsMap, "users"); ok {
		list, ok := raw.([]interface{})
		return list, ok
	}
	return nil, false
}

// mergePanelOnlyStreamFields preserves panel-only client hints in StreamSettings
// (tlsSettings.fingerprint and realitySettings.{publicKey,fingerprint,spiderX})
// that XrayCompiler strips when generating server-side config.json.
func mergePanelOnlyStreamFields(incomingRaw interface{}, prevStreamJSON string) {
	incStream, ok := incomingRaw.(map[string]interface{})
	if !ok || incStream == nil || strings.TrimSpace(prevStreamJSON) == "" {
		return
	}
	var prevStream map[string]interface{}
	if err := json.Unmarshal([]byte(prevStreamJSON), &prevStream); err != nil || prevStream == nil {
		return
	}

	if incTLS, ok := incStream["tlsSettings"].(map[string]interface{}); ok {
		if prevTLS, ok := prevStream["tlsSettings"].(map[string]interface{}); ok {
			if curFP, _ := incTLS["fingerprint"].(string); strings.TrimSpace(curFP) == "" {
				if prevFP, _ := prevTLS["fingerprint"].(string); strings.TrimSpace(prevFP) != "" {
					incTLS["fingerprint"] = strings.TrimSpace(prevFP)
				}
			}
		}
	}

	if incReal, ok := incStream["realitySettings"].(map[string]interface{}); ok {
		if prevReal, ok := prevStream["realitySettings"].(map[string]interface{}); ok {
			incPriv, _ := incReal["privateKey"].(string)
			prevPriv, _ := prevReal["privateKey"].(string)
			incPriv = strings.TrimSpace(incPriv)
			prevPriv = strings.TrimSpace(prevPriv)
			if prevPriv == "" || incPriv == "" || incPriv == prevPriv {
				for _, key := range []string{"publicKey", "fingerprint", "spiderX"} {
					if curVal, _ := incReal[key].(string); strings.TrimSpace(curVal) == "" {
						if prevVal, _ := prevReal[key].(string); strings.TrimSpace(prevVal) != "" {
							incReal[key] = prevVal
						}
					}
				}
			}
		}
	}
}
