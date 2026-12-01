package proto

import (
	xproto "panel/internal/xrayrpc/proto"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

const (
	TypeVLESSAccount           = xproto.TypeVLESSAccount
	TypeVMessAccount           = xproto.TypeVMessAccount
	TypeTrojanAccount          = xproto.TypeTrojanAccount
	TypeShadowsocksAccount     = xproto.TypeShadowsocksAccount
	TypeShadowsocks2022Account = xproto.TypeShadowsocks2022Account
	TypeAddUserOperation       = xproto.TypeAddUserOperation
	TypeRemoveUserOperation    = xproto.TypeRemoveUserOperation

	HandlerService_AlterInbound_FullMethodName    = xproto.HandlerService_AlterInbound_FullMethodName
	HandlerService_GetInboundUsers_FullMethodName = xproto.HandlerService_GetInboundUsers_FullMethodName
	StatsService_QueryStats_FullMethodName        = xproto.StatsService_QueryStats_FullMethodName
	StatsService_GetSysStats_FullMethodName       = xproto.StatsService_GetSysStats_FullMethodName

	CipherType_UNKNOWN            = xproto.CipherType_UNKNOWN
	CipherType_AES_128_GCM        = xproto.CipherType_AES_128_GCM
	CipherType_AES_256_GCM        = xproto.CipherType_AES_256_GCM
	CipherType_CHACHA20_POLY1305  = xproto.CipherType_CHACHA20_POLY1305
	CipherType_XCHACHA20_POLY1305 = xproto.CipherType_XCHACHA20_POLY1305
	CipherType_NONE               = xproto.CipherType_NONE

	SecurityType_UNKNOWN           = xproto.SecurityType_UNKNOWN
	SecurityType_AUTO              = xproto.SecurityType_AUTO
	SecurityType_AES128_GCM        = xproto.SecurityType_AES128_GCM
	SecurityType_CHACHA20_POLY1305 = xproto.SecurityType_CHACHA20_POLY1305
	SecurityType_NONE              = xproto.SecurityType_NONE
	SecurityType_ZERO              = xproto.SecurityType_ZERO
)

var (
	CipherType_name             = xproto.CipherType_name
	CipherType_value            = xproto.CipherType_value
	SecurityType_name           = xproto.SecurityType_name
	SecurityType_value          = xproto.SecurityType_value
	File_protocol_proto         = xproto.File_protocol_proto
	File_proxy_proto            = xproto.File_proxy_proto
	File_proxyman_proto         = xproto.File_proxyman_proto
	File_serial_proto           = xproto.File_serial_proto
	File_stats_proto            = xproto.File_stats_proto
	HandlerService_ServiceDesc  = xproto.HandlerService_ServiceDesc
	StatsService_ServiceDesc    = xproto.StatsService_ServiceDesc
)

type (
	TypedMessage = xproto.TypedMessage

	AddUserOperation       = xproto.AddUserOperation
	AlterInboundRequest    = xproto.AlterInboundRequest
	AlterInboundResponse   = xproto.AlterInboundResponse
	GetInboundUserRequest  = xproto.GetInboundUserRequest
	GetInboundUserResponse = xproto.GetInboundUserResponse
	RemoveUserOperation    = xproto.RemoveUserOperation
	User                   = xproto.User

	QueryStatsRequest  = xproto.QueryStatsRequest
	QueryStatsResponse = xproto.QueryStatsResponse
	Stat               = xproto.Stat
	SysStatsRequest    = xproto.SysStatsRequest
	SysStatsResponse   = xproto.SysStatsResponse

	CipherType             = xproto.CipherType
	Shadowsocks2022Account = xproto.Shadowsocks2022Account
	ShadowsocksAccount     = xproto.ShadowsocksAccount
	TrojanAccount          = xproto.TrojanAccount
	VLESSAccount           = xproto.VLESSAccount
	VMessAccount           = xproto.VMessAccount
	VlessAccount           = xproto.VlessAccount
	VmessAccount           = xproto.VmessAccount

	SecurityConfig = xproto.SecurityConfig
	SecurityType   = xproto.SecurityType

	HandlerServiceClient              = xproto.HandlerServiceClient
	HandlerServiceServer              = xproto.HandlerServiceServer
	UnimplementedHandlerServiceServer = xproto.UnimplementedHandlerServiceServer
	UnsafeHandlerServiceServer        = xproto.UnsafeHandlerServiceServer

	StatsServiceClient              = xproto.StatsServiceClient
	StatsServiceServer              = xproto.StatsServiceServer
	UnimplementedStatsServiceServer = xproto.UnimplementedStatsServiceServer
	UnsafeStatsServiceServer        = xproto.UnsafeStatsServiceServer
)

func ToTypedMessage(msg proto.Message) (*TypedMessage, error) {
	return xproto.ToTypedMessage(msg)
}

func MustToTypedMessage(msg proto.Message) *TypedMessage {
	return xproto.MustToTypedMessage(msg)
}

func NewHandlerServiceClient(cc grpc.ClientConnInterface) HandlerServiceClient {
	return xproto.NewHandlerServiceClient(cc)
}

func RegisterHandlerServiceServer(s grpc.ServiceRegistrar, srv HandlerServiceServer) {
	xproto.RegisterHandlerServiceServer(s, srv)
}

func NewStatsServiceClient(cc grpc.ClientConnInterface) StatsServiceClient {
	return xproto.NewStatsServiceClient(cc)
}

func RegisterStatsServiceServer(s grpc.ServiceRegistrar, srv StatsServiceServer) {
	xproto.RegisterStatsServiceServer(s, srv)
}
