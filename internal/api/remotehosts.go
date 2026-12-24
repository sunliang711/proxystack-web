package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"proxystack-web/internal/app"
	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/remotehost"
	"proxystack-web/internal/sshutil"
)

type probeHostKeyInput struct {
	Body struct {
		SSHHost string `json:"ssh_host"`
		SSHPort int    `json:"ssh_port" minimum:"0" maximum:"65535"`
	}
}

type probeHostKeyOutput struct {
	Body sshutil.HostKeyProbeResult
}

type realityKeyPairOutput struct {
	Body struct {
		PrivateKey string `json:"private_key"`
		PublicKey  string `json:"public_key"`
		ShortID    string `json:"short_id"`
	}
}

type remoteHostsOutput struct {
	Body []app.RemoteHostView
}

type remoteHostOutput struct {
	Body app.RemoteHostView
}

type remoteHostSaveInput struct {
	Body configdoc.RemoteHost
}

type remoteHostUpdateInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body configdoc.RemoteHost
}

type remoteHostInspectOutput struct {
	Body remotehost.InspectResult
}

type remoteHostAdoptInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Instance string `json:"instance"`
	}
}

type remoteHostClientAddInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body configdoc.RemoteHostClient
}

type remoteHostClientUpdateInput struct {
	ID       int64 `path:"id" minimum:"1"`
	ClientID int64 `path:"client_id" minimum:"1"`
	Body     configdoc.RemoteHostClient
}

type remoteHostClientPath struct {
	ID       int64 `path:"id" minimum:"1"`
	ClientID int64 `path:"client_id" minimum:"1"`
}

type remoteHostClientConfigOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         app.RemoteHostClientConfig
}

type resolveRemoteHostUpstreamInput struct {
	Body struct {
		RemoteHost   string `json:"remote_host"`
		User         string `json:"user,omitempty"`
		Profile      string `json:"profile,omitempty"`
		RemoteClient string `json:"remote_client,omitempty"`
	}
}

type resolveRemoteHostUpstreamOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		Config configdoc.RawMapping `json:"config"`
	}
}

type promoteRemoteHostUpstreamInput struct {
	Body struct {
		NameHint     string `json:"name_hint,omitempty"`
		RemoteHost   string `json:"remote_host"`
		User         string `json:"user,omitempty"`
		Profile      string `json:"profile,omitempty"`
		RemoteClient string `json:"remote_client,omitempty"`
	}
}

type promoteRemoteHostUpstreamOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         app.StandaloneNodeView
}

