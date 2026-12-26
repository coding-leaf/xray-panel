package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"panel/internal/domain"

	"github.com/google/uuid"
)

func createCompensatingContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

// compensateXrayUsers performs best-effort Saga rollback on Xray runtime users:
// removing removeEmail from removeTags (reverse order) and optionally re-adding restoreUser on restoreTags.
func (s *UserService) compensateXrayUsers(
	compCtx context.Context,
	removeTags []string,
	removeEmail string,
	restoreTags []string,
	restoreUser *domain.User,
	restorePreRemoveEmail string,
	reason string,
) {
	if s.xrayManager == nil {
		return
	}
	for i := len(removeTags) - 1; i >= 0; i-- {
		t := removeTags[i]
		if err := s.xrayManager.RemoveUser(compCtx, t, removeEmail); err != nil && !IsXrayIgnorableRemoveError(err) {
			slog.Warn("compensation: failed to remove user from xray inbound",
				slog.String("reason", reason),
				slog.String("inbound", t),
				slog.String("email", removeEmail),
				slog.Any("error", err))
		}
	}
	if restoreUser != nil && restoreUser.IsActive() {
		for _, t := range restoreTags {
			if restorePreRemoveEmail != "" {
				if err := s.xrayManager.RemoveUser(compCtx, t, restorePreRemoveEmail); err != nil && !IsXrayIgnorableRemoveError(err) {
					slog.Warn("compensation: failed to remove user before restoring snapshot",
						slog.String("reason", reason),
						slog.String("inbound", t),
						slog.String("email", restorePreRemoveEmail),
						slog.Any("error", err))
				}
			}
			if err := s.xrayManager.AddUser(compCtx, t, restoreUser); err != nil && !isXrayIgnorableAddUserError(err) {
				slog.Error("compensation: failed to re-add snapshot to xray",
					slog.String("reason", reason),
					slog.String("inbound", t),
					slog.String("email", restoreUser.Email),
					slog.Any("error", err))
			}
		}
	}
}

