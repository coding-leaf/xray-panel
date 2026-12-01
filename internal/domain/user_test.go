package domain

import (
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
