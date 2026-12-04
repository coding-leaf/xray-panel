package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"panel/internal/domain"
)

func (s *UserService) DeleteUser(ctx context.Context, id uint) error {
	oldSnapshot, err := s.deleteUserNoSave(ctx, id)
	if err != nil {
		return err
	}

	if s.needsMasterConfigSync(ctx, oldSnapshot.GetInboundTagList()) {
		if err := s.configSvc.SyncUserToFile(ctx, nil, oldSnapshot, true); err != nil {
			compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
			defer cancel()
			s.compensateDeletedUser(compCtx, oldSnapshot)
			return fmt.Errorf("sync delete user to config file failed: %w", err)
		}
	}

	domain.RemoveUserRuntimeSpeed(oldSnapshot.Email)
	if s.onlineIPs != nil {
		s.onlineIPs.RemoveUser(oldSnapshot.Email)
	}
	s.cleanupUserOrphans(ctx, oldSnapshot)
	s.invalidateNodeCache()
	return nil
}

// deleteUserNoSave 执行单用户 Xray 热移除与 DB 删除（不触发写盘编译），返回已删除用户快照供批量落盘或 Saga 补偿
func (s *UserService) deleteUserNoSave(ctx context.Context, id uint) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, domain.ErrNotFound
	}

	oldSnapshot := *user
	tags := user.GetInboundTagList()

	removedTags := make([]string, 0, len(tags))
	rollbackXray := func() {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		s.compensateXrayUsers(compCtx, nil, "", removedTags, &oldSnapshot, "", "delete_rollback")
	}

	if s.xrayManager != nil {
		for _, t := range tags {
			if err := s.xrayManager.RemoveUser(ctx, t, user.Email); err != nil {
				if !IsXrayIgnorableRemoveError(err) {
					rollbackXray()
					return nil, fmt.Errorf("remove user from xray inbound %s failed: %w", t, err)
				}
				slog.InfoContext(ctx, "ignored harmless error removing user from absent or clean inbound during delete",
					slog.String("inbound", t), slog.String("email", user.Email), slog.Any("error", err))
			}
			removedTags = append(removedTags, t)
		}
	}

	if err := s.userRepo.Delete(ctx, id); err != nil {
		rollbackXray()
		return nil, fmt.Errorf("delete user from db failed: %w", err)
	}

	return &oldSnapshot, nil
}

func (s *UserService) compensateDeletedUser(compCtx context.Context, oldSnapshot *domain.User) {
	if oldSnapshot == nil {
		return
	}
	if cErr := s.userRepo.Create(compCtx, oldSnapshot); cErr != nil {
		slog.Error("compensation: failed to restore user in db during delete rollback",
			slog.Uint64("user_id", uint64(oldSnapshot.ID)), slog.String("email", oldSnapshot.Email), slog.Any("error", cErr))
	}
	s.compensateXrayUsers(compCtx, nil, "", oldSnapshot.GetInboundTagList(), oldSnapshot, "", "delete_sync_rollback")
}

func (s *UserService) cleanupUserOrphans(ctx context.Context, user *domain.User) {
	if user == nil {
		return
	}
	if s.ticketRepo != nil {
		if err := s.ticketRepo.DeleteByUserID(ctx, user.ID); err != nil {
			slog.Warn("failed to delete orphan tickets for deleted user",
				slog.Uint64("user_id", uint64(user.ID)), slog.String("email", user.Email), slog.Any("error", err))
		}
	}
	if s.trafficLogRepo != nil {
		if err := s.trafficLogRepo.DeleteByUser(ctx, user.ID, user.Email); err != nil {
			slog.Warn("failed to delete orphan traffic logs for deleted user",
				slog.Uint64("user_id", uint64(user.ID)), slog.String("email", user.Email), slog.Any("error", err))
		}
	}
}

