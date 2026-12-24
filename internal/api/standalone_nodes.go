package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"proxystack-web/internal/app"
	"proxystack-web/internal/configdoc"
)

type standaloneNodesOutput struct {
	Body []app.StandaloneNodeView
}

type standaloneNodeOutput struct {
	Body app.StandaloneNodeView
}

type standaloneNodeSecretsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         []configdoc.StandaloneNode
}

type standaloneNodeSaveInput struct {
	Body configdoc.StandaloneNode
}

type standaloneNodeUpdateInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body configdoc.StandaloneNode
}

func registerStandaloneNodes(api huma.API, s *Server) {
	reg := func(op huma.Operation) huma.Operation {
		op.Tags = []string{"standalone-nodes"}
		return secured(op)
	}

	huma.Register(api, reg(huma.Operation{OperationID: "listStandaloneNodes", Method: http.MethodGet, Path: "/api/standalone-nodes", Summary: "独立节点列表"}),
		func(ctx context.Context, _ *struct{}) (*standaloneNodesOutput, error) {
			nodes, err := s.svc.ListStandaloneNodes(ctx)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &standaloneNodesOutput{Body: nodes}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "getStandaloneNodeSecrets", Method: http.MethodGet, Path: "/api/standalone-nodes/secrets", Summary: "查看独立节点明文凭据（记入审计日志）"}),
		func(ctx context.Context, _ *struct{}) (*standaloneNodeSecretsOutput, error) {
			nodes, err := s.svc.ListStandaloneNodeSecrets(ctx, actorFrom(ctx))
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &standaloneNodeSecretsOutput{CacheControl: "no-store", Body: nodes}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "createStandaloneNode", Method: http.MethodPost, Path: "/api/standalone-nodes", Summary: "新建独立节点", DefaultStatus: http.StatusCreated}),
		func(ctx context.Context, in *standaloneNodeSaveInput) (*standaloneNodeOutput, error) {
			node, err := s.svc.CreateStandaloneNode(ctx, actorFrom(ctx), in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &standaloneNodeOutput{Body: *node}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "updateStandaloneNode", Method: http.MethodPut, Path: "/api/standalone-nodes/{id}", Summary: "更新独立节点"}),
		func(ctx context.Context, in *standaloneNodeUpdateInput) (*standaloneNodeOutput, error) {
			node, err := s.svc.UpdateStandaloneNode(ctx, actorFrom(ctx), in.ID, in.Body)
			if err != nil {
				return nil, toHTTPError(err)
			}
			return &standaloneNodeOutput{Body: *node}, nil
		})
	huma.Register(api, reg(huma.Operation{OperationID: "deleteStandaloneNode", Method: http.MethodDelete, Path: "/api/standalone-nodes/{id}", Summary: "删除独立节点", DefaultStatus: http.StatusNoContent}),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			if err := s.svc.DeleteStandaloneNode(ctx, actorFrom(ctx), in.ID); err != nil {
				return nil, toHTTPError(err)
			}
			return nil, nil
		})
}
