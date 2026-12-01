package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"panel/internal/domain"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GORMNodeRepository struct {
	db     *gorm.DB
	readDB *gorm.DB
}

var _ domain.NodeRepository = (*GORMNodeRepository)(nil)

func NewNodeRepository(db *gorm.DB) *GORMNodeRepository {
	return &GORMNodeRepository{db: db, readDB: db}
}

// WithReadDB injects the concurrent read-only DB pool (defaults to write db when nil).
func (r *GORMNodeRepository) WithReadDB(readDB *gorm.DB) *GORMNodeRepository {
	if readDB != nil {
		r.readDB = readDB
	}
	return r
}

func (r *GORMNodeRepository) reader() *gorm.DB {
	if r.readDB != nil {
		return r.readDB
	}
	return r.db
}

func nodeTrafficDailyOnConflictClause(updates map[string]interface{}) clause.OnConflict {
	return clause.OnConflict{
		Columns:   []clause.Column{{Name: "node_id"}, {Name: "date"}},
		DoUpdates: clause.Assignments(updates),
	}
}

func (r *GORMNodeRepository) Create(ctx context.Context, node *domain.Node) error {
	return r.db.WithContext(ctx).Create(node).Error
}

// Update persists admin metadata, token credentials, and quota policy without overwriting heartbeat or cycle traffic counters.
func (r *GORMNodeRepository) Update(ctx context.Context, node *domain.Node) error {
	updates := map[string]interface{}{
		"name":                node.Name,
		"host":                node.Host,
		"region":              node.Region,
		"token_hash":          node.TokenHash,
		"token_prefix":        node.TokenPrefix,
		"enabled":             node.Enabled,
		"desired_state":       node.DesiredState,
		"auto_state_reason":   node.AutoStateReason,
		"remark":              node.Remark,
		"traffic_limit_bytes": node.TrafficLimitBytes,
		"billing_reset_day":   node.BillingResetDay,
		"traffic_count_mode":  node.TrafficCountMode,
		"traffic_multiplier":  node.TrafficMultiplier,
		"warn_threshold_pct":  node.WarnThresholdPct,
		"drain_threshold_pct": node.DrainThresholdPct,
		"break_threshold_pct": node.BreakThresholdPct,
		"updated_at":          node.UpdatedAt,
	}
	if node.DirectSubEnabled != nil {
		updates["direct_sub_enabled"] = *node.DirectSubEnabled
	}
	res := r.db.WithContext(ctx).Model(&domain.Node{}).
		Where("id = ?", node.ID).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateHeartbeat atomically records agent heartbeat metadata, NIC traffic deltas, and daily NIC traffic logs.
func (r *GORMNodeRepository) UpdateHeartbeat(ctx context.Context, nodeID uint, req *domain.AgentSyncRequest, seenAt time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"last_seen_at":     seenAt,
			"updated_at":       seenAt,
			"agent_version":    req.AgentVersion,
			"xray_version":     req.XrayVersion,
			"last_config_hash": req.ConfigHash,
			"last_users_hash":  req.UsersHash,
			"last_sync_error":  req.LastError,
		}
		var nicUp, nicDown int64
		if req.HostMetrics != nil {
			updates["cpu_percent"] = req.HostMetrics.CPUPercent
			updates["mem_percent"] = req.HostMetrics.MemPercent
			nicUp = maxZero64(req.HostMetrics.NicUpDelta)
			nicDown = maxZero64(req.HostMetrics.NicDownDelta)
			if nicUp > 0 {
				updates["nic_up_bytes"] = gorm.Expr("nic_up_bytes + ?", nicUp)
				updates["cycle_nic_up_bytes"] = gorm.Expr("cycle_nic_up_bytes + ?", nicUp)
			}
			if nicDown > 0 {
				updates["nic_down_bytes"] = gorm.Expr("nic_down_bytes + ?", nicDown)
				updates["cycle_nic_down_bytes"] = gorm.Expr("cycle_nic_down_bytes + ?", nicDown)
			}
		}
		res := tx.Model(&domain.Node{}).Where("id = ?", nodeID).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domain.ErrNotFound
		}

		if nicUp > 0 || nicDown > 0 {
			daily := domain.NodeTrafficDaily{
				NodeID:       nodeID,
				Date:         seenAt.Format("2006-01-02"),
				NicUpBytes:   nicUp,
				NicDownBytes: nicDown,
				UpdatedAt:    seenAt,
			}
			if err := tx.Clauses(nodeTrafficDailyOnConflictClause(map[string]interface{}{
				"nic_up_bytes":   gorm.Expr("node_traffic_dailies.nic_up_bytes + excluded.nic_up_bytes"),
				"nic_down_bytes": gorm.Expr("node_traffic_dailies.nic_down_bytes + excluded.nic_down_bytes"),
				"updated_at":     seenAt,
			})).Create(&daily).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *GORMNodeRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("node_id = ?", id).Delete(&domain.NodeTrafficBatch{}).Error; err != nil {
			return fmt.Errorf("delete node traffic batches: %w", err)
		}
		if err := tx.Where("node_id = ?", id).Delete(&domain.NodeTrafficDaily{}).Error; err != nil {
			return fmt.Errorf("delete node traffic dailies: %w", err)
		}
		res := tx.Delete(&domain.Node{}, id)
		if res.Error != nil {
			return fmt.Errorf("delete node: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// DeleteCascade atomically deletes a managed node, its bound inbounds, exact user inbound tag references,
// and node traffic tables within a single SQLite transaction.
func (r *GORMNodeRepository) DeleteCascade(ctx context.Context, id uint) ([]string, error) {
	if id == 0 {
		return nil, domain.ErrNotFound
	}

	deletedTags := make([]string, 0)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing domain.Node
		if err := tx.Select("id").First(&existing, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load node for cascade delete: %w", err)
		}

		var boundInbounds []domain.Inbound
		if err := tx.Select("id", "tag").Where("node_id = ?", id).Order("id ASC").Find(&boundInbounds).Error; err != nil {
			return fmt.Errorf("list node bound inbounds: %w", err)
		}

		deletedSet := make(map[string]struct{}, len(boundInbounds))
		for _, inb := range boundInbounds {
			tag := strings.TrimSpace(inb.Tag)
			if tag == "" {
				continue
			}
			if _, seen := deletedSet[tag]; !seen {
				deletedSet[tag] = struct{}{}
				deletedTags = append(deletedTags, tag)
			}
		}

		if len(boundInbounds) > 0 {
			if err := tx.Where("node_id = ?", id).Delete(&domain.Inbound{}).Error; err != nil {
				return fmt.Errorf("delete node bound inbounds: %w", err)
			}
		}

		if len(deletedSet) > 0 {
			var users []domain.User
			if err := tx.Select("id", "inbound_tag", "inbound_tags").
				Where("inbound_tags <> '' OR inbound_tag <> ''").
				Find(&users).Error; err != nil {
				return fmt.Errorf("list users for inbound tag cleanup: %w", err)
			}
			patches := make([]userInboundTagPatch, 0, len(users))
			for _, u := range users {
				newTags, newLegacyTag, changed := domain.FilterDeletedInboundTags(u.InboundTags, u.InboundTag, deletedSet)
				if !changed {
					continue
				}
				patches = append(patches, userInboundTagPatch{
					id:          u.ID,
					inboundTags: newTags,
					inboundTag:  newLegacyTag,
				})
			}
			if len(patches) > 0 {
				if err := batchUpdateUserInboundTags(tx, patches); err != nil {
					return fmt.Errorf("cleanup user inbound tags in batch: %w", err)
				}
			}
		}

		if err := tx.Where("node_id = ?", id).Delete(&domain.NodeTrafficBatch{}).Error; err != nil {
			return fmt.Errorf("delete node traffic batches: %w", err)
		}
		if err := tx.Where("node_id = ?", id).Delete(&domain.NodeTrafficDaily{}).Error; err != nil {
			return fmt.Errorf("delete node traffic dailies: %w", err)
		}
		res := tx.Delete(&domain.Node{}, id)
		if res.Error != nil {
			return fmt.Errorf("delete node: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deletedTags, nil
}

func (r *GORMNodeRepository) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	var node domain.Node
	err := r.reader().WithContext(ctx).First(&node, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &node, nil
}

func (r *GORMNodeRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Node, error) {
	var node domain.Node
	err := r.reader().WithContext(ctx).Where("token_hash = ?", tokenHash).First(&node).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &node, nil
}

func (r *GORMNodeRepository) ListAll(ctx context.Context) ([]domain.Node, error) {
	var nodes []domain.Node
	err := r.reader().WithContext(ctx).Order("id ASC").Find(&nodes).Error
	return nodes, err
}

func (r *GORMNodeRepository) CountInbounds(ctx context.Context, nodeID uint) (int64, error) {
	var count int64
	err := r.reader().WithContext(ctx).Model(&domain.Inbound{}).Where("node_id = ?", nodeID).Count(&count).Error
	return count, err
}

// ApplyNodeTrafficBatch atomically deduplicates (node_id, batch_id) and accumulates user, inbound, traffic log, and node counters.
func (r *GORMNodeRepository) ApplyNodeTrafficBatch(
	ctx context.Context,
	nodeID uint,
	batch *domain.AgentTrafficBatch,
	date string,
) (bool, []domain.User, error) {
	if batch == nil || strings.TrimSpace(batch.BatchID) == "" {
		return false, nil, nil
	}
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}

	now := time.Now()
	applied := false
	var affectedUsers []domain.User

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		dedup := domain.NodeTrafficBatch{
			NodeID:    nodeID,
			BatchID:   strings.TrimSpace(batch.BatchID),
			CreatedAt: now,
		}
		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "node_id"}, {Name: "batch_id"}},
			DoNothing: true,
		}).Create(&dedup)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			applied = false
			return nil
		}
		applied = true

		// 0. Query node inbounds once to authorize user attribution (enabled inbounds only) and scope inbound counters (all inbounds on nodeID).
		var nodeInbounds []domain.Inbound
		if err := tx.Select("tag", "enabled").Where("node_id = ?", nodeID).Find(&nodeInbounds).Error; err != nil {
			return err
		}
		enabledNodeTags := make(map[string]struct{}, len(nodeInbounds))
		allNodeTags := make(map[string]struct{}, len(nodeInbounds))
		for _, ib := range nodeInbounds {
			tag := strings.TrimSpace(ib.Tag)
			if tag == "" {
				continue
			}
			allNodeTags[tag] = struct{}{}
			if ib.Enabled {
				enabledNodeTags[tag] = struct{}{}
			}
		}

		// 1. Merge per-user deltas and filter strictly to users authorized on this nodeID's enabled inbounds
		rawEmails := make([]string, 0, len(batch.Users))
		rawUserDeltas := make(map[string]domain.UserTrafficDelta, len(batch.Users))
		for _, d := range batch.Users {
			email := strings.TrimSpace(d.Email)
			up := maxZero64(d.UpBytes)
			down := maxZero64(d.DownBytes)
			if email == "" || (up == 0 && down == 0) {
				continue
			}
			if existing, ok := rawUserDeltas[email]; ok {
				existing.Up += up
				existing.Down += down
				rawUserDeltas[email] = existing
			} else {
				rawEmails = append(rawEmails, email)
				rawUserDeltas[email] = domain.UserTrafficDelta{Email: email, Up: up, Down: down}
			}
		}

		authorizedEmails := make([]string, 0, len(rawEmails))
		authorizedDeltaMap := make(map[string]domain.UserTrafficDelta, len(rawEmails))
		if len(rawEmails) > 0 {
			candidateUsers, err := findUsersByEmailsChunked(tx, rawEmails, "email", "inbound_tag", "inbound_tags")
			if err != nil {
				return err
			}
			allowedSet := make(map[string]struct{}, len(candidateUsers))
			for _, u := range candidateUsers {
				for _, tag := range u.GetInboundTagList() {
					if _, ok := enabledNodeTags[tag]; ok {
						allowedSet[u.Email] = struct{}{}
						break
					}
				}
			}
			for _, email := range rawEmails {
				d := rawUserDeltas[email]
				if _, ok := allowedSet[email]; !ok {
					slog.Warn("ignoring unauthorized or unknown user traffic delta from remote node",
						slog.Uint64("node_id", uint64(nodeID)),
						slog.String("batch_id", dedup.BatchID),
						slog.String("email", email),
						slog.Int64("up_bytes", d.Up),
						slog.Int64("down_bytes", d.Down),
					)
					continue
				}
				authorizedEmails = append(authorizedEmails, email)
				authorizedDeltaMap[email] = d
			}
		}

		if len(authorizedEmails) > 0 {
			userRows := make([]trafficDeltaRow, 0, len(authorizedEmails))
			for _, email := range authorizedEmails {
				d := authorizedDeltaMap[email]
				userRows = append(userRows, trafficDeltaRow{key: email, up: d.Up, down: d.Down})
			}
			if err := batchIncrementTraffic(tx, "users", "email", userRows, now, ""); err != nil {
				return err
			}

			var findErr error
			affectedUsers, findErr = findUsersByEmailsChunked(tx, authorizedEmails)
			if findErr != nil {
				return findErr
			}
			logsToUpsert := make([]domain.TrafficLog, 0, len(affectedUsers))
			for _, u := range affectedUsers {
				d, ok := authorizedDeltaMap[u.Email]
				if !ok || (d.Up == 0 && d.Down == 0) {
					continue
				}
				logsToUpsert = append(logsToUpsert, domain.TrafficLog{
					UserID:    u.ID,
					UserEmail: u.Email,
					UpBytes:   d.Up,
					DownBytes: d.Down,
					Date:      date,
					CreatedAt: now,
				})
			}
			if len(logsToUpsert) > 0 {
				if err := tx.Clauses(trafficLogOnConflictClause()).CreateInBatches(logsToUpsert, 200).Error; err != nil {
					return err
				}
			}
		}

		// 2. Accumulate per-inbound deltas scoped strictly to nodeID using chunked CASE UPDATE
		var nodeXrayUp, nodeXrayDown int64
		validInboundTags := make([]string, 0, len(batch.Inbounds))
		validInboundMap := make(map[string]domain.InboundTrafficDelta, len(batch.Inbounds))
		for _, d := range batch.Inbounds {
			tag := strings.TrimSpace(d.Tag)
			up := maxZero64(d.UpBytes)
			down := maxZero64(d.DownBytes)
			if tag == "" || (up == 0 && down == 0) {
				continue
			}
			if _, ok := allNodeTags[tag]; !ok {
				slog.Warn("ignoring unauthorized inbound traffic delta from remote node",
					slog.Uint64("node_id", uint64(nodeID)),
					slog.String("batch_id", dedup.BatchID),
					slog.String("tag", tag),
					slog.Int64("up_bytes", up),
					slog.Int64("down_bytes", down),
				)
				continue
			}
			if existing, ok := validInboundMap[tag]; ok {
				existing.Up += up
				existing.Down += down
				validInboundMap[tag] = existing
			} else {
				validInboundTags = append(validInboundTags, tag)
				validInboundMap[tag] = domain.InboundTrafficDelta{Tag: tag, Up: up, Down: down}
			}
			nodeXrayUp += up
			nodeXrayDown += down
		}
		if len(validInboundTags) > 0 {
			inboundRows := make([]trafficDeltaRow, 0, len(validInboundTags))
			for _, tag := range validInboundTags {
				d := validInboundMap[tag]
				inboundRows = append(inboundRows, trafficDeltaRow{key: tag, up: d.Up, down: d.Down})
			}
			if err := batchIncrementTraffic(tx, "inbounds", "tag", inboundRows, now, "node_id = ?", nodeID); err != nil {
				return err
			}
		}

		// 3. Accumulate Node Xray totals, cycle totals, and daily log
		if nodeXrayUp > 0 || nodeXrayDown > 0 {
			if err := tx.Model(&domain.Node{}).
				Where("id = ?", nodeID).
				Updates(map[string]interface{}{
					"xray_up_bytes":         gorm.Expr("xray_up_bytes + ?", nodeXrayUp),
					"xray_down_bytes":       gorm.Expr("xray_down_bytes + ?", nodeXrayDown),
					"cycle_xray_up_bytes":   gorm.Expr("cycle_xray_up_bytes + ?", nodeXrayUp),
					"cycle_xray_down_bytes": gorm.Expr("cycle_xray_down_bytes + ?", nodeXrayDown),
					"updated_at":            now,
				}).Error; err != nil {
				return err
			}

			daily := domain.NodeTrafficDaily{
				NodeID:        nodeID,
				Date:          date,
				XrayUpBytes:   nodeXrayUp,
				XrayDownBytes: nodeXrayDown,
				UpdatedAt:     now,
			}
			if err := tx.Clauses(nodeTrafficDailyOnConflictClause(map[string]interface{}{
				"xray_up_bytes":   gorm.Expr("node_traffic_dailies.xray_up_bytes + excluded.xray_up_bytes"),
				"xray_down_bytes": gorm.Expr("node_traffic_dailies.xray_down_bytes + excluded.xray_down_bytes"),
				"updated_at":      now,
			})).Create(&daily).Error; err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return false, nil, err
	}
	return applied, affectedUsers, nil
}

