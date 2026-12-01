package xray

import "panel/internal/xrayrpc"

type GRPCClient = xrayrpc.GRPCClient
type RuntimeInboundUser = xrayrpc.RuntimeInboundUser

var (
	NewGRPCClient        = xrayrpc.NewGRPCClient
	DecodeAccountMessage = xrayrpc.DecodeAccountMessage
)
