package domain

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestUserGetInboundTagList(t *testing.T) {
	tests := []struct {
		name string
		user User
		want []string
	}{
		{
			name: "comma_separated_trimmed",
			user: User{InboundTags: " vless-a , trojan-b ,, vmess-c ", InboundTag: "legacy"},
			want: []string{"vless-a", "trojan-b", "vmess-c"},
		},
		{
			name: "fallback_to_legacy_when_inbound_tags_empty",
			user: User{InboundTags: "", InboundTag: "legacy-in"},
			want: []string{"legacy-in"},
		},
		{
			name: "fallback_to_legacy_when_inbound_tags_blank",
			user: User{InboundTags: " , , ", InboundTag: "legacy-in"},
			want: []string{"legacy-in"},
		},
		{
			name: "nil_when_no_tags",
			user: User{},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.user.GetInboundTagList()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("GetInboundTagList() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestUserIsActive(t *testing.T) {
	future := time.Now().Add(time.Hour).UnixMilli()
	past := time.Now().Add(-time.Hour).UnixMilli()

	tests := []struct {
		name string
		user User
		want bool
	}{
		{
			name: "enabled_unlimited_never_expires",
			user: User{Enabled: true, TotalBytes: 0, ExpireTime: 0},
			want: true,
		},
		{
			name: "enabled_under_quota_and_not_expired",
			user: User{Enabled: true, TotalBytes: 1000, UpBytes: 400, DownBytes: 599, ExpireTime: future},
			want: true,
		},
		{
			name: "disabled_user",
			user: User{Enabled: false, TotalBytes: 1000, UpBytes: 0, DownBytes: 0, ExpireTime: future},
			want: false,
		},
		{
			name: "exact_quota_reached_is_exceeded",
			user: User{Enabled: true, TotalBytes: 1000, UpBytes: 600, DownBytes: 400, ExpireTime: future},
			want: false,
		},
		{
			name: "over_quota_is_exceeded",
			user: User{Enabled: true, TotalBytes: 1000, UpBytes: 700, DownBytes: 500, ExpireTime: future},
			want: false,
		},
		{
			name: "expired_user",
			user: User{Enabled: true, TotalBytes: 0, ExpireTime: past},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.user.IsActive(); got != tc.want {
				t.Fatalf("IsActive() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUser_SuspensionAndIsActiveAt(t *testing.T) {
	now := int64(1_733_300_000_000)
	u := User{
		Enabled:        true,
		SuspendedUntil: now + 60_000,
	}
	if !u.IsSuspendedAt(now) {
		t.Fatalf("expected user suspended at now")
	}
	if u.IsActiveAt(now) {
		t.Fatalf("expected suspended user IsActiveAt(now)=false")
	}
	if u.IsSuspendedAt(now + 60_000) {
		t.Fatalf("expected suspension expired exactly at SuspendedUntil")
	}
	if !u.IsActiveAt(now + 60_000) {
		t.Fatalf("expected user active once suspension expires")
	}
}

func TestUserOnlineIPTracker_MultiNodeDedupTTLCapAndRemoval(t *testing.T) {
	cur := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	tracker := NewUserOnlineIPTracker().WithNowFunc(func() time.Time { return cur })

	tracker.UpdateNodeSnapshot(0, map[string][]string{
		"alice@example.com": {"203.0.113.2", "203.0.113.1", "203.0.113.1"},
	}, MasterOnlineIPTTL)
	tracker.UpdateNodeSnapshot(2, map[string][]string{
		"alice@example.com": {"203.0.113.1", "198.51.100.7"},
		"bob@example.com":   {"192.0.2.5"},
	}, RemoteOnlineIPTTL(60))

	snap := tracker.GetUserSnapshot("alice@example.com")
	if snap.Count != 3 || !reflect.DeepEqual(snap.IPs, []string{"198.51.100.7", "203.0.113.1", "203.0.113.2"}) {
		t.Fatalf("unexpected deduped union snapshot: %+v", snap)
	}

	// Empty user returns non-nil empty slice
	empty := tracker.GetUserSnapshot("nobody@example.com")
	if empty.Count != 0 || empty.IPs == nil || len(empty.IPs) != 0 {
		t.Fatalf("expected non-nil empty slice for offline user, got %#v", empty)
	}

	// Master TTL (60s) expires while remote TTL (180s) stays active
	cur = cur.Add(65 * time.Second)
	snapAfterMasterTTL := tracker.GetUserSnapshot("alice@example.com")
	if snapAfterMasterTTL.Count != 2 || !reflect.DeepEqual(snapAfterMasterTTL.IPs, []string{"198.51.100.7", "203.0.113.1"}) {
		t.Fatalf("expected only remote IPs after master TTL, got %+v", snapAfterMasterTTL)
	}

	// RemoveNode clears remote node immediately
	tracker.RemoveNode(2)
	if got := tracker.GetUserSnapshot("alice@example.com"); got.Count != 0 {
		t.Fatalf("expected 0 IPs after RemoveNode(2), got %+v", got)
	}

	// >64 IPs caps display list at 64 while preserving exact Count
	many := make([]string, 0, 80)
	for i := 0; i < 80; i++ {
		many = append(many, fmt.Sprintf("10.0.0.%d", i+1))
	}
	tracker.UpdateNodeSnapshot(0, map[string][]string{"heavy@example.com": many}, MasterOnlineIPTTL)
	heavy := tracker.GetUserSnapshot("heavy@example.com")
	if heavy.Count != 80 || len(heavy.IPs) != MaxDisplayedOnlineIPs {
		t.Fatalf("expected count=80 displayed=%d, got count=%d len=%d", MaxDisplayedOnlineIPs, heavy.Count, len(heavy.IPs))
	}
}

func TestRenameInboundTag(t *testing.T) {
	tests := []struct {
		name           string
		rawTags        string
		rawLegacyTag   string
		oldTag         string
		newTag         string
		wantTags       string
		wantLegacyTag  string
		wantChanged    bool
	}{
		{
			name:          "single_tag_rename",
			rawTags:       "old",
			rawLegacyTag:  "old",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "new",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "multi_tag_rename_preserves_order",
			rawTags:       "a,old,b",
			rawLegacyTag:  "old",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "a,new,b",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "order_preserving_dedupe_when_new_already_present_after",
			rawTags:       "a,old,new,b",
			rawLegacyTag:  "old",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "a,new,b",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "order_preserving_dedupe_when_new_already_present_before",
			rawTags:       "a,new,old,b",
			rawLegacyTag:  "new",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "a,new,b",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "prefix_safety_jp_vs_jp2",
			rawTags:       "jp-2,my-jp",
			rawLegacyTag:  "jp-2",
			oldTag:        "jp",
			newTag:        "jp-new",
			wantTags:      "jp-2,my-jp",
			wantLegacyTag: "jp-2",
			wantChanged:   false,
		},
		{
			name:          "legacy_only_inbound_tag",
			rawTags:       "",
			rawLegacyTag:  "old",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "unrelated_legacy_inbound_tag_untouched",
			rawTags:       "a,old",
			rawLegacyTag:  "unrelated",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "a,new",
			wantLegacyTag: "unrelated",
			wantChanged:   true,
		},
		{
			name:          "trim_on_old_and_new_tags_and_parts",
			rawTags:       " a , old , b ",
			rawLegacyTag:  " old ",
			oldTag:        "  old  ",
			newTag:        "  new  ",
			wantTags:      "a,new,b",
			wantLegacyTag: "new",
			wantChanged:   true,
		},
		{
			name:          "exact_case_match_only",
			rawTags:       "OLD,Old",
			rawLegacyTag:  "Old",
			oldTag:        "old",
			newTag:        "new",
			wantTags:      "OLD,Old",
			wantLegacyTag: "Old",
			wantChanged:   false,
		},
		{
			name:          "noop_on_empty_old_tag",
			rawTags:       "a,b",
			rawLegacyTag:  "a",
			oldTag:        "   ",
			newTag:        "new",
			wantTags:      "a,b",
			wantLegacyTag: "a",
			wantChanged:   false,
		},
		{
			name:          "noop_on_empty_new_tag",
			rawTags:       "a,b",
			rawLegacyTag:  "a",
			oldTag:        "a",
			newTag:        "   ",
			wantTags:      "a,b",
			wantLegacyTag: "a",
			wantChanged:   false,
		},
		{
			name:          "noop_on_same_tag",
			rawTags:       " a , b ",
			rawLegacyTag:  "a",
			oldTag:        "a",
			newTag:        " a ",
			wantTags:      " a , b ",
			wantLegacyTag: "a",
			wantChanged:   false,
		},
		{
			name:          "noop_on_absent_tag_preserves_formatting",
			rawTags:       " a , b ",
			rawLegacyTag:  "a",
			oldTag:        "missing",
			newTag:        "new",
			wantTags:      " a , b ",
			wantLegacyTag: "a",
			wantChanged:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotTags, gotLegacy, gotChanged := RenameInboundTag(tc.rawTags, tc.rawLegacyTag, tc.oldTag, tc.newTag)
			if gotTags != tc.wantTags || gotLegacy != tc.wantLegacyTag || gotChanged != tc.wantChanged {
				t.Fatalf("RenameInboundTag(%q, %q, %q, %q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.rawTags, tc.rawLegacyTag, tc.oldTag, tc.newTag,
					gotTags, gotLegacy, gotChanged,
					tc.wantTags, tc.wantLegacyTag, tc.wantChanged)
			}
		})
	}
}
