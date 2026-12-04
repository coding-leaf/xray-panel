package proto

import (
	"context"
	"reflect"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	gproto "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/runtime/protoimpl"
	"google.golang.org/protobuf/types/descriptorpb"
)

const StatsService_GetStatsOnlineIpList_FullMethodName = "/xray.app.stats.command.StatsService/GetStatsOnlineIpList"

// GetStatsRequest matches Xray-core xray.app.stats.command.GetStatsRequest on the wire.
type GetStatsRequest struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Name          string                 `protobuf:"bytes,1,opt,name=name,proto3" json:"name,omitempty"`
	Reset_        bool                   `protobuf:"varint,2,opt,name=reset,proto3" json:"reset,omitempty"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetStatsRequest) Reset() {
	*x = GetStatsRequest{}
	mi := &file_stats_online_proto_msgTypes[0]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *GetStatsRequest) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*GetStatsRequest) ProtoMessage() {}

func (x *GetStatsRequest) ProtoReflect() protoreflect.Message {
	mi := &file_stats_online_proto_msgTypes[0]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

func (x *GetStatsRequest) GetName() string {
	if x != nil {
		return x.Name
	}
	return ""
}

func (x *GetStatsRequest) GetReset_() bool {
	if x != nil {
		return x.Reset_
	}
	return false
}

// GetStatsOnlineIpListResponse matches Xray-core xray.app.stats.command.GetStatsOnlineIpListResponse on the wire.
type GetStatsOnlineIpListResponse struct {
	state         protoimpl.MessageState `protogen:"open.v1"`
	Name          string                 `protobuf:"bytes,1,opt,name=name,proto3" json:"name,omitempty"`
	Ips           map[string]int64       `protobuf:"bytes,2,rep,name=ips,proto3" json:"ips,omitempty" protobuf_key:"bytes,1,opt,name=key,proto3" protobuf_val:"varint,2,opt,name=value,proto3"`
	unknownFields protoimpl.UnknownFields
	sizeCache     protoimpl.SizeCache
}

func (x *GetStatsOnlineIpListResponse) Reset() {
	*x = GetStatsOnlineIpListResponse{}
	mi := &file_stats_online_proto_msgTypes[1]
	ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
	ms.StoreMessageInfo(mi)
}

func (x *GetStatsOnlineIpListResponse) String() string {
	return protoimpl.X.MessageStringOf(x)
}

func (*GetStatsOnlineIpListResponse) ProtoMessage() {}

func (x *GetStatsOnlineIpListResponse) ProtoReflect() protoreflect.Message {
	mi := &file_stats_online_proto_msgTypes[1]
	if x != nil {
		ms := protoimpl.X.MessageStateOf(protoimpl.Pointer(x))
		if ms.LoadMessageInfo() == nil {
			ms.StoreMessageInfo(mi)
		}
		return ms
	}
	return mi.MessageOf(x)
}

func (x *GetStatsOnlineIpListResponse) GetName() string {
	if x != nil {
		return x.Name
	}
	return ""
}

func (x *GetStatsOnlineIpListResponse) GetIps() map[string]int64 {
	if x != nil {
		return x.Ips
	}
	return nil
}

// StatsOnlineClient invokes /xray.app.stats.command.StatsService/GetStatsOnlineIpList.
type StatsOnlineClient interface {
	GetStatsOnlineIpList(ctx context.Context, in *GetStatsRequest, opts ...grpc.CallOption) (*GetStatsOnlineIpListResponse, error)
}

type statsOnlineClient struct {
	cc grpc.ClientConnInterface
}

func NewStatsOnlineClient(cc grpc.ClientConnInterface) StatsOnlineClient {
	return &statsOnlineClient{cc: cc}
}

func (c *statsOnlineClient) GetStatsOnlineIpList(ctx context.Context, in *GetStatsRequest, opts ...grpc.CallOption) (*GetStatsOnlineIpListResponse, error) {
	cOpts := append([]grpc.CallOption{grpc.StaticMethod()}, opts...)
	out := new(GetStatsOnlineIpListResponse)
	if err := c.cc.Invoke(ctx, StatsService_GetStatsOnlineIpList_FullMethodName, in, out, cOpts...); err != nil {
		return nil, err
	}
	return out, nil
}

// StatsOnlineServiceServer is the server interface for GetStatsOnlineIpList (used in tests/mocks).
type StatsOnlineServiceServer interface {
	GetStatsOnlineIpList(context.Context, *GetStatsRequest) (*GetStatsOnlineIpListResponse, error)
}

// FullStatsServiceServer combines StatsServiceServer and StatsOnlineServiceServer on one gRPC service descriptor.
type FullStatsServiceServer interface {
	StatsServiceServer
	StatsOnlineServiceServer
}

type UnimplementedStatsOnlineServiceServer struct{}

func (UnimplementedStatsOnlineServiceServer) GetStatsOnlineIpList(context.Context, *GetStatsRequest) (*GetStatsOnlineIpListResponse, error) {
	return nil, status.Error(codes.Unimplemented, "method GetStatsOnlineIpList not implemented")
}

func _StatsService_GetStatsOnlineIpList_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(GetStatsRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(StatsOnlineServiceServer).GetStatsOnlineIpList(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: StatsService_GetStatsOnlineIpList_FullMethodName,
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(StatsOnlineServiceServer).GetStatsOnlineIpList(ctx, req.(*GetStatsRequest))
	}
	return interceptor(ctx, in, info, handler)
}

// RegisterStatsOnlineServiceServer registers a server handling only GetStatsOnlineIpList.
func RegisterStatsOnlineServiceServer(s grpc.ServiceRegistrar, srv StatsOnlineServiceServer) {
	s.RegisterService(&grpc.ServiceDesc{
		ServiceName: "xray.app.stats.command.StatsService",
		HandlerType: (*StatsOnlineServiceServer)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "GetStatsOnlineIpList",
				Handler:    _StatsService_GetStatsOnlineIpList_Handler,
			},
		},
		Streams:  []grpc.StreamDesc{},
		Metadata: "stats_online.proto",
	}, srv)
}

// RegisterFullStatsServiceServer registers QueryStats, GetSysStats, and GetStatsOnlineIpList on one gRPC server.
func RegisterFullStatsServiceServer(s grpc.ServiceRegistrar, srv FullStatsServiceServer) {
	methods := append([]grpc.MethodDesc(nil), StatsService_ServiceDesc.Methods...)
	methods = append(methods, grpc.MethodDesc{
		MethodName: "GetStatsOnlineIpList",
		Handler:    _StatsService_GetStatsOnlineIpList_Handler,
	})
	s.RegisterService(&grpc.ServiceDesc{
		ServiceName: "xray.app.stats.command.StatsService",
		HandlerType: (*FullStatsServiceServer)(nil),
		Methods:     methods,
		Streams:     []grpc.StreamDesc{},
		Metadata:    "stats_online.proto",
	}, srv)
}

var (
	File_stats_online_proto         protoreflect.FileDescriptor
	file_stats_online_proto_rawDesc []byte
	file_stats_online_proto_once    sync.Once
	file_stats_online_proto_msgTypes = make([]protoimpl.MessageInfo, 3)
	file_stats_online_proto_goTypes  = []any{
		(*GetStatsRequest)(nil),              // 0: xray.panel.stats.GetStatsRequest
		(*GetStatsOnlineIpListResponse)(nil), // 1: xray.panel.stats.GetStatsOnlineIpListResponse
		nil,                                  // 2: xray.panel.stats.GetStatsOnlineIpListResponse.IpsEntry
	}
	file_stats_online_proto_depIdxs = []int32{
		2, // 0: xray.panel.stats.GetStatsOnlineIpListResponse.ips:type_name -> IpsEntry
		1, // [1:1] is the sub-list for method output_type
		1, // [1:1] is the sub-list for method input_type
		1, // [1:1] is the sub-list for extension type_name
		1, // [1:1] is the sub-list for extension extendee
		0, // [0:1] is the sub-list for field type_name
	}
)

func buildStatsOnlineRawDesc() []byte {
	optLabel := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
	repLabel := descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	strType := descriptorpb.FieldDescriptorProto_TYPE_STRING
	boolType := descriptorpb.FieldDescriptorProto_TYPE_BOOL
	int64Type := descriptorpb.FieldDescriptorProto_TYPE_INT64
	msgType := descriptorpb.FieldDescriptorProto_TYPE_MESSAGE

	fdp := &descriptorpb.FileDescriptorProto{
		Name:    gproto.String("stats_online.proto"),
		Package: gproto.String("xray.panel.stats"),
		Syntax:  gproto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: gproto.String("GetStatsRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     gproto.String("name"),
						Number:   gproto.Int32(1),
						Label:    &optLabel,
						Type:     &strType,
						JsonName: gproto.String("name"),
					},
					{
						Name:     gproto.String("reset"),
						Number:   gproto.Int32(2),
						Label:    &optLabel,
						Type:     &boolType,
						JsonName: gproto.String("reset"),
					},
				},
			},
			{
				Name: gproto.String("GetStatsOnlineIpListResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					{
						Name:     gproto.String("name"),
						Number:   gproto.Int32(1),
						Label:    &optLabel,
						Type:     &strType,
						JsonName: gproto.String("name"),
					},
					{
						Name:     gproto.String("ips"),
						Number:   gproto.Int32(2),
						Label:    &repLabel,
						Type:     &msgType,
						TypeName: gproto.String(".xray.panel.stats.GetStatsOnlineIpListResponse.IpsEntry"),
						JsonName: gproto.String("ips"),
					},
				},
				NestedType: []*descriptorpb.DescriptorProto{
					{
						Name: gproto.String("IpsEntry"),
						Options: &descriptorpb.MessageOptions{
							MapEntry: gproto.Bool(true),
						},
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     gproto.String("key"),
								Number:   gproto.Int32(1),
								Label:    &optLabel,
								Type:     &strType,
								JsonName: gproto.String("key"),
							},
							{
								Name:     gproto.String("value"),
								Number:   gproto.Int32(2),
								Label:    &optLabel,
								Type:     &int64Type,
								JsonName: gproto.String("value"),
							},
						},
					},
				},
			},
		},
	}

	raw, err := gproto.Marshal(fdp)
	if err != nil {
		panic("failed to marshal stats_online FileDescriptorProto: " + err.Error())
	}
	return raw
}

func init() {
	file_stats_online_proto_init()
}

func file_stats_online_proto_init() {
	file_stats_online_proto_once.Do(func() {
		if File_stats_online_proto != nil {
			return
		}
		file_stats_online_proto_rawDesc = buildStatsOnlineRawDesc()
		out := protoimpl.TypeBuilder{
			File: protoimpl.DescBuilder{
				GoPackagePath: reflect.TypeOf(GetStatsRequest{}).PkgPath(),
				RawDescriptor: file_stats_online_proto_rawDesc,
				NumEnums:      0,
				NumMessages:   3,
				NumExtensions: 0,
				NumServices:   0,
			},
			GoTypes:           file_stats_online_proto_goTypes,
			DependencyIndexes: file_stats_online_proto_depIdxs,
			MessageInfos:      file_stats_online_proto_msgTypes,
		}.Build()
		File_stats_online_proto = out.File
		file_stats_online_proto_goTypes = nil
		file_stats_online_proto_depIdxs = nil
	})
}
