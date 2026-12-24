package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"proxystack-web/internal/app"
	"proxystack-web/internal/configdoc"
)

type globalProvidersOutput struct {
	Body []app.GlobalProviderView
}

type globalProviderOutput struct {
	Body app.GlobalProviderView
}

type providerSecretsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         []app.ProviderSecret
}

type providerSaveInput struct {
	Body configdoc.Provider
}

type providerDirectNodesInput struct {
	ID   int64 `path:"id"`
	Body struct {
		DirectNodes []configdoc.ProviderDirectNode `json:"direct_nodes"`
	}
}

type providerPutInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body configdoc.Provider
}

type globalProviderNodeDetailsInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Name   string `json:"name" minLength:"1" maxLength:"4096"`
		Reveal bool   `json:"reveal"`
	}
}

type providersOutput struct {
	Body []app.ProviderView
}

type providerUpdateInput struct {
	ID         int64 `path:"id"`
	ProviderID int64 `path:"provider_id"`
}

type providerNodesOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         []app.ProviderNodeSummary
}

type providerNodeDetailsInput struct {
	ID         int64 `path:"id"`
	ProviderID int64 `path:"provider_id"`
	Body       struct {
		Name   string `json:"name" minLength:"1" maxLength:"4096"`
		Reveal bool   `json:"reveal"`
	}
}

type providerNodeDetailsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         app.ProviderNodeDetails
}

// registerProviders keeps subscription operations behind the existing session and CSRF middleware.
func registerProviders(api huma.API, s *Server) {
	huma.Register(api, secured(huma.Operation{OperationID: "listProviders", Method: http.MethodGet, Path: "/api/providers", Tags: []string{"providers"}, Summary: "全局订阅来源列表"}),
		func(ctx context.Context, _ *struct{}) (*globalProvidersOutput, error) {
			views, err := s.svc.ListGlobalProviders(ctx)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &globalProvidersOutput{Body: views}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "getProviderSecrets", Method: http.MethodGet, Path: "/api/providers/secrets", Tags: []string{"providers"}, Summary: "查看订阅来源明文地址（记入审计日志）"}),
		func(ctx context.Context, _ *struct{}) (*providerSecretsOutput, error) {
			secrets, err := s.svc.ListProviderSecrets(ctx, actorFrom(ctx))
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providerSecretsOutput{CacheControl: "no-store", Body: secrets}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "createProvider", Method: http.MethodPost, Path: "/api/providers", Tags: []string{"providers"}, Summary: "新建订阅来源", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *providerSaveInput) (*globalProviderOutput, error) {
			view, err := s.svc.CreateProvider(ctx, actorFrom(ctx), in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &globalProviderOutput{Body: *view}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "updateProvider", Method: http.MethodPut, Path: "/api/providers/{id}", Tags: []string{"providers"}, Summary: "更新订阅来源"}),
		func(ctx context.Context, in *providerPutInput) (*globalProviderOutput, error) {
			view, err := s.svc.UpdateProvider(ctx, actorFrom(ctx), in.ID, in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &globalProviderOutput{Body: *view}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "updateProviderDirectNodes", Method: http.MethodPut, Path: "/api/providers/{id}/direct-nodes", Tags: []string{"providers"}, Summary: "更新全局订阅来源勾选的直连节点"}),
		func(ctx context.Context, in *providerDirectNodesInput) (*globalProviderOutput, error) {
			view, err := s.svc.UpdateProviderDirectNodes(ctx, actorFrom(ctx), in.ID, in.Body.DirectNodes)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &globalProviderOutput{Body: *view}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "deleteProvider", Method: http.MethodDelete, Path: "/api/providers/{id}", Tags: []string{"providers"}, Summary: "删除订阅来源", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			if err := s.svc.DeleteProvider(ctx, actorFrom(ctx), in.ID); err != nil {
				return nil, toHTTPError(err)
			}
			return nil, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "updateProviderRuntime", Method: http.MethodPost, Path: "/api/providers/{id}/update", Tags: []string{"providers"}, Summary: "在已引用的运行中 Stack 上更新订阅", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			if err := s.svc.UpdateGlobalProvider(ctx, actorFrom(ctx), in.ID); err != nil {
				return nil, toHTTPError(err)
			}
			return nil, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "listGlobalProviderNodes", Method: http.MethodGet, Path: "/api/providers/{id}/nodes", Tags: []string{"providers"}, Summary: "查看全局订阅来源的实时节点列表"}),
		func(ctx context.Context, in *idPath) (*providerNodesOutput, error) {
			nodes, err := s.svc.ListGlobalProviderNodes(ctx, in.ID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providerNodesOutput{CacheControl: "no-store", Body: nodes}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "getGlobalProviderNodeDetails", Method: http.MethodPost, Path: "/api/providers/{id}/nodes/detail", Tags: []string{"providers"}, Summary: "查看全局订阅来源单节点详情，查看凭据记入审计"}),
		func(ctx context.Context, in *globalProviderNodeDetailsInput) (*providerNodeDetailsOutput, error) {
			details, err := s.svc.GetGlobalProviderNodeDetails(ctx, actorFrom(ctx), in.ID, in.Body.Name, in.Body.Reveal)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providerNodeDetailsOutput{CacheControl: "no-store", Body: *details}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "listProviderNodes", Method: http.MethodGet, Path: "/api/stacks/{id}/providers/{provider_id}/nodes", Tags: []string{"ops"}, Summary: "上游订阅节点的地址和端口"}),
		func(ctx context.Context, in *providerUpdateInput) (*providerNodesOutput, error) {
			nodes, err := s.svc.ListProviderNodes(ctx, in.ID, in.ProviderID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providerNodesOutput{CacheControl: "no-store", Body: nodes}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "getProviderNodeDetails", Method: http.MethodPost, Path: "/api/stacks/{id}/providers/{provider_id}/nodes/detail", Tags: []string{"ops"}, Summary: "查看上游订阅节点配置，查看凭据记入审计"}),
		func(ctx context.Context, in *providerNodeDetailsInput) (*providerNodeDetailsOutput, error) {
			details, err := s.svc.GetProviderNodeDetails(ctx, actorFrom(ctx), in.ID, in.ProviderID, in.Body.Name, in.Body.Reveal)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providerNodeDetailsOutput{CacheControl: "no-store", Body: *details}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "listStackProviders", Method: http.MethodGet, Path: "/api/stacks/{id}/providers", Tags: []string{"ops"}, Summary: "上游订阅的运行状态和节点"}),
		func(ctx context.Context, in *idPath) (*providersOutput, error) {
			views, err := s.svc.ListStackProviders(ctx, in.ID)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &providersOutput{Body: views}, nil
		})
	huma.Register(api, secured(huma.Operation{OperationID: "updateStackProvider", Method: http.MethodPost, Path: "/api/stacks/{id}/providers/{provider_id}/update", Tags: []string{"ops"}, Summary: "立即更新上游订阅", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *providerUpdateInput) (*struct{}, error) {
			if err := s.svc.UpdateStackProvider(ctx, actorFrom(ctx), in.ID, in.ProviderID); err != nil {
				return nil, toHTTPError(err)
			}
			return nil, nil
		})
}