func (s *UserService) CreateUser(ctx context.Context, dto CreateUserDTO) (*domain.User, error) {
	existing, err := s.userRepo.GetByEmail(ctx, dto.Email)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("check existing user failed: %w", err)
	}
	if existing != nil {
		return nil, fmt.Errorf("%w: 用户名/邮箱已存在", domain.ErrAlreadyExists)
	}

	tags := dto.InboundTags
	if len(tags) == 0 && dto.InboundTag != "" {
		tags = []string{dto.InboundTag}
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("%w: 请至少选择一个归属的入站节点", domain.ErrInvalidInput)
	}

	subToken := dto.SubToken
	if subToken != "" {
		if !isValidSubToken(subToken) {
			return nil, fmt.Errorf("%w: sub token must be at least 8 alphanumeric characters", domain.ErrInvalidInput)
		}
		existingToken, err := s.userRepo.GetBySubToken(ctx, subToken)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("check existing sub token failed: %w", err)
		}
		if existingToken != nil {
			return nil, fmt.Errorf("%w: 订阅 Token 已被占用", domain.ErrAlreadyExists)
		}
	} else {
		tokenBytes := make([]byte, 16)
		if _, err := rand.Read(tokenBytes); err != nil {
			return nil, fmt.Errorf("generate sub token failed: %w", err)
		}
		subToken = hex.EncodeToString(tokenBytes)
	}

	userUUID := dto.UUID
	if userUUID != "" {
		if _, err := uuid.Parse(userUUID); err != nil {
			return nil, fmt.Errorf("%w: invalid uuid format: %w", domain.ErrInvalidInput, err)
		}
		existingUUID, err := s.userRepo.GetByUUID(ctx, userUUID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("check existing uuid failed: %w", err)
		}
		if existingUUID != nil {
			return nil, fmt.Errorf("%w: UUID 已被占用", domain.ErrAlreadyExists)
		}
	} else {
		userUUID = uuid.New().String()
	}

	var expireTime int64 = 0
	if dto.ExpireTime > 0 {
		expireTime = dto.ExpireTime
	} else if dto.ExpireDays > 0 {
		expireTime = time.Now().AddDate(0, 0, dto.ExpireDays).UnixMilli()
	}

	user := &domain.User{
		UUID:        userUUID,
		Email:       dto.Email,
		InboundTag:  tags[0],
		InboundTags: strings.Join(tags, ","),
		Flow:        dto.Flow,
		SubToken:    subToken,
		Remark:      dto.Remark,
		TotalBytes:  dto.TotalBytes,
		ExpireTime:  expireTime,
		ResetDay:    dto.ResetDay,
		IPLimit:     dto.IPLimit,
		Enabled:     true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if s.inboundRepo != nil {
		for _, t := range tags {
			inb, err := s.inboundRepo.GetByTag(ctx, t)
			if errors.Is(err, domain.ErrNotFound) || (err == nil && inb == nil) {
				return nil, fmt.Errorf("%w: 入站节点 %s 不存在", domain.ErrNotFound, t)
			}
			if err != nil {
				return nil, fmt.Errorf("check inbound %s failed: %w", t, err)
			}
		}
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("create user in db failed: %w", err)
	}

	// 1. gRPC 热同步到所有已选节点内存，维护 addedTags 用于 Saga 反向补偿
	addedTags := make([]string, 0, len(tags))
	if s.xrayManager != nil {
		for _, t := range tags {
			if err := s.xrayManager.AddUser(ctx, t, user); err != nil {
				if isXrayIgnorableAddUserError(err) {
					continue
				}
				compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
				defer cancel()
				s.compensateXrayUsers(compCtx, addedTags, user.Email, nil, nil, "", "create_add_failed")
				if dErr := s.userRepo.Delete(compCtx, user.ID); dErr != nil {
					slog.Error("compensation: failed to delete orphan user from database", slog.Uint64("user_id", uint64(user.ID)), slog.Any("error", dErr))
				}
				return nil, fmt.Errorf("add user to xray inbound %s failed: %w", t, err)
			}
			addedTags = append(addedTags, t)
		}
	}

	// 2. 双向同步持久化回写 config.json 物理文件（纯远端用户跳过 Master 本机重编译）
	if s.needsMasterConfigSync(ctx, tags) {
		if err := s.configSvc.SyncUserToFile(ctx, tags, user, false); err != nil {
			compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
			defer cancel()
			s.compensateXrayUsers(compCtx, addedTags, user.Email, nil, nil, "", "create_sync_failed")
			if dErr := s.userRepo.Delete(compCtx, user.ID); dErr != nil {
				slog.Error("compensation: failed to delete orphan user from database", slog.Uint64("user_id", uint64(user.ID)), slog.Any("error", dErr))
			}
			return nil, fmt.Errorf("sync user to config file failed: %w", err)
		}
	}

	s.invalidateNodeCache()
	user.OnlineIPs = make([]string, 0)
	return user, nil
}

func preserveUserUpdateDTO(u *domain.User, enabled bool) domain.UpdateUserDTO {
	return domain.UpdateUserDTO{
		Remark:      u.Remark,
		InboundTags: u.GetInboundTagList(),
		InboundTag:  u.InboundTag,
		Flow:        u.Flow,
		TotalBytes:  u.TotalBytes,
		ExpireTime:  u.ExpireTime,
		ResetDay:    u.ResetDay,
		IPLimit:     u.IPLimit,
		Enabled:     &enabled,
	}
}

// SetUserEnabled 仅切换用户启用状态，完整保留配额、到期时间、流控与备注等既有字段。
func (s *UserService) SetUserEnabled(ctx context.Context, id uint, enabled bool) (*domain.User, error) {
	u, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, domain.ErrNotFound
	}
	return s.updateUser(ctx, id, preserveUserUpdateDTO(u, enabled), true)
}

func (s *UserService) UpdateUser(ctx context.Context, id uint, dto domain.UpdateUserDTO) (*domain.User, error) {
	return s.updateUser(ctx, id, dto, true)
}