// UpdateAutoState updates desired_state and auto_state_reason for a node.
func (r *GORMNodeRepository) UpdateAutoState(ctx context.Context, nodeID uint, desiredState, reason string) error {
	res := r.db.WithContext(ctx).Model(&domain.Node{}).
		Where("id = ?", nodeID).
		Updates(map[string]interface{}{
			"desired_state":     desiredState,
			"auto_state_reason": reason,
			"updated_at":        time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ResetCycleTraffic atomically zeros cycle counters and optionally sets last_reset_month and restores active state.
func (r *GORMNodeRepository) ResetCycleTraffic(ctx context.Context, nodeID uint, resetMonth int, restoreActive bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var node domain.Node
		if err := tx.First(&node, nodeID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domain.ErrNotFound
			}
			return err
		}

		now := time.Now()
		updates := map[string]interface{}{
			"cycle_xray_up_bytes":   0,
			"cycle_xray_down_bytes": 0,
			"cycle_nic_up_bytes":    0,
			"cycle_nic_down_bytes":  0,
			"updated_at":            now,
		}
		if resetMonth > 0 {
			updates["last_reset_month"] = resetMonth
		}
		if restoreActive && (domain.IsAutoQuotaStateReason(node.AutoStateReason) || (node.DesiredState == domain.NodeStateActive && node.AutoStateReason == domain.AutoReasonManual)) {
			updates["desired_state"] = domain.NodeStateActive
			updates["auto_state_reason"] = ""
		}

		return tx.Model(&domain.Node{}).Where("id = ?", nodeID).Updates(updates).Error
	})
}

