package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"proxystack-web/internal/configdoc"
)

const ActionConfigStandaloneNodes = "config.standalone_nodes"

// StandaloneNodeView 返回前端展示的独立节点及其被引用的 Stack 列表（敏感凭据已遮蔽）。
type StandaloneNodeView struct {
	configdoc.StandaloneNode
	ReferencedBy []string `json:"referenced_by"`
}

// ListStandaloneNodes 返回全部全局独立节点（敏感字段已遮蔽）。
func (s *Service) ListStandaloneNodes(ctx context.Context) ([]StandaloneNodeView, error) {
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	return buildStandaloneNodeViews(doc), nil
}

// ListStandaloneNodeSecrets 返回包含明文凭据的独立节点列表，并记入审计日志。
func (s *Service) ListStandaloneNodeSecrets(ctx context.Context, actor Actor) ([]configdoc.StandaloneNode, error) {
	doc, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.AuditSecretView(ctx, actor, "standalone_nodes"); err != nil {
		return nil, err
	}
	return doc.StandaloneNodes, nil
}

// CreateStandaloneNode 新增一条全局独立节点。
func (s *Service) CreateStandaloneNode(ctx context.Context, actor Actor, input configdoc.StandaloneNode) (*StandaloneNodeView, error) {
	input.ID = 0
	input.Name = strings.TrimSpace(input.Name)
	change := &ConfigChange{
		Action:  ActionConfigStandaloneNodes,
		Object:  "standalone_node:" + input.Name,
		Summary: "新增独立节点 " + input.Name,
	}
	var createdID int64
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		change.Scope = fmt.Sprintf("standalone_nodes[%d]", len(doc.StandaloneNodes))
		doc.StandaloneNodes = append(doc.StandaloneNodes, input)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if idx := doc.StandaloneNodeByName(input.Name); idx >= 0 {
		createdID = doc.StandaloneNodes[idx].ID
	}
	return findStandaloneNodeView(doc, createdID)
}

// UpdateStandaloneNode 修改全局独立节点，改名时同步所有引用它的 Stack 上游。
func (s *Service) UpdateStandaloneNode(ctx context.Context, actor Actor, id int64, input configdoc.StandaloneNode) (*StandaloneNodeView, error) {
	input.ID = id
	input.Name = strings.TrimSpace(input.Name)
	change := &ConfigChange{
		Action:  ActionConfigStandaloneNodes,
		Object:  "standalone_node:" + input.Name,
		Summary: "修改独立节点 " + input.Name,
	}
	doc, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.StandaloneNodeByID(id)
		if idx < 0 {
			return ErrNotFound
		}
		old := doc.StandaloneNodes[idx]
		change.Scope = fmt.Sprintf("standalone_nodes[%d]", idx)
		configdoc.UnmaskStandaloneNode(&input, &old)
		configdoc.RenameStandaloneNode(doc, old.Name, input.Name)
		doc.StandaloneNodes[idx] = input
		return nil
	})
	if err != nil {
		return nil, err
	}
	return findStandaloneNodeView(doc, id)
}

// DeleteStandaloneNode 删除未被任何 Stack 引用的独立节点。
func (s *Service) DeleteStandaloneNode(ctx context.Context, actor Actor, id int64) error {
	change := &ConfigChange{Action: ActionConfigStandaloneNodes}
	_, err := s.mutateConfig(ctx, actor, change, func(doc *configdoc.Document) error {
		idx := doc.StandaloneNodeByID(id)
		if idx < 0 {
			return ErrNotFound
		}
		node := doc.StandaloneNodes[idx]
		if refs := standaloneNodeReferences(doc, node.Name); len(refs) > 0 {
			return &FieldError{
				Field:   "node",
				Message: fmt.Sprintf("独立节点 %s 仍被 Stack %s 引用，请先移除引用", node.Name, strings.Join(refs, "、")),
			}
		}
		change.Object = "standalone_node:" + node.Name
		change.Summary = "删除独立节点 " + node.Name
		doc.StandaloneNodes = append(doc.StandaloneNodes[:idx], doc.StandaloneNodes[idx+1:]...)
		return nil
	})
	return err
}

func buildStandaloneNodeViews(doc *configdoc.Document) []StandaloneNodeView {
	out := make([]StandaloneNodeView, 0, len(doc.StandaloneNodes))
	for _, node := range doc.StandaloneNodes {
		masked := configdoc.StandaloneNode{ID: node.ID, Name: node.Name, Config: node.Config.Clone()}
		configdoc.MaskStandaloneNode(&masked)
		out = append(out, StandaloneNodeView{
			StandaloneNode: masked,
			ReferencedBy:   standaloneNodeReferences(doc, node.Name),
		})
	}
	return out
}

func findStandaloneNodeView(doc *configdoc.Document, id int64) (*StandaloneNodeView, error) {
	for _, view := range buildStandaloneNodeViews(doc) {
		if view.ID == id {
			return &view, nil
		}
	}
	return nil, ErrNotFound
}

func standaloneNodeReferences(doc *configdoc.Document, nodeName string) []string {
	refs := []string{}
	for _, stack := range doc.Stacks {
		for _, upstream := range stack.Mihomo.Upstreams {
			if upstream.IsStandaloneNodeReference() && upstream.Node == nodeName && !slices.Contains(refs, stack.Name) {
				refs = append(refs, stack.Name)
			}
		}
	}
	return refs
}