func (s *UserService) BatchRenew(ctx context.Context, ids []uint, addDays int) error {
	if addDays == 0 {
		return nil
	}
	localTags, hasLocalTags := s.loadLocalInboundTagSet(ctx)
	var errs []error
	updatedCount := 0
	needMasterSync := false
	for _, id := range ids {
		u, err := s.userRepo.GetByID(ctx, id)
		if err != nil || u == nil {
			if err == nil {
				err = domain.ErrNotFound
			}
			errs = append(errs, fmt.Errorf("renew user %d get failed: %w", id, err))
			continue
		}
		now := time.Now().UnixMilli()
		var newExpireTime int64
		if u.ExpireTime <= 0 || u.ExpireTime < now {
			newExpireTime = time.Now().AddDate(0, 0, addDays).UnixMilli()
		} else {
			newExpireTime = time.UnixMilli(u.ExpireTime).AddDate(0, 0, addDays).UnixMilli()
		}
		dto := preserveUserUpdateDTO(u, u.Enabled)
		dto.ExpireTime = newExpireTime
		updated, err := s.updateUser(ctx, id, dto, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("renew user %d update failed: %w", id, err))
			continue
		}
		updatedCount++
		if !needMasterSync && (tagsContainLocal(u.GetInboundTagList(), localTags, hasLocalTags) || tagsContainLocal(updated.GetInboundTagList(), localTags, hasLocalTags)) {
			needMasterSync = true
		}
	}
	if updatedCount > 0 {
		if needMasterSync && s.configSvc != nil {
			if err := s.configSvc.SaveConfigQuietly(ctx, fmt.Sprintf("批量延期 %d 位用户同步配置", updatedCount)); err != nil {
				errs = append(errs, fmt.Errorf("save config quietly after batch renew failed: %w", err))
			}
		}
		s.invalidateNodeCache()
	}
	return errors.Join(errs...)
}

func (s *UserService) BatchResetTraffic(ctx context.Context, ids []uint) error {
	localTags, hasLocalTags := s.loadLocalInboundTagSet(ctx)
	var errs []error
	activeLocalChanged := 0
	resetCount := 0
	for _, id := range ids {
		user, err := s.resetTrafficNoSave(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("reset traffic user %d failed: %w", id, err))
			continue
		}
		resetCount++
		if user.IsActive() && tagsContainLocal(user.GetInboundTagList(), localTags, hasLocalTags) {
			activeLocalChanged++
		}
	}
	if activeLocalChanged > 0 && s.configSvc != nil {
		if err := s.configSvc.SaveConfigQuietly(ctx, fmt.Sprintf("批量重置 %d 位用户流量同步配置", activeLocalChanged)); err != nil {
			errs = append(errs, fmt.Errorf("save config quietly after batch reset traffic failed: %w", err))
		}
	}
	if resetCount > 0 {
		s.invalidateNodeCache()
	}
	return errors.Join(errs...)
}

func (s *UserService) BatchSetStatus(ctx context.Context, ids []uint, enabled bool) error {
	localTags, hasLocalTags := s.loadLocalInboundTagSet(ctx)
	var errs []error
	updatedCount := 0
	needMasterSync := false
	for _, id := range ids {
		u, err := s.userRepo.GetByID(ctx, id)
		if err != nil || u == nil {
			if err == nil {
				err = domain.ErrNotFound
			}
			errs = append(errs, fmt.Errorf("set status user %d get failed: %w", id, err))
			continue
		}
		dto := preserveUserUpdateDTO(u, enabled)
		updated, err := s.updateUser(ctx, id, dto, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("set status user %d update failed: %w", id, err))
			continue
		}
		updatedCount++
		if !needMasterSync && (tagsContainLocal(u.GetInboundTagList(), localTags, hasLocalTags) || tagsContainLocal(updated.GetInboundTagList(), localTags, hasLocalTags)) {
			needMasterSync = true
		}
	}
	if updatedCount > 0 {
		if needMasterSync && s.configSvc != nil {
			if err := s.configSvc.SaveConfigQuietly(ctx, fmt.Sprintf("批量更新 %d 位用户状态同步配置", updatedCount)); err != nil {
				errs = append(errs, fmt.Errorf("save config quietly after batch status failed: %w", err))
			}
		}
		s.invalidateNodeCache()
	}
	return errors.Join(errs...)
}