func (s *UserService) validateUserUpdateUniqueness(ctx context.Context, oldUser *domain.User, dto domain.UpdateUserDTO) error {
	if dto.Email != "" && dto.Email != oldUser.Email {
		existing, err := s.userRepo.GetByEmail(ctx, dto.Email)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("check existing email failed: %w", err)
		}
		if existing != nil && existing.ID != oldUser.ID {
			return fmt.Errorf("%w: 用户名/邮箱已被占用", domain.ErrAlreadyExists)
		}
	}
	if dto.UUID != "" && dto.UUID != oldUser.UUID {
		if _, err := uuid.Parse(dto.UUID); err != nil {
			return fmt.Errorf("%w: invalid uuid format: %w", domain.ErrInvalidInput, err)
		}
		existing, err := s.userRepo.GetByUUID(ctx, dto.UUID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("check existing uuid failed: %w", err)
		}
		if existing != nil && existing.ID != oldUser.ID {
			return fmt.Errorf("%w: UUID 已被占用", domain.ErrAlreadyExists)
		}
	}
	if dto.SubToken != "" && dto.SubToken != oldUser.SubToken {
		if !isValidSubToken(dto.SubToken) {
			return fmt.Errorf("%w: sub token must be at least 8 alphanumeric characters", domain.ErrInvalidInput)
		}
		existing, err := s.userRepo.GetBySubToken(ctx, dto.SubToken)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("check existing sub token failed: %w", err)
		}
		if existing != nil && existing.ID != oldUser.ID {
			return fmt.Errorf("%w: 订阅 Token 已被占用", domain.ErrAlreadyExists)
		}
	}
	return nil
}

func (s *UserService) syncXrayForUserUpdate(ctx context.Context, oldSnapshot, updatedUser *domain.User, oldTags, newTags []string, emailChanged bool) error {
	if s.xrayManager == nil {
		return nil
	}
	newTagSet := make(map[string]bool, len(newTags))
	for _, t := range newTags {
		newTagSet[t] = true
	}
	for _, oldT := range oldTags {
		if newTagSet[oldT] {
			continue
		}
		if err := s.xrayManager.RemoveUser(ctx, oldT, oldSnapshot.Email); err != nil {
			if !IsXrayIgnorableRemoveError(err) {
				return fmt.Errorf("remove user from old xray inbound %s failed: %w", oldT, err)
			}
			slog.InfoContext(ctx, "ignored harmless error removing user from absent or clean inbound",
				slog.String("inbound", oldT), slog.String("email", oldSnapshot.Email), slog.Any("error", err))
		}
		if emailChanged {
			_ = s.xrayManager.RemoveUser(ctx, oldT, updatedUser.Email)
		}
	}

	if !updatedUser.IsActive() {
		for _, newT := range newTags {
			if err := s.xrayManager.RemoveUser(ctx, newT, oldSnapshot.Email); err != nil {
				if !IsXrayIgnorableRemoveError(err) {
					return fmt.Errorf("remove inactive user from xray inbound %s failed: %w", newT, err)
				}
				slog.InfoContext(ctx, "ignored harmless error removing inactive user from absent or clean inbound",
					slog.String("inbound", newT), slog.String("email", oldSnapshot.Email), slog.Any("error", err))
			}
			if emailChanged {
				_ = s.xrayManager.RemoveUser(ctx, newT, updatedUser.Email)
			}
		}
		return nil
	}

	for _, newT := range newTags {
		if err := s.xrayManager.RemoveUser(ctx, newT, oldSnapshot.Email); err != nil && !IsXrayIgnorableRemoveError(err) {
			return fmt.Errorf("remove existing user before update from xray inbound %s failed: %w", newT, err)
		}
		if emailChanged {
			_ = s.xrayManager.RemoveUser(ctx, newT, updatedUser.Email)
		}
		if err := s.xrayManager.AddUser(ctx, newT, updatedUser); err != nil && !isXrayIgnorableAddUserError(err) {
			return fmt.Errorf("add updated user to xray inbound %s failed: %w", newT, err)
		}
	}
	return nil
}

