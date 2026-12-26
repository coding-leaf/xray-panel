package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"panel/internal/domain"
	"panel/internal/pkg/crypto"
	"panel/internal/pkg/safego"
)

func (s *ConfigService) ListInbounds(ctx context.Context) ([]domain.Inbound, error) {
	s.mu.RLock()
	list, err := s.inboundRepo.ListAll(ctx)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	needCoreStatus := false
	for _, ib := range list {
		if ib.NodeID == 0 && ib.Enabled && ib.Port > 0 && isPureUDPInbound(ib) {
			needCoreStatus = true
			break
		}
	}

	coreRunning := false
	if needCoreStatus {
		coreRunning = s.isCoreRunning(ctx)
	}

	probeTargets := make(map[string][]int)
	uniqueAddrs := make([]string, 0, len(list))
	now := time.Now()
	s.probeCacheMu.RLock()
	probeTTL := s.probeCacheTTL
	startEpoch := s.probeEpoch
	for i := range list {
		ib := &list[i]
		if ib.SubExposed == nil {
			v := true
			ib.SubExposed = &v
		}
		ib.RealityPublicKey = deriveInboundRealityPublicKey(ib.StreamSettings)
		if ib.NodeID != 0 {
			ib.LatencyMs = 0
			ib.IsAlive = false
			continue
		}
		if !ib.Enabled || ib.Port <= 0 {
			ib.LatencyMs = 0
			ib.IsAlive = false
			continue
		}
		if isPureUDPInbound(*ib) {
			ib.LatencyMs = 0
			ib.IsAlive = coreRunning
			continue
		}
		addr := normalizeProbeAddr(ib.Listen, ib.Port)
		if probeTTL > 0 && s.probeCache != nil {
			if cached, ok := s.probeCache[addr]; ok && now.Before(cached.expiresAt) {
				ib.LatencyMs = cached.latencyMs
				ib.IsAlive = cached.isAlive
				continue
			}
		}
		if _, exists := probeTargets[addr]; !exists {
			uniqueAddrs = append(uniqueAddrs, addr)
		}
		probeTargets[addr] = append(probeTargets[addr], i)
	}
	s.probeCacheMu.RUnlock()

	if len(uniqueAddrs) > 0 {
		type probeResult struct {
			addr      string
			latencyMs int64
			isAlive   bool
		}
		results := make([]probeResult, len(uniqueAddrs))
		const maxProbeWorkers = 16
		workers := maxProbeWorkers
		if len(uniqueAddrs) < workers {
			workers = len(uniqueAddrs)
		}
		var next atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			safego.Go("inbound-tcp-probe", func() {
				defer wg.Done()
				for {
					pos := int(next.Add(1) - 1)
					if pos >= len(uniqueAddrs) {
						return
					}
					if ctx.Err() != nil {
						return
					}
					addr := uniqueAddrs[pos]
					latencyMs, isAlive := probeInboundAddr(ctx, addr)
					results[pos] = probeResult{
						addr:      addr,
						latencyMs: latencyMs,
						isAlive:   isAlive,
					}
				}
			})
		}
		wg.Wait()

		expiresAt := time.Now().Add(probeTTL)
		for _, r := range results {
			for _, idx := range probeTargets[r.addr] {
				list[idx].LatencyMs = r.latencyMs
				list[idx].IsAlive = r.isAlive
			}
		}
		if probeTTL > 0 && ctx.Err() == nil {
			s.probeCacheMu.Lock()
			if s.probeEpoch == startEpoch {
				if s.probeCache == nil {
					s.probeCache = make(map[string]inboundProbeCacheEntry, len(results))
				}
				for _, r := range results {
					s.probeCache[r.addr] = inboundProbeCacheEntry{
						latencyMs: r.latencyMs,
						isAlive:   r.isAlive,
						expiresAt: expiresAt,
					}
				}
			}
			s.probeCacheMu.Unlock()
		}
	}

	return list, nil
}

