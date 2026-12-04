package repository

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"panel/internal/domain"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupTestDB(t *testing.T) *gorm.DB {
	dbPath := filepath.Join(t.TempDir(), "test_user_repo.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() {
			_ = sqlDB.Close()
		})
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.Inbound{}, &domain.TrafficLog{}); err != nil {
		t.Fatalf("failed to auto-migrate tables: %v", err)
	}
	return db
}

func TestUserRepo_ListByInboundTag_ExactMatch(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	u1 := &domain.User{Email: "u1@test.com", UUID: "uuid-1", SubToken: "sub-1", InboundTag: "vless-in", InboundTags: "vless-in,trojan-in"}
	u2 := &domain.User{Email: "u2@test.com", UUID: "uuid-2", SubToken: "sub-2", InboundTag: "vless-in-2", InboundTags: "vless-in-2"}
	if err := repo.Create(ctx, u1); err != nil {
		t.Fatalf("failed to create u1: %v", err)
	}
	if err := repo.Create(ctx, u2); err != nil {
		t.Fatalf("failed to create u2: %v", err)
	}

	list, err := repo.ListByInboundTag(ctx, "vless-in")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(list) != 1 || list[0].Email != "u1@test.com" {
		t.Fatalf("expected only u1, got: %v", list)
	}
}

func TestUserRepo_ListByInboundTag_Variations(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	// u1: tags with spaces
	u1 := &domain.User{Email: "u1@test.com", UUID: "uuid-1", SubToken: "sub-1", InboundTags: " vless-in , shadowsocks-in "}
	// u2: only fallback InboundTag
	u2 := &domain.User{Email: "u2@test.com", UUID: "uuid-2", SubToken: "sub-2", InboundTag: "vless-in"}
	// u3: prefix match only, should NOT match
	u3 := &domain.User{Email: "u3@test.com", UUID: "uuid-3", SubToken: "sub-3", InboundTags: "vless-in-direct,vless-in2"}
	// u4: non-matching tags
	u4 := &domain.User{Email: "u4@test.com", UUID: "uuid-4", SubToken: "sub-4", InboundTags: "trojan-in"}

	for _, u := range []*domain.User{u1, u2, u3, u4} {
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("failed to create %s: %v", u.Email, err)
		}
	}

	list, err := repo.ListByInboundTag(ctx, "vless-in")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 users (u1 and u2), got %d: %v", len(list), list)
	}

	emails := map[string]bool{}
	for _, u := range list {
		emails[u.Email] = true
	}
	if !emails["u1@test.com"] || !emails["u2@test.com"] {
		t.Fatalf("expected u1 and u2, got %v", emails)
	}
}

func TestUserRepo_UpdateFields(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	u := &domain.User{
		Email:      "update@test.com",
		UUID:       "uuid-up",
		SubToken:   "sub-up",
		TotalBytes: 100,
		UpBytes:    500,
		DownBytes:  600,
	}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("failed to create: %v", err)
	}

	// Update only total_bytes without touching up_bytes or down_bytes
	err := repo.UpdateFields(ctx, u.ID, map[string]interface{}{
		"total_bytes": int64(2000),
	})
	if err != nil {
		t.Fatalf("UpdateFields failed: %v", err)
	}

	fresh, err := repo.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if fresh.TotalBytes != 2000 {
		t.Errorf("expected TotalBytes=2000, got %d", fresh.TotalBytes)
	}
	if fresh.UpBytes != 500 || fresh.DownBytes != 600 {
		t.Errorf("traffic counters modified! UpBytes=%d, DownBytes=%d", fresh.UpBytes, fresh.DownBytes)
	}
}

