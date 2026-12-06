package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"panel/internal/domain"

	"github.com/google/uuid"
)

// CreateUserDTO is an alias to domain.CreateUserDTO kept for backward compatibility.
type CreateUserDTO = domain.CreateUserDTO

type XrayUserManager interface {
	AddUser(ctx context.Context, inboundTag string, user *domain.User) error
	RemoveUser(ctx context.Context, inboundTag string, email string) error
}

type ConfigFileSynchronizer interface {
	SyncUserToFile(ctx context.Context, authorizedTags []string, user *domain.User, isDelete bool) error
	SaveConfigQuietly(ctx context.Context, remark string) error
}

type UserService struct {
	userRepo       domain.UserRepository
	inboundRepo    domain.InboundRepository
	trafficLogRepo domain.TrafficLogRepository
	ticketRepo     domain.TicketRepository
	xrayManager    XrayUserManager
	configSvc      ConfigFileSynchronizer
	nodeCacheInv   NodeCacheInvalidator
	onlineIPs      UserOnlineIPProvider
}

func NewUserService(
	userRepo domain.UserRepository,
	inboundRepo domain.InboundRepository,
	trafficLogRepo domain.TrafficLogRepository,
	xrayManager XrayUserManager,
	configSvc ConfigFileSynchronizer,
) *UserService {
	return &UserService{
		userRepo:       userRepo,
		inboundRepo:    inboundRepo,
		trafficLogRepo: trafficLogRepo,
		xrayManager:    xrayManager,
		configSvc:      configSvc,
	}
}

// WithTicketRepo 链式注入 TicketRepository，用于在删除用户时级联清理孤儿凭证
func (s *UserService) WithTicketRepo(repo domain.TicketRepository) *UserService {
	s.ticketRepo = repo
	return s
}

// WithNodeCacheInvalidator 链式注入节点同步缓存失效器
func (s *UserService) WithNodeCacheInvalidator(inv NodeCacheInvalidator) *UserService {
	s.nodeCacheInv = inv
	return s
}

// WithOnlineIPProvider 链式注入全局在线 IP 与临时限流视图提供器
func (s *UserService) WithOnlineIPProvider(p UserOnlineIPProvider) *UserService {
	s.onlineIPs = p
	return s
}

func (s *UserService) populateUserRuntimeState(u *domain.User) {
	if u == nil {
		return
	}
	u.UpSpeed, u.DownSpeed, u.LastActive, u.IsOnline = domain.GetUserRuntimeSpeed(u.Email)
	if s.onlineIPs != nil {
		snap := s.onlineIPs.GetUserOnlineSnapshot(u.Email)
		u.OnlineIPCount = snap.Count
		u.OnlineIPs = snap.IPs
		if snap.Count > 0 {
			u.IsOnline = true
		}
	}
	if u.OnlineIPs == nil {
		u.OnlineIPs = make([]string, 0)
	}
}

func (s *UserService) invalidateNodeCache() {
	if s.nodeCacheInv != nil {
		s.nodeCacheInv.InvalidateUsers()
	}
}

func (s *UserService) invalidateNode(nodeID uint) {
	if s.nodeCacheInv != nil && nodeID != 0 {
		s.nodeCacheInv.InvalidateNode(nodeID)
	}
}

func (s *UserService) GetByID(ctx context.Context, id uint) (*domain.User, error) {
	u, err := s.userRepo.GetByID(ctx, id)
	if err != nil || u == nil {
		return u, err
	}
	s.populateUserRuntimeState(u)
	return u, nil
}

func (s *UserService) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	u, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil || u == nil {
		return u, err
	}
	s.populateUserRuntimeState(u)
	return u, nil
}

func (s *UserService) ListUsers(ctx context.Context) ([]domain.User, error) {
	users, err := s.userRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	var allOnline map[string]domain.UserOnlineIPSnapshot
	if s.onlineIPs != nil {
		s.onlineIPs.SyncSuspendedUsers(users)
		allOnline = s.onlineIPs.SnapshotAllOnlineIPs()
	}
	for i := range users {
		users[i].UpSpeed, users[i].DownSpeed, users[i].LastActive, users[i].IsOnline = domain.GetUserRuntimeSpeed(users[i].Email)
		if snap, ok := allOnline[users[i].Email]; ok {
			users[i].OnlineIPCount = snap.Count
			users[i].OnlineIPs = snap.IPs
			if snap.Count > 0 {
				users[i].IsOnline = true
			}
		}
		if users[i].OnlineIPs == nil {
			users[i].OnlineIPs = make([]string, 0)
		}
	}
	return users, nil
}