func deriveInboundRealityPublicKey(streamSettingsJSON string) string {
	trimmed := strings.TrimSpace(streamSettingsJSON)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return ""
	}
	var stream struct {
		Security        string `json:"security"`
		RealitySettings *struct {
			PrivateKey string `json:"privateKey"`
			PublicKey  string `json:"publicKey"`
		} `json:"realitySettings"`
	}
	if err := json.Unmarshal([]byte(trimmed), &stream); err != nil {
		return ""
	}
	if !strings.EqualFold(strings.TrimSpace(stream.Security), "reality") || stream.RealitySettings == nil {
		return ""
	}
	if priv := strings.TrimSpace(stream.RealitySettings.PrivateKey); priv != "" {
		return crypto.DerivePublicKeyFromPrivate(priv)
	}
	return strings.TrimSpace(stream.RealitySettings.PublicKey)
}

func (s *ConfigService) isCoreRunning(ctx context.Context) bool {
	if s.supervisor == nil {
		return true
	}
	st, err := s.supervisor.GetStatus(ctx)
	if err != nil {
		slog.Warn("Failed to query core status for UDP inbound check", slog.String("error", err.Error()))
		return false
	}
	return st.Active
}

func isPureUDPInbound(ib domain.Inbound) bool {
	proto := strings.ToLower(strings.TrimSpace(ib.Protocol))
	if proto == "hysteria2" || proto == "hy2" {
		return true
	}
	if proto != "dokodemo-door" {
		return false
	}
	var settings struct {
		Network        string `json:"network"`
		AllowedNetwork string `json:"allowedNetwork"`
	}
	if ib.SettingsJSON != "" {
		if err := json.Unmarshal([]byte(ib.SettingsJSON), &settings); err == nil {
			netVal := strings.TrimSpace(settings.Network)
			if netVal == "" {
				netVal = strings.TrimSpace(settings.AllowedNetwork)
			}
			if netVal != "" {
				return isPureUDPNetwork(netVal)
			}
		}
	}
	var stream struct {
		Network string `json:"network"`
	}
	if ib.StreamSettings != "" {
		if err := json.Unmarshal([]byte(ib.StreamSettings), &stream); err == nil {
			if netVal := strings.TrimSpace(stream.Network); netVal != "" {
				return isPureUDPNetwork(netVal)
			}
		}
	}
	return false
}

func isPureUDPNetwork(network string) bool {
	hasUDP := false
	for _, part := range strings.Split(strings.ToLower(network), ",") {
		switch strings.TrimSpace(part) {
		case "tcp":
			return false
		case "udp":
			hasUDP = true
		}
	}
	return hasUDP
}

func normalizeProbeAddr(listen string, port int) string {
	host := strings.TrimSpace(listen)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::", "[::]":
		host = "::1"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func probeInboundAddr(ctx context.Context, addr string) (int64, bool) {
	start := time.Now()
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, false
	}
	_ = conn.Close()
	elapsed := time.Since(start).Milliseconds()
	if elapsed == 0 {
		elapsed = 1
	}
	return elapsed, true
}

func normalizeAndValidateInboundTag(tag string) (string, error) {
	trimmed := strings.TrimSpace(tag)
	if trimmed == "" {
		return "", fmt.Errorf("%w: tag is required", domain.ErrInvalidInput)
	}
	if strings.EqualFold(trimmed, "api") {
		return "", fmt.Errorf("%w: inbound tag %q is reserved", domain.ErrInvalidInput, trimmed)
	}
	return trimmed, nil
}