func TestUserRepo_Update_OmitsTrafficCounters(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	u := &domain.User{
		Email:      "user_concurrent@test.com",
		UUID:       "uuid-concurrent",
		SubToken:   "sub-concurrent",
		TotalBytes: 1000,
		UpBytes:    100,
		DownBytes:  200,
	}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("failed to create: %v", err)
	}

	// Fetch user into memory
	loaded, err := repo.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}

	// Concurrent traffic arrives in DB while loaded is in memory
	if err := repo.AddTraffic(ctx, u.Email, 50, 50); err != nil {
		t.Fatalf("AddTraffic failed: %v", err)
	}

	// In memory loaded has old traffic (100, 200). We change another field like TotalBytes
	loaded.TotalBytes = 2000
	if err := repo.Update(ctx, loaded); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	fresh, err := repo.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if fresh.TotalBytes != 2000 {
		t.Errorf("expected TotalBytes=2000, got %d", fresh.TotalBytes)
	}
	// Traffic in DB should be 150, 250, NOT overwritten by loaded's 100, 200!
	if fresh.UpBytes != 150 || fresh.DownBytes != 250 {
		t.Errorf("traffic was overwritten by Update! UpBytes=%d (want 150), DownBytes=%d (want 250)", fresh.UpBytes, fresh.DownBytes)
	}
}

func TestUserRepo_BatchSyncTraffic(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	u1 := &domain.User{Email: "batch1@test.com", UUID: "u-batch-1", SubToken: "t-1", UpBytes: 10, DownBytes: 20}
	u2 := &domain.User{Email: "batch2@test.com", UUID: "u-batch-2", SubToken: "t-2", UpBytes: 30, DownBytes: 40}
	if err := repo.Create(ctx, u1); err != nil {
		t.Fatalf("failed to create u1: %v", err)
	}
	if err := repo.Create(ctx, u2); err != nil {
		t.Fatalf("failed to create u2: %v", err)
	}

	inbound := &domain.Inbound{Tag: "vless-in", UpBytes: 100, DownBytes: 200}
	if err := db.Create(inbound).Error; err != nil {
		t.Fatalf("failed to create inbound: %v", err)
	}

	// 第 1 轮批量累加
	userDeltas1 := []domain.UserTrafficDelta{
		{Email: "batch1@test.com", Up: 100, Down: 200},
		{Email: "batch2@test.com", Up: 300, Down: 400},
	}
	inDeltas1 := []domain.InboundTrafficDelta{
		{Tag: "vless-in", Up: 400, Down: 600},
	}

	updated, err := repo.BatchSyncTraffic(ctx, userDeltas1, inDeltas1, "2026-09-18")
	if err != nil {
		t.Fatalf("BatchSyncTraffic round 1 failed: %v", err)
	}
	if len(updated) != 2 {
		t.Fatalf("expected 2 updated users, got %d", len(updated))
	}

	// 验证用户在 DB 中的最新值 (10+100=110, 20+200=220)
	freshU1, err := repo.GetByEmail(ctx, "batch1@test.com")
	if err != nil || freshU1.UpBytes != 110 || freshU1.DownBytes != 220 {
		t.Fatalf("unexpected u1 traffic: %+v, err: %v", freshU1, err)
	}

	// 验证 Inbound 在 DB 中的最新值 (100+400=500, 200+600=800)
	var freshInbound domain.Inbound
	if err := db.Where("tag = ?", "vless-in").First(&freshInbound).Error; err != nil || freshInbound.UpBytes != 500 || freshInbound.DownBytes != 800 {
		t.Fatalf("unexpected inbound traffic: %+v, err: %v", freshInbound, err)
	}

	// 验证 TrafficLog 记录
	var log1 domain.TrafficLog
	if err := db.Where("user_email = ? AND date = ?", "batch1@test.com", "2026-09-18").First(&log1).Error; err != nil {
		t.Fatalf("failed to query traffic log for u1: %v", err)
	}
	if log1.UpBytes != 100 || log1.DownBytes != 200 {
		t.Fatalf("unexpected log1 traffic: up=%d down=%d", log1.UpBytes, log1.DownBytes)
	}

	// 第 2 轮批量累加 (同一天累加，测试 TrafficLog upsert)
	userDeltas2 := []domain.UserTrafficDelta{
		{Email: "batch1@test.com", Up: 50, Down: 50},
	}
	inDeltas2 := []domain.InboundTrafficDelta{
		{Tag: "vless-in", Up: 50, Down: 50},
	}
	_, err = repo.BatchSyncTraffic(ctx, userDeltas2, inDeltas2, "2026-09-18")
	if err != nil {
		t.Fatalf("BatchSyncTraffic round 2 failed: %v", err)
	}

	var log1Round2 domain.TrafficLog
	if err := db.Where("user_email = ? AND date = ?", "batch1@test.com", "2026-09-18").First(&log1Round2).Error; err != nil {
		t.Fatalf("failed to query traffic log round 2: %v", err)
	}
	if log1Round2.UpBytes != 150 || log1Round2.DownBytes != 250 {
		t.Fatalf("expected log1 traffic to accumulate to 150/250, got %d/%d", log1Round2.UpBytes, log1Round2.DownBytes)
	}
}