// BatchDelete 批量删除用户：循环内执行 Xray 热剔除与 DB 删除，统一执行 1 次写盘编译并清理孤儿记录
func (s *UserService) BatchDelete(ctx context.Context, ids []uint) error {
	localTags, hasLocalTags := s.loadLocalInboundTagSet(ctx)
	var errs []error
	deletedSnapshots := make([]*domain.User, 0, len(ids))
	needMasterSync := false
	for _, id := range ids {
		snap, err := s.deleteUserNoSave(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("delete user %d failed: %w", id, err))
			continue
		}
		deletedSnapshots = append(deletedSnapshots, snap)
		if !needMasterSync && tagsContainLocal(snap.GetInboundTagList(), localTags, hasLocalTags) {
			needMasterSync = true
		}
	}

	if len(deletedSnapshots) > 0 {
		if needMasterSync && s.configSvc != nil {
			if err := s.configSvc.SaveConfigQuietly(ctx, fmt.Sprintf("批量删除 %d 位用户同步配置", len(deletedSnapshots))); err != nil {
				compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
				defer cancel()
				for _, snap := range deletedSnapshots {
					s.compensateDeletedUser(compCtx, snap)
				}
				errs = append(errs, fmt.Errorf("save config quietly after batch delete failed: %w", err))
				return errors.Join(errs...)
			}
		}

		for _, snap := range deletedSnapshots {
			domain.RemoveUserRuntimeSpeed(snap.Email)
			if s.onlineIPs != nil {
				s.onlineIPs.RemoveUser(snap.Email)
			}
			s.cleanupUserOrphans(ctx, snap)
		}
		s.invalidateNodeCache()
	}

	return errors.Join(errs...)
}

func (s *UserService) CheckAndResetMonthlyTraffic(ctx context.Context) error {
	return s.CheckAndResetMonthlyTrafficAt(ctx, time.Now())
}

// CheckAndResetMonthlyTrafficAt checks users due for monthly reset relative to now,
// clamping ResetDay to the last day of short months (e.g., Feb 28/29 or Apr 30).
func (s *UserService) CheckAndResetMonthlyTrafficAt(ctx context.Context, now time.Time) error {
	today := now.Day()
	currentYearMonth := now.Year()*100 + int(now.Month())
	lastDayOfMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	var (
		users []domain.User
		err   error
	)
	if qRepo, ok := s.userRepo.(domain.UserQueryRepository); ok {
		users, err = qRepo.ListMonthlyResetCandidates(ctx, currentYearMonth)
	} else {
		users, err = s.userRepo.ListAll(ctx)
	}
	if err != nil {
		return err
	}
	localTags, hasLocalTags := s.loadLocalInboundTagSet(ctx)
	var errs []error
	anyActiveReset := false
	anyActiveLocalReset := false
	for _, u := range users {
		if u.ResetDay <= 0 {
			continue
		}

		// 自适应当月最大天数（如平年 2 月为 28，小月为 30，设为 31 号的用户将在该月最后一天重置）
		effectiveResetDay := u.ResetDay
		if effectiveResetDay > lastDayOfMonth {
			effectiveResetDay = lastDayOfMonth
		}

		// 当今天已达到或越过有效重置日，且本月尚未重置时触发（具备短月份自适应与停机恢复补偿能力）
		if today >= effectiveResetDay && u.LastResetMonth != currentYearMonth {
			if err := s.userRepo.ResetTraffic(ctx, u.ID); err != nil {
				errs = append(errs, fmt.Errorf("reset user %d traffic failed: %w", u.ID, err))
				continue
			}
			domain.RecordUserTrafficReset(u.Email)
			u.UpBytes = 0
			u.DownBytes = 0
			u.LastResetMonth = currentYearMonth
			if err := s.userRepo.Update(ctx, &u); err != nil {
				errs = append(errs, fmt.Errorf("update user %d reset month failed: %w", u.ID, err))
				continue
			}

			if u.IsActive() {
				if s.xrayManager != nil {
					for _, t := range u.GetInboundTagList() {
						if err := s.xrayManager.AddUser(ctx, t, &u); err != nil && !isXrayIgnorableAddUserError(err) {
							errs = append(errs, fmt.Errorf("add user %d to xray %s failed: %w", u.ID, t, err))
						}
					}
				}
				anyActiveReset = true
				if !anyActiveLocalReset && tagsContainLocal(u.GetInboundTagList(), localTags, hasLocalTags) {
					anyActiveLocalReset = true
				}
			}
		}
	}
	if anyActiveLocalReset && s.configSvc != nil {
		if err := s.configSvc.SaveConfigQuietly(ctx, "月度流量重置配置静默同步"); err != nil {
			errs = append(errs, fmt.Errorf("save config quietly failed: %w", err))
		}
	}
	if anyActiveReset {
		s.invalidateNodeCache()
	}
	return errors.Join(errs...)
}