func (s *ConfigService) CreateInbound(ctx context.Context, inbound *domain.Inbound) error {
	tag, err := normalizeAndValidateInboundTag(inbound.Tag)
	if err != nil {
		return err
	}
	inbound.Tag = tag
	if inbound.SubExposed == nil {
		v := true
		inbound.SubExposed = &v
	}
	if inbound.NodeID != 0 && s.nodeRepo != nil {
		if _, err := s.nodeRepo.GetByID(ctx, inbound.NodeID); err != nil {
			return fmt.Errorf("target node %d lookup failed: %w", inbound.NodeID, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, lookupErr := s.inboundRepo.GetByTag(ctx, inbound.Tag); lookupErr == nil && existing != nil {
		return fmt.Errorf("%w: inbound tag %q already exists", domain.ErrAlreadyExists, inbound.Tag)
	} else if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
		return fmt.Errorf("check existing inbound %q failed: %w", inbound.Tag, lookupErr)
	}

	if err := s.inboundRepo.Create(ctx, inbound); err != nil {
		return err
	}

	if inbound.NodeID != 0 {
		s.invalidateNodeCache(inbound.NodeID)
		return nil
	}
	if err := s.recompileAndApplyLocked(ctx, fmt.Sprintf("创建入站节点 %s", inbound.Tag)); err != nil {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		targetID := inbound.ID
		if targetID == 0 {
			if created, lookupErr := s.inboundRepo.GetByTag(compCtx, inbound.Tag); lookupErr == nil && created != nil {
				targetID = created.ID
			}
		}
		if targetID > 0 {
			if rbErr := s.inboundRepo.Delete(compCtx, targetID); rbErr != nil {
				slog.Error("compensation: failed to delete inbound in db after recompile failure",
					slog.Uint64("inbound_id", uint64(targetID)),
					slog.String("tag", inbound.Tag),
					slog.Any("error", rbErr))
			}
		}
		return err
	}
	return nil
}

func (s *ConfigService) UpdateInbound(ctx context.Context, inbound *domain.Inbound) error {
	if inbound.ID == 0 {
		return fmt.Errorf("%w: inbound id is required", domain.ErrInvalidInput)
	}
	tag, err := normalizeAndValidateInboundTag(inbound.Tag)
	if err != nil {
		return err
	}
	inbound.Tag = tag

	if inbound.NodeID != 0 && s.nodeRepo != nil {
		if _, err := s.nodeRepo.GetByID(ctx, inbound.NodeID); err != nil {
			return fmt.Errorf("target node %d lookup failed: %w", inbound.NodeID, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ex, err := s.inboundRepo.GetByID(ctx, inbound.ID)
	if err != nil {
		return err
	}
	if ex == nil {
		return domain.ErrNotFound
	}

	existingSnapshot := *ex
	if ex.SubExposed != nil {
		subExp := *ex.SubExposed
		existingSnapshot.SubExposed = &subExp
	}
	prevNodeID := ex.NodeID
	oldTag := strings.TrimSpace(ex.Tag)
	newTag := inbound.Tag
	tagChanged := oldTag != "" && oldTag != newTag

	if inbound.SubExposed == nil {
		v := true
		if ex.SubExposed != nil {
			v = *ex.SubExposed
		}
		inbound.SubExposed = &v
	}

	if tagChanged {
		if other, lookupErr := s.inboundRepo.GetByTag(ctx, newTag); lookupErr == nil && other != nil && other.ID != inbound.ID {
			return fmt.Errorf("%w: inbound tag %q already exists", domain.ErrAlreadyExists, newTag)
		} else if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			return fmt.Errorf("check existing inbound %q failed: %w", newTag, lookupErr)
		}
	}

	// Pre-read and compute user tag patches & remote routing patch before mutating DB.
	type userTagPatch struct {
		orig         domain.User
		newTags      string
		newLegacyTag string
	}
	var affectedUsers []userTagPatch
	if tagChanged && s.userRepo != nil {
		users, listErr := s.userRepo.ListAll(ctx)
		if listErr != nil {
			return fmt.Errorf("list users before renaming inbound %q to %q failed: %w", oldTag, newTag, listErr)
		}
		for _, u := range users {
			newTags, newLegacyTag, changed := domain.RenameInboundTag(u.InboundTags, u.InboundTag, oldTag, newTag)
			if !changed {
				continue
			}
			affectedUsers = append(affectedUsers, userTagPatch{
				orig:         u,
				newTags:      newTags,
				newLegacyTag: newLegacyTag,
			})
		}
	}

	type remoteRoutingPatch struct {
		nodeID          uint
		outboundsJSON   string
		origRoutingJSON string
		newRoutingJSON  string
		dnsJSON         string
		applied         bool
	}
	var remotePatch *remoteRoutingPatch
	if tagChanged && prevNodeID != 0 && prevNodeID == inbound.NodeID && s.nodeRepo != nil {
		prevNode, nodeErr := s.nodeRepo.GetByID(ctx, prevNodeID)
		if nodeErr != nil {
			return fmt.Errorf("load node %d before renaming inbound %q to %q failed: %w", prevNodeID, oldTag, newTag, nodeErr)
		}
		if strings.TrimSpace(prevNode.RoutingJSON) != "" {
			rawCfg, parseErr := parseNodeRouting(prevNode.RoutingJSON)
			if parseErr != nil {
				return fmt.Errorf("parse node %d routing before renaming inbound %q to %q failed: %w", prevNodeID, oldTag, newTag, parseErr)
			}
			if rawCfg != nil && renameInboundTagInRouting(rawCfg, oldTag, newTag) {
				encoded, marshalErr := json.Marshal(rawCfg)
				if marshalErr != nil {
					return fmt.Errorf("marshal node %d routing after renaming inbound %q to %q failed: %w", prevNodeID, oldTag, newTag, marshalErr)
				}
				remotePatch = &remoteRoutingPatch{
					nodeID:          prevNodeID,
					outboundsJSON:   prevNode.OutboundsJSON,
					origRoutingJSON: prevNode.RoutingJSON,
					newRoutingJSON:  string(encoded),
					dnsJSON:         prevNode.DNSJSON,
				}
			}
		}
	}

	invalidateAffected := func() {
		if prevNodeID != 0 {
			s.invalidateNodeCache(prevNodeID)
		}
		if inbound.NodeID != 0 && inbound.NodeID != prevNodeID {
			s.invalidateNodeCache(inbound.NodeID)
		}
	}

	var updatedUserSnapshots []domain.User
	rollback := func(includeCacheInvalidation bool) {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		if remotePatch != nil && remotePatch.applied {
			if rbErr := s.nodeRepo.UpdateNodeConfig(compCtx, remotePatch.nodeID, remotePatch.outboundsJSON, remotePatch.origRoutingJSON, remotePatch.dnsJSON); rbErr != nil {
				slog.Error("compensation: failed to rollback node routing after inbound rename failure",
					slog.Uint64("node_id", uint64(remotePatch.nodeID)),
					slog.String("old_tag", oldTag),
					slog.String("new_tag", newTag),
					slog.Any("error", rbErr))
			}
		}
		for i := len(updatedUserSnapshots) - 1; i >= 0; i-- {
			prevUser := updatedUserSnapshots[i]
			if rbErr := s.userRepo.Update(compCtx, &prevUser); rbErr != nil {
				slog.Error("compensation: failed to rollback user inbound tags after inbound update failure",
					slog.Uint64("user_id", uint64(prevUser.ID)),
					slog.String("old_tag", oldTag),
					slog.String("new_tag", newTag),
					slog.Any("error", rbErr))
			}
		}
		if rbErr := s.inboundRepo.Update(compCtx, &existingSnapshot); rbErr != nil {
			slog.Error("compensation: failed to rollback inbound in db after update failure",
				slog.Uint64("inbound_id", uint64(existingSnapshot.ID)),
				slog.String("tag", existingSnapshot.Tag),
				slog.Any("error", rbErr))
		}
		if includeCacheInvalidation {
			invalidateAffected()
		}
	}

	if err := s.inboundRepo.Update(ctx, inbound); err != nil {
		return err
	}

	for _, patch := range affectedUsers {
		updated := patch.orig
		updated.InboundTags = patch.newTags
		updated.InboundTag = patch.newLegacyTag
		updated.UpdatedAt = time.Now()
		if err := s.userRepo.Update(ctx, &updated); err != nil {
			rollback(false)
			return fmt.Errorf("rename user %d inbound tag %q to %q failed: %w", patch.orig.ID, oldTag, newTag, err)
		}
		updatedUserSnapshots = append(updatedUserSnapshots, patch.orig)
	}

	if remotePatch != nil {
		if err := s.nodeRepo.UpdateNodeConfig(ctx, remotePatch.nodeID, remotePatch.outboundsJSON, remotePatch.newRoutingJSON, remotePatch.dnsJSON); err != nil {
			rollback(false)
			return fmt.Errorf("update node %d routing for inbound rename %q to %q failed: %w", remotePatch.nodeID, oldTag, newTag, err)
		}
		remotePatch.applied = true
	}

	invalidateAffected()

	if inbound.NodeID == 0 || prevNodeID == 0 {
		var preNormalize func(*domain.RoutingConfig)
		if tagChanged && prevNodeID == 0 && inbound.NodeID == 0 {
			preNormalize = func(cfg *domain.RoutingConfig) {
				renameInboundTagInRouting(cfg, oldTag, newTag)
			}
		}
		err := s.recompileLocalConfigWithHookLocked(
			ctx,
			fmt.Sprintf("更新入站节点 %s", inbound.Tag),
			true,
			preNormalize,
			func(inbounds []domain.Inbound, _ *[]domain.Outbound, routing **domain.RoutingConfig, _ **domain.DNSConfig, sectionsErr error) {
				if sectionsErr != nil {
					r := &domain.RoutingConfig{DomainStrategy: "IPIfNonMatch"}
					ensureSubRouteRules(r, inbounds)
					*routing = r
				}
			},
		)
		if err != nil {
			rollback(true)
			return err
		}
	}
	return nil
}

func (s *ConfigService) DeleteInbound(ctx context.Context, id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	inbound, err := s.inboundRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	inboundSnapshot := *inbound
	if inbound.SubExposed != nil {
		subExp := *inbound.SubExposed
		inboundSnapshot.SubExposed = &subExp
	}

	type userTagPatch struct {
		orig         domain.User
		newTags      string
		newLegacyTag string
	}
	var affectedUsers []userTagPatch
	if s.userRepo != nil && strings.TrimSpace(inbound.Tag) != "" {
		users, listErr := s.userRepo.ListAll(ctx)
		if listErr != nil {
			return fmt.Errorf("list users before deleting inbound %q failed: %w", inbound.Tag, listErr)
		}
		deletedSet := map[string]struct{}{strings.TrimSpace(inbound.Tag): {}}
		for _, u := range users {
			newTags, newLegacyTag, changed := domain.FilterDeletedInboundTags(u.InboundTags, u.InboundTag, deletedSet)
			if !changed {
				continue
			}
			affectedUsers = append(affectedUsers, userTagPatch{
				orig:         u,
				newTags:      newTags,
				newLegacyTag: newLegacyTag,
			})
		}
	}

	if err := s.inboundRepo.Delete(ctx, id); err != nil {
		return err
	}

	var updatedSnapshots []domain.User
	if len(affectedUsers) > 0 {
		for _, patch := range affectedUsers {
			updated := patch.orig
			updated.InboundTags = patch.newTags
			updated.InboundTag = patch.newLegacyTag
			updated.UpdatedAt = time.Now()
			if err := s.userRepo.Update(ctx, &updated); err != nil {
				compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
				defer cancel()
				for _, prevUser := range updatedSnapshots {
					if rbErr := s.userRepo.Update(compCtx, &prevUser); rbErr != nil {
						slog.Error("compensation: failed to restore user inbound tags after user update failure",
							slog.Uint64("user_id", uint64(prevUser.ID)),
							slog.Any("error", rbErr))
					}
				}
				if rbErr := s.inboundRepo.Create(compCtx, &inboundSnapshot); rbErr != nil {
					slog.Error("compensation: failed to restore deleted inbound after user update failure",
						slog.Uint64("inbound_id", uint64(inboundSnapshot.ID)),
						slog.String("tag", inboundSnapshot.Tag),
						slog.Any("error", rbErr))
				}
				return fmt.Errorf("cleanup user %d inbound tags for %q failed: %w", patch.orig.ID, inbound.Tag, err)
			}
			updatedSnapshots = append(updatedSnapshots, patch.orig)
		}
	}

	if inbound.NodeID != 0 {
		s.invalidateNodeCache(inbound.NodeID)
		return nil
	}
	if err := s.recompileAndApplyLocked(ctx, fmt.Sprintf("删除入站节点 %s", inbound.Tag)); err != nil {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		if rbErr := s.inboundRepo.Create(compCtx, &inboundSnapshot); rbErr != nil {
			slog.Error("compensation: failed to restore deleted inbound in db after recompile failure",
				slog.Uint64("inbound_id", uint64(inboundSnapshot.ID)),
				slog.String("tag", inboundSnapshot.Tag),
				slog.Any("error", rbErr))
		}
		for _, prevUser := range updatedSnapshots {
			if rbErr := s.userRepo.Update(compCtx, &prevUser); rbErr != nil {
				slog.Error("compensation: failed to restore user inbound tags after delete inbound rollback",
					slog.Uint64("user_id", uint64(prevUser.ID)),
					slog.Any("error", rbErr))
			}
		}
		return err
	}
	return nil
}

func (s *ConfigService) SyncUserToFile(ctx context.Context, authorizedTags []string, user *domain.User, isDelete bool) error {
	return s.SaveConfigQuietly(ctx, fmt.Sprintf("静默同步用户 %s 节点授权", user.Email))
}