func TestUserRepo_BatchSyncTraffic_MultiBatchUpsert(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	const totalUsers = 250
	deltas1 := make([]domain.UserTrafficDelta, 0, totalUsers)
	deltas2 := make([]domain.UserTrafficDelta, 0, totalUsers)
	inDeltas := make([]domain.InboundTrafficDelta, 0, totalUsers)
	for i := 0; i < totalUsers; i++ {
		email := fmt.Sprintf("user-%03d@test.com", i)
		u := &domain.User{
			Email:    email,
			UUID:     fmt.Sprintf("uuid-%03d", i),
			SubToken: fmt.Sprintf("sub-%03d", i),
		}
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("create user %d failed: %v", i, err)
		}
		tag := fmt.Sprintf("in-batch-%03d", i)
		if err := db.Create(&domain.Inbound{Tag: tag, Port: 30000 + i, Protocol: "vless"}).Error; err != nil {
			t.Fatalf("create inbound %d failed: %v", i, err)
		}
		deltas1 = append(deltas1, domain.UserTrafficDelta{Email: email, Up: 100 + int64(i), Down: 200 + int64(i)})
		deltas2 = append(deltas2, domain.UserTrafficDelta{Email: email, Up: 50, Down: 75})
		inDeltas = append(inDeltas, domain.InboundTrafficDelta{Tag: tag, Up: 10 + int64(i), Down: 20 + int64(i)})
	}

	if _, err := repo.BatchSyncTraffic(ctx, deltas1, inDeltas, "2026-11-13"); err != nil {
		t.Fatalf("round 1 BatchSyncTraffic failed: %v", err)
	}
	if _, err := repo.BatchSyncTraffic(ctx, deltas2, nil, "2026-11-13"); err != nil {
		t.Fatalf("round 2 BatchSyncTraffic failed: %v", err)
	}
	var sampleInbound domain.Inbound
	if err := db.Where("tag = ?", "in-batch-249").First(&sampleInbound).Error; err != nil {
		t.Fatalf("query sample inbound failed: %v", err)
	}
	if sampleInbound.UpBytes != 259 || sampleInbound.DownBytes != 269 {
		t.Fatalf("unexpected sample inbound traffic: up=%d down=%d", sampleInbound.UpBytes, sampleInbound.DownBytes)
	}

	var count int64
	if err := db.Model(&domain.TrafficLog{}).Where("date = ?", "2026-11-13").Count(&count).Error; err != nil {
		t.Fatalf("count traffic logs failed: %v", err)
	}
	if count != totalUsers {
		t.Fatalf("expected %d traffic log rows, got %d", totalUsers, count)
	}

	var sample domain.TrafficLog
	if err := db.Where("user_email = ? AND date = ?", "user-249@test.com", "2026-11-13").First(&sample).Error; err != nil {
		t.Fatalf("query sample traffic log failed: %v", err)
	}
	if sample.UpBytes != (100+249+50) || sample.DownBytes != (200+249+75) {
		t.Fatalf("unexpected accumulated sample log: up=%d down=%d", sample.UpBytes, sample.DownBytes)
	}
}