func registerRemoteHosts(api huma.API, s *Server) {
	reg := func(op huma.Operation) huma.Operation {
		op.Tags = []string{"remote-hosts"}
		return secured(op)
	}

	huma.Register(api, reg(huma.Operation{OperationID: "getPanelSSHIdentity", Method: http.MethodGet, Path: "/api/ssh/identity", Summary: "查看全系统共用的面板 SSH 公钥"}),
		func(ctx context.Context, _ *struct{}) (*sshPublishIdentityOutput, error) {
			identity, err := s.svc.PanelSSHIdentity(ctx)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &sshPublishIdentityOutput{Body: *identity}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "generatePanelSSHIdentity", Method: http.MethodPost, Path: "/api/ssh/identity", Summary: "生成全系统共用的面板 SSH 密钥"}),
		func(ctx context.Context, _ *struct{}) (*sshPublishIdentityOutput, error) {
			identity, err := s.svc.GeneratePanelSSHIdentity(ctx, actorFrom(ctx))
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &sshPublishIdentityOutput{Body: *identity}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "probeSSHHostKey", Method: http.MethodPost, Path: "/api/ssh/host-key", Summary: "探测目标 SSH 主机的公钥与指纹"}),
		func(ctx context.Context, in *probeHostKeyInput) (*probeHostKeyOutput, error) {
			res, err := s.svc.ProbeSSHHostKey(ctx, in.Body.SSHHost, in.Body.SSHPort)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &probeHostKeyOutput{Body: *res}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "generateRealityKeyPair", Method: http.MethodPost, Path: "/api/crypto/reality-keypair", Summary: "生成 X25519 Reality 密钥对与 ShortID"}),
		func(ctx context.Context, _ *struct{}) (*realityKeyPairOutput, error) {
			priv, pub := configdoc.RandomRealityKeyPair()
			out := &realityKeyPairOutput{}
			out.Body.PrivateKey = priv
			out.Body.PublicKey = pub
			out.Body.ShortID = configdoc.RandomShortID()
			return out, nil
		})

	huma.Register(api, reg(huma.Operation{OperationID: "listRemoteHosts", Method: http.MethodGet, Path: "/api/remote-hosts", Summary: "远端主机列表"}),
		func(ctx context.Context, _ *struct{}) (*remoteHostsOutput, error) {
			hosts, err := s.svc.ListRemoteHosts(ctx)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostsOutput{Body: hosts}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "createRemoteHost", Method: http.MethodPost, Path: "/api/remote-hosts", Summary: "创建远端主机"}),
		func(ctx context.Context, in *remoteHostSaveInput) (*remoteHostOutput, error) {
			host, err := s.svc.CreateRemoteHost(ctx, actorFrom(ctx), in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "getRemoteHost", Method: http.MethodGet, Path: "/api/remote-hosts/{id}", Summary: "查看远端主机详情"}),
		func(ctx context.Context, in *idPath) (*remoteHostOutput, error) {
			host, err := s.svc.GetRemoteHost(ctx, in.ID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "updateRemoteHost", Method: http.MethodPut, Path: "/api/remote-hosts/{id}", Summary: "更新远端主机配置"}),
		func(ctx context.Context, in *remoteHostUpdateInput) (*remoteHostOutput, error) {
			host, err := s.svc.UpdateRemoteHost(ctx, actorFrom(ctx), in.ID, in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "deleteRemoteHost", Method: http.MethodDelete, Path: "/api/remote-hosts/{id}", Summary: "删除远端主机", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			if err := s.svc.DeleteRemoteHost(ctx, actorFrom(ctx), in.ID); err != nil {
				return nil, toHTTPError(err)
			}
			return nil, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "inspectRemoteHost", Method: http.MethodPost, Path: "/api/remote-hosts/{id}/inspect", Summary: "SSH 探测远端主机环境与存量 Xray 实例"}),
		func(ctx context.Context, in *idPath) (*remoteHostInspectOutput, error) {
			res, err := s.svc.InspectRemoteHost(ctx, actorFrom(ctx), in.ID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostInspectOutput{Body: *res}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "adoptRemoteHost", Method: http.MethodPost, Path: "/api/remote-hosts/{id}/adopt", Summary: "从探测结果导入存量 Xray 配置与独立客户端"}),
		func(ctx context.Context, in *remoteHostAdoptInput) (*remoteHostOutput, error) {
			host, err := s.svc.AdoptRemoteHostInstance(ctx, actorFrom(ctx), in.ID, in.Body.Instance)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "applyRemoteHost", Method: http.MethodPost, Path: "/api/remote-hosts/{id}/apply", Summary: "通过 SSH 部署或更新远端主机节点（后台任务）", DefaultStatus: http.StatusAccepted}),
		func(ctx context.Context, in *idPath) (*taskIDOutput, error) {
			taskID, err := s.svc.ApplyRemoteHost(ctx, actorFrom(ctx), in.ID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			out := &taskIDOutput{}
			out.Body.TaskID = taskID
			return out, nil
		})

	huma.Register(api, reg(huma.Operation{OperationID: "addRemoteHostClient", Method: http.MethodPost, Path: "/api/remote-hosts/{id}/clients", Summary: "添加独立客户端并热同步到远端主机"}),
		func(ctx context.Context, in *remoteHostClientAddInput) (*remoteHostOutput, error) {
			host, err := s.svc.AddRemoteHostClient(ctx, actorFrom(ctx), in.ID, in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "updateRemoteHostClient", Method: http.MethodPut, Path: "/api/remote-hosts/{id}/clients/{client_id}", Summary: "修改独立客户端并热同步到远端主机"}),
		func(ctx context.Context, in *remoteHostClientUpdateInput) (*remoteHostOutput, error) {
			host, err := s.svc.UpdateRemoteHostClient(ctx, actorFrom(ctx), in.ID, in.ClientID, in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "deleteRemoteHostClient", Method: http.MethodDelete, Path: "/api/remote-hosts/{id}/clients/{client_id}", Summary: "删除独立客户端并热移除"}),
		func(ctx context.Context, in *remoteHostClientPath) (*remoteHostOutput, error) {
			host, err := s.svc.DeleteRemoteHostClient(ctx, actorFrom(ctx), in.ID, in.ClientID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostOutput{Body: *host}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "getRemoteHostClientConfig", Method: http.MethodGet, Path: "/api/remote-hosts/{id}/clients/{client_id}/config", Summary: "导出独立客户端连接配置（记入审计日志）"}),
		func(ctx context.Context, in *remoteHostClientPath) (*remoteHostClientConfigOutput, error) {
			cfg, err := s.svc.GetRemoteHostClientConfig(ctx, actorFrom(ctx), in.ID, in.ClientID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &remoteHostClientConfigOutput{CacheControl: "no-store", Body: *cfg}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "resolveRemoteHostUpstream", Method: http.MethodPost, Path: "/api/remote-hosts/resolve-upstream", Summary: "将远端主机上游解析为独立节点配置（记入审计日志）"}),
		func(ctx context.Context, in *resolveRemoteHostUpstreamInput) (*resolveRemoteHostUpstreamOutput, error) {
			cfg, err := s.svc.ResolveRemoteHostUpstreamConfig(ctx, actorFrom(ctx), configdoc.Upstream{
				RemoteHost:   in.Body.RemoteHost,
				User:         in.Body.User,
				Profile:      in.Body.Profile,
				RemoteClient: in.Body.RemoteClient,
			})
			if err != nil {
				return nil, toHTTPError(err)
			}
			out := &resolveRemoteHostUpstreamOutput{CacheControl: "no-store"}
			out.Body.Config = cfg
			return out, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "promoteRemoteHostUpstream", Method: http.MethodPost, Path: "/api/remote-hosts/promote-upstream", Summary: "将远端主机上游创建为全局独立节点（记入审计日志）"}),
		func(ctx context.Context, in *promoteRemoteHostUpstreamInput) (*promoteRemoteHostUpstreamOutput, error) {
			view, err := s.svc.PromoteRemoteHostUpstream(ctx, actorFrom(ctx), in.Body.NameHint, configdoc.Upstream{
				RemoteHost:   in.Body.RemoteHost,
				User:         in.Body.User,
				Profile:      in.Body.Profile,
				RemoteClient: in.Body.RemoteClient,
			})
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &promoteRemoteHostUpstreamOutput{CacheControl: "no-store", Body: *view}, nil
		})
}