// ListRecentDailyTraffic returns up to days most recent daily traffic records for a node, newest first.
func (r *GORMNodeRepository) ListRecentDailyTraffic(ctx context.Context, nodeID uint, days int) ([]domain.NodeTrafficDaily, error) {
	if days <= 0 {
		days = 7
	}
	var logs []domain.NodeTrafficDaily
	err := r.reader().WithContext(ctx).
		Where("node_id = ?", nodeID).
		Order("date DESC").
		Limit(days).
		Find(&logs).Error
	return logs, err
}

// ListRecentDailyTrafficByNodes batch-loads up to days most recent daily traffic records per node, newest first.
func (r *GORMNodeRepository) ListRecentDailyTrafficByNodes(ctx context.Context, nodeIDs []uint, days int) (map[uint][]domain.NodeTrafficDaily, error) {
	if days <= 0 {
		days = 7
	}
	result := make(map[uint][]domain.NodeTrafficDaily)
	if len(nodeIDs) == 0 {
		return result, nil
	}

	seen := make(map[uint]struct{}, len(nodeIDs))
	uniqueIDs := make([]uint, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	const rawWindowSQL = `
		SELECT id, node_id, date, xray_up_bytes, xray_down_bytes, nic_up_bytes, nic_down_bytes, updated_at
		FROM (
			SELECT id, node_id, date, xray_up_bytes, xray_down_bytes, nic_up_bytes, nic_down_bytes, updated_at,
			       ROW_NUMBER() OVER (PARTITION BY node_id ORDER BY date DESC) AS rn
			FROM node_traffic_dailies
			WHERE node_id IN ?
		)
		WHERE rn <= ?
		ORDER BY node_id ASC, date DESC
	`

	for start := 0; start < len(uniqueIDs); start += trafficUpdateBatchSize {
		end := start + trafficUpdateBatchSize
		if end > len(uniqueIDs) {
			end = len(uniqueIDs)
		}
		var rows []domain.NodeTrafficDaily
		if err := r.reader().WithContext(ctx).Raw(rawWindowSQL, uniqueIDs[start:end], days).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.NodeID] = append(result[row.NodeID], row)
		}
	}
	return result, nil
}

func (r *GORMNodeRepository) PruneBatchesBefore(ctx context.Context, before time.Time) error {
	return r.db.WithContext(ctx).Where("created_at < ?", before).Delete(&domain.NodeTrafficBatch{}).Error
}

// UpdateNodeConfig atomically persists per-node outbounds, routing, and DNS JSON blobs using a strict column whitelist.
func (r *GORMNodeRepository) UpdateNodeConfig(ctx context.Context, nodeID uint, outboundsJSON, routingJSON, dnsJSON string) error {
	res := r.db.WithContext(ctx).Model(&domain.Node{}).
		Where("id = ?", nodeID).
		Updates(map[string]interface{}{
			"outbounds_json": outboundsJSON,
			"routing_json":   routingJSON,
			"dns_json":       dnsJSON,
			"updated_at":     time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func maxZero64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