// UnsuspendUser clears an active IP-limit temporary suspension, restores local Xray gRPC access if active,
// and invalidates remote node user snapshots.
func (s *UserService) UnsuspendUser(ctx context.Context, id uint) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, domain.ErrNotFound
	}

	if err := updateUserSuspendedUntil(ctx, s.userRepo, id, 0); err != nil {
		return nil, fmt.Errorf("clear user suspension failed: %w", err)
	}
	user.SuspendedUntil = 0

	if user.IsActive() && s.xrayManager != nil {
		for _, t := range user.GetInboundTagList() {
			if err := s.xrayManager.AddUser(ctx, t, user); err != nil && !isXrayIgnorableAddUserError(err) {
				slog.Warn("Failed to re-add unsuspended user to local Xray inbound",
					slog.String("email", user.Email),
					slog.String("inbound", t),
					slog.Any("error", err),
				)
			}
		}
	}

	if s.onlineIPs != nil {
		s.onlineIPs.SetUserSuspendedUntil(user.Email, 0)
	}
	s.invalidateNodeCache()
	s.populateUserRuntimeState(user)
	return user, nil
}

func (s *UserService) GetTrafficHistory(ctx context.Context, userID uint, days int) ([]domain.TrafficLog, error) {
	if s.trafficLogRepo == nil {
		return []domain.TrafficLog{}, nil
	}
	return s.trafficLogRepo.GetHistoryByUserID(ctx, userID, days)
}

func (s *UserService) ResetTraffic(ctx context.Context, id uint) error {
	user, err := s.resetTrafficNoSave(ctx, id)
	if err != nil {
		return err
	}
	if user.IsActive() && s.needsMasterConfigSync(ctx, user.GetInboundTagList()) {
		if err := s.configSvc.SyncUserToFile(ctx, user.GetInboundTagList(), user, false); err != nil {
			return fmt.Errorf("sync user to config file on reset traffic failed: %w", err)
		}
	}
	s.invalidateNodeCache()
	return nil
}

func (s *UserService) resetTrafficNoSave(ctx context.Context, id uint) (*domain.User, error) {
	if err := s.userRepo.ResetTraffic(ctx, id); err != nil {
		return nil, fmt.Errorf("reset user traffic in db failed: %w", err)
	}
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get user after reset traffic failed: %w", err)
	}
	if user == nil {
		return nil, domain.ErrNotFound
	}
	domain.RecordUserTrafficReset(user.Email)
	if user.IsActive() && s.xrayManager != nil {
		for _, t := range user.GetInboundTagList() {
			if err := s.xrayManager.AddUser(ctx, t, user); err != nil && !isXrayIgnorableAddUserError(err) {
				return nil, fmt.Errorf("add user to xray inbound %s on reset traffic failed: %w", t, err)
			}
		}
	}
	return user, nil
}

func (s *UserService) ResetSubToken(ctx context.Context, id uint) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, domain.ErrNotFound
	}

	oldSnapshot := *user
	oldUUID := user.UUID
	oldToken := user.SubToken
	inboundTags := user.GetInboundTagList()

	// 1. 生成全新 SubToken 与全新高熵 UUID
	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("generate new sub token failed: %w", err)
	}
	newToken := hex.EncodeToString(tokenBytes)
	newUUID := uuid.New().String()

	user.SubToken = newToken
	user.UUID = newUUID
	user.UpdatedAt = time.Now()

	// 2. 更新数据库
	if err := s.userRepo.Update(ctx, user); err != nil {
		return nil, fmt.Errorf("update reset sub token in db failed: %w", err)
	}

	// 定义 Saga 补偿逻辑：恢复原凭证到数据库与 Xray 挂载
	rollback := func() {
		compCtx, cancel := createCompensatingContext(ctx, 15*time.Second)
		defer cancel()
		user.SubToken = oldToken
		user.UUID = oldUUID
		if err := s.userRepo.Update(compCtx, user); err != nil {
			slog.Error("compensation: failed to restore original credentials in db", slog.Uint64("user_id", uint64(user.ID)), slog.Any("error", err))
		}
		s.compensateXrayUsers(compCtx, nil, "", inboundTags, &oldSnapshot, user.Email, "reset_sub_token_rollback")
	}

	// 3. gRPC 热注册新 UUID：先移除旧凭证再注入新凭证
	if s.xrayManager != nil && user.IsActive() {
		for _, t := range inboundTags {
			if err := s.xrayManager.RemoveUser(ctx, t, user.Email); err != nil && !IsXrayIgnorableRemoveError(err) {
				rollback()
				return nil, fmt.Errorf("remove old user credentials from xray inbound %s failed: %w", t, err)
			}
			if err := s.xrayManager.AddUser(ctx, t, user); err != nil && !isXrayIgnorableAddUserError(err) {
				rollback()
				return nil, fmt.Errorf("register reset token in xray inbound %s failed: %w", t, err)
			}
		}
	}

	// 4. 持久化回写 config.json 物理文件（纯远端用户跳过 Master 本机重编译）
	if s.needsMasterConfigSync(ctx, inboundTags) {
		if err := s.configSvc.SyncUserToFile(ctx, inboundTags, user, false); err != nil {
			rollback()
			return nil, fmt.Errorf("sync reset token to config file failed: %w", err)
		}
	}

	s.invalidateNodeCache()
	return user, nil
}