func TestUserRepo_SQLAggregationsAndFilteredQueries(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	nowMs := time.Now().UnixMilli()
	users := []*domain.User{
		{
			UUID: "u-1", Email: "active-unlimited@test.com", SubToken: "tok-1",
			Enabled: true, TotalBytes: 0, ResetDay: 15, LastResetMonth: 202611,
		},
		{
			UUID: "u-2", Email: "active-quota@test.com", SubToken: "tok-2",
			Enabled: true, TotalBytes: 1000, UpBytes: 400, DownBytes: 450,
			ExpireTime: nowMs + 86400_000, ResetDay: 1, LastResetMonth: 202612,
		},
		{
			UUID: "u-3", Email: "over-quota@test.com", SubToken: "tok-3",
			Enabled: true, TotalBytes: 1000, UpBytes: 600, DownBytes: 400,
			ResetDay: 5, LastResetMonth: 202611,
		},
		{
			UUID: "u-4", Email: "expired@test.com", SubToken: "tok-4",
			Enabled: true, TotalBytes: 0, ExpireTime: nowMs - 1000,
		},
		{
			UUID: "u-5", Email: "disabled@test.com", SubToken: "tok-5",
			Enabled: true, TotalBytes: 2000,
		},
	}
	for _, u := range users {
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("create %s failed: %v", u.Email, err)
		}
	}
	// Explicitly disable u-5 (GORM default:true skips false on Create unless updated or pointer)
	if err := repo.UpdateFields(ctx, users[4].ID, map[string]interface{}{"enabled": false}); err != nil {
		t.Fatalf("disable u-5 failed: %v", err)
	}

	stats, err := repo.GetDashboardStats(ctx, nowMs)
	if err != nil {
		t.Fatalf("GetDashboardStats failed: %v", err)
	}
	if stats.TotalUsers != 5 {
		t.Fatalf("expected TotalUsers=5, got %d", stats.TotalUsers)
	}
	if stats.ActiveUsers != 2 {
		t.Fatalf("expected ActiveUsers=2, got %d", stats.ActiveUsers)
	}

	alertCandidates, err := repo.ListQuotaAlertCandidates(ctx)
	if err != nil {
		t.Fatalf("ListQuotaAlertCandidates failed: %v", err)
	}
	if len(alertCandidates) != 2 {
		t.Fatalf("expected 2 enabled quota-limited candidates, got %d", len(alertCandidates))
	}

	resetCandidates, err := repo.ListMonthlyResetCandidates(ctx, 202612)
	if err != nil {
		t.Fatalf("ListMonthlyResetCandidates failed: %v", err)
	}
	if len(resetCandidates) != 2 {
		t.Fatalf("expected 2 reset candidates for 202612, got %d", len(resetCandidates))
	}
}

func TestUserRepo_UpdateSuspendedUntil_PreservesTrafficAndEnabled(t *testing.T) {
	db := setupTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()

	u := &domain.User{
		Email:    "suspend-target@test.com",
		UUID:     "uuid-suspend-1",
		SubToken: "sub-suspend-1",
		UpBytes:  1234,
		DownBytes: 5678,
		Enabled:  true,
	}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	until := time.Now().Add(10 * time.Minute).UnixMilli()
	if err := repo.UpdateSuspendedUntil(ctx, u.ID, until); err != nil {
		t.Fatalf("UpdateSuspendedUntil failed: %v", err)
	}

	loaded, err := repo.GetByID(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if loaded.SuspendedUntil != until {
		t.Fatalf("expected SuspendedUntil=%d, got %d", until, loaded.SuspendedUntil)
	}
	if loaded.UpBytes != 1234 || loaded.DownBytes != 5678 || !loaded.Enabled {
		t.Fatalf("UpdateSuspendedUntil mutated protected fields: up=%d down=%d enabled=%v", loaded.UpBytes, loaded.DownBytes, loaded.Enabled)
	}

	// Suspended user must not count toward ActiveUsers in GetDashboardStats
	stats, err := repo.GetDashboardStats(ctx, until-1000)
	if err != nil {
		t.Fatalf("GetDashboardStats failed: %v", err)
	}
	if stats.ActiveUsers != 0 {
		t.Fatalf("expected ActiveUsers=0 while suspended, got %d", stats.ActiveUsers)
	}

	// Clearing SuspendedUntil restores active count
	if err := repo.UpdateSuspendedUntil(ctx, u.ID, 0); err != nil {
		t.Fatalf("clear UpdateSuspendedUntil failed: %v", err)
	}
	statsAfter, err := repo.GetDashboardStats(ctx, until-1000)
	if err != nil {
		t.Fatalf("GetDashboardStats after clear failed: %v", err)
	}
	if statsAfter.ActiveUsers != 1 {
		t.Fatalf("expected ActiveUsers=1 after clear, got %d", statsAfter.ActiveUsers)
	}

	if err := repo.UpdateSuspendedUntil(ctx, 999999, until); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound for unknown user ID, got %v", err)
	}
}