func (s *UserService) reconcileUserInboundsOnUpdate(ctx context.Context, oldSnapshot, updatedUser *domain.User) error {
	if s.inboundRepo == nil {
		return nil
	}

	oldTags := oldSnapshot.GetInboundTagList()
	persistedTagSet := make(map[string]struct{}, len(oldTags)+1)
	for _, t := range oldTags {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			persistedTagSet[trimmed] = struct{}{}
		}
	}
	if legacy := strings.TrimSpace(oldSnapshot.InboundTag); legacy != "" {
		persistedTagSet[legacy] = struct{}{}
	}

	seen := make(map[string]struct{})
	var candidates []string
	addCandidate := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if _, ok := seen[trimmed]; ok {
			return
		}
		seen[trimmed] = struct{}{}
		candidates = append(candidates, trimmed)
	}
	for _, t := range updatedUser.GetInboundTagList() {
		addCandidate(t)
	}
	addCandidate(updatedUser.InboundTag)

	missingSet := make(map[string]struct{})
	for _, t := range candidates {
		inb, err := s.inboundRepo.GetByTag(ctx, t)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				if _, existed := persistedTagSet[t]; existed {
					missingSet[t] = struct{}{}
					continue
				}
				return fmt.Errorf("%w: 入站节点 %s 不存在", domain.ErrNotFound, t)
			}
			return fmt.Errorf("check inbound %s failed: %w", t, err)
		}
		if inb == nil {
			if _, existed := persistedTagSet[t]; existed {
				missingSet[t] = struct{}{}
				continue
			}
			return fmt.Errorf("%w: 入站节点 %s 不存在", domain.ErrNotFound, t)
		}
	}

	if len(missingSet) > 0 {
		cleanedTags, cleanedLegacyTag, changed := domain.FilterDeletedInboundTags(updatedUser.InboundTags, updatedUser.InboundTag, missingSet)
		if changed {
			updatedUser.InboundTags = cleanedTags
			updatedUser.InboundTag = cleanedLegacyTag
			pruned := make([]string, 0, len(missingSet))
			for _, t := range candidates {
				if _, ok := missingSet[t]; ok {
					pruned = append(pruned, t)
				}
			}
			slog.WarnContext(ctx, "pruned orphaned inbound tags during user update",
				slog.Uint64("user_id", uint64(updatedUser.ID)),
				slog.String("email", updatedUser.Email),
				slog.Any("pruned_tags", pruned),
				slog.String("remaining_tags", updatedUser.InboundTags),
			)
		}
	}
	return nil
}