func (s *UserService) needsMasterConfigSync(ctx context.Context, tagSets ...[]string) bool {
	if s.configSvc == nil {
		return false
	}
	if s.inboundRepo == nil {
		return true
	}
	seen := make(map[string]struct{})
	for _, tags := range tagSets {
		for _, rawTag := range tags {
			tag := strings.TrimSpace(rawTag)
			if tag == "" {
				continue
			}
			if _, ok := seen[tag]; ok {
				continue
			}
			seen[tag] = struct{}{}

			inb, err := s.inboundRepo.GetByTag(ctx, tag)
			if err != nil {
				if !errors.Is(err, domain.ErrNotFound) {
					slog.Warn("Failed to resolve inbound locality for master config sync; falling back to sync",
						slog.String("tag", tag),
						slog.String("error", err.Error()),
					)
					return true
				}
				continue
			}
			if inb != nil && inb.IsLocal() {
				return true
			}
		}
	}
	return false
}

func (s *UserService) loadLocalInboundTagSet(ctx context.Context) (map[string]struct{}, bool) {
	if s.inboundRepo == nil {
		return nil, false
	}
	inbounds, err := s.inboundRepo.ListAll(ctx)
	if err != nil {
		return nil, false
	}
	localTags := make(map[string]struct{}, len(inbounds))
	for _, ib := range inbounds {
		if ib.IsLocal() {
			if tag := strings.TrimSpace(ib.Tag); tag != "" {
				localTags[tag] = struct{}{}
			}
		}
	}
	return localTags, true
}

func tagsContainLocal(tags []string, localTags map[string]struct{}, resolved bool) bool {
	if !resolved {
		return true
	}
	for _, raw := range tags {
		if _, ok := localTags[strings.TrimSpace(raw)]; ok {
			return true
		}
	}
	return false
}

// IsXrayIgnorableRemoveError reports whether an Xray RemoveUser error indicates
// the user or inbound handler is already absent or does not support dynamic users.
func IsXrayIgnorableRemoveError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "handler not found") ||
		strings.Contains(msg, "failed to get handler") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "not exist") ||
		strings.Contains(msg, "not a usermanager") ||
		strings.Contains(msg, "does not support dynamic account operations")
}

func isXrayIgnorableAddUserError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not a usermanager") ||
		strings.Contains(msg, "does not support dynamic account operations")
}

func isValidSubToken(token string) bool {
	if len(token) < 8 {
		return false
	}
	for _, r := range token {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func (s *UserService) cascadeUpdateSubRouteAllowedUsers(ctx context.Context, fromEmail, toEmail string) ([]domain.Inbound, error) {
	if s.inboundRepo == nil {
		return nil, nil
	}
	inbounds, err := s.inboundRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list inbounds for subroute cascade failed: %w", err)
	}

	var modified []domain.Inbound
	for _, inb := range inbounds {
		if inb.SubRoutesJson == "" {
			continue
		}
		var routes []domain.SubRoute
		if err := json.Unmarshal([]byte(inb.SubRoutesJson), &routes); err != nil {
			continue
		}
		inbChanged := false
		for rIdx := range routes {
			for uIdx := range routes[rIdx].AllowedUsers {
				if routes[rIdx].AllowedUsers[uIdx] == fromEmail {
					routes[rIdx].AllowedUsers[uIdx] = toEmail
					inbChanged = true
				}
			}
		}
		if inbChanged {
			rawJSON, err := json.Marshal(routes)
			if err != nil {
				return modified, fmt.Errorf("marshal updated subroutes for inbound %s failed: %w", inb.Tag, err)
			}
			inb.SubRoutesJson = string(rawJSON)
			if err := s.inboundRepo.Update(ctx, &inb); err != nil {
				return modified, fmt.Errorf("update inbound %s for subroute cascade failed: %w", inb.Tag, err)
			}
			modified = append(modified, inb)
		}
	}
	return modified, nil
}