func (s *UserService) updateUser(ctx context.Context, id uint, dto domain.UpdateUserDTO, syncToFile bool) (*domain.User, error) {
	oldUser, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if oldUser == nil {
		return nil, domain.ErrNotFound
	}
	if err := s.validateUserUpdateUniqueness(ctx, oldUser, dto); err != nil {
		return nil, err
	}

	oldSnapshot := *oldUser
	oldTags := oldSnapshot.GetInboundTagList()

	updatedUser := *oldUser
	if dto.Email != "" {
		updatedUser.Email = dto.Email
	}
	if dto.UUID != "" {
		updatedUser.UUID = dto.UUID
	}
	if dto.SubToken != "" {
		updatedUser.SubToken = dto.SubToken
	}
	updatedUser.Remark = dto.Remark

	tags := dto.InboundTags
	if len(tags) == 0 && dto.InboundTag != "" {
		tags = []string{dto.InboundTag}
	}
	if len(tags) > 0 {
		updatedUser.InboundTags = strings.Join(tags, ",")
		if dto.InboundTag != "" {
			updatedUser.InboundTag = dto.InboundTag
		} else {
			updatedUser.InboundTag = tags[0]
		}
	}
	updatedUser.Flow = dto.Flow
	updatedUser.TotalBytes = dto.TotalBytes
	updatedUser.ExpireTime = dto.ExpireTime
	updatedUser.ResetDay = dto.ResetDay
	updatedUser.IPLimit = dto.IPLimit
	if dto.Enabled != nil {
		updatedUser.Enabled = *dto.Enabled
		if *dto.Enabled {
			// 管理员显式启用用户时自动解除临时 IP 限流挂起
			updatedUser.SuspendedUntil = 0
		}
	}
	updatedUser.UpdatedAt = time.Now()

	if err := s.reconcileUserInboundsOnUpdate(ctx, &oldSnapshot, &updatedUser); err != nil {
		return nil, err
	}

	newTags := updatedUser.GetInboundTagList()
	emailChanged := oldSnapshot.Email != updatedUser.Email

	if err := s.userRepo.Update(ctx, &updatedUser); err != nil {
		return nil, fmt.Errorf("update user in db failed: %w", err)
	}

	rollback := func() {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		s.compensateXrayUsers(compCtx, newTags, updatedUser.Email, oldTags, &oldSnapshot, oldSnapshot.Email, "update_rollback")
		if emailChanged && s.inboundRepo != nil {
			if _, err := s.cascadeUpdateSubRouteAllowedUsers(compCtx, updatedUser.Email, oldSnapshot.Email); err != nil {
				slog.Error("compensation: failed to restore subroute allowed users during update rollback",
					slog.Uint64("user_id", uint64(oldSnapshot.ID)),
					slog.String("from_email", updatedUser.Email),
					slog.String("to_email", oldSnapshot.Email),
					slog.Any("error", err),
				)
			}
		}
		if err := s.userRepo.Update(compCtx, &oldSnapshot); err != nil {
			slog.Error("compensation: failed to restore user snapshot in db during update rollback", slog.Uint64("user_id", uint64(oldSnapshot.ID)), slog.Any("error", err))
		}
		if syncToFile && s.needsMasterConfigSync(compCtx, oldTags, newTags) {
			if err := s.configSvc.SyncUserToFile(compCtx, oldTags, &oldSnapshot, false); err != nil {
				slog.Error("compensation: failed to restore user config file during update rollback",
					slog.Uint64("user_id", uint64(oldSnapshot.ID)),
					slog.String("email", oldSnapshot.Email),
					slog.Any("error", err),
				)
			}
		}
	}

	var modifiedSubRouteInbounds []domain.Inbound
	if emailChanged && s.inboundRepo != nil {
		modifiedSubRouteInbounds, err = s.cascadeUpdateSubRouteAllowedUsers(ctx, oldSnapshot.Email, updatedUser.Email)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("cascade update subroute allowed users failed: %w", err)
		}
	}

	if err := s.syncXrayForUserUpdate(ctx, &oldSnapshot, &updatedUser, oldTags, newTags, emailChanged); err != nil {
		rollback()
		return nil, err
	}

	syncMaster := syncToFile && s.needsMasterConfigSync(ctx, oldTags, newTags)
	if !syncMaster && syncToFile && s.configSvc != nil {
		for _, inb := range modifiedSubRouteInbounds {
			if inb.IsLocal() {
				syncMaster = true
				break
			}
		}
	}
	if syncMaster {
		if err := s.configSvc.SyncUserToFile(ctx, newTags, &updatedUser, false); err != nil {
			rollback()
			return nil, fmt.Errorf("sync updated user to config file failed: %w", err)
		}
	}

	if emailChanged {
		domain.RemoveUserRuntimeSpeed(oldSnapshot.Email)
		if s.onlineIPs != nil {
			s.onlineIPs.RemoveUser(oldSnapshot.Email)
		}
	}
	if s.onlineIPs != nil {
		s.onlineIPs.SetUserSuspendedUntil(updatedUser.Email, updatedUser.SuspendedUntil)
	}

	if len(modifiedSubRouteInbounds) > 0 {
		invalidatedNodes := make(map[uint]struct{}, len(modifiedSubRouteInbounds))
		for _, inb := range modifiedSubRouteInbounds {
			if inb.NodeID == 0 {
				continue
			}
			if _, ok := invalidatedNodes[inb.NodeID]; ok {
				continue
			}
			invalidatedNodes[inb.NodeID] = struct{}{}
			s.invalidateNode(inb.NodeID)
		}
	}
	s.invalidateNodeCache()
	s.populateUserRuntimeState(&updatedUser)
	return &updatedUser, nil
}
