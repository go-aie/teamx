package room

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/mark3labs/mcp-go/mcp"
)

func inputListSchema() json.RawMessage        { return inputstream.ListSchema() }
func inputReadSchema() json.RawMessage        { return json.RawMessage(membertools.InboxReadSchema) }
func inputToolDescription(name string) string { return membertools.InboxDescription(name) }
func (h *mcpHTTP) addInputTools() {
	h.addOutputTool(mcp.NewToolWithRawSchema("inbox_read", inputToolDescription("inbox_read"), inputReadSchema()), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, func(context.Context) error, func(), error) {
		data, err := json.Marshal(req.GetRawArguments())
		if err != nil {
			return nil, nil, nil, err
		}
		s, err := inputSessionFrom(ctx)
		if err != nil {
			return nil, nil, nil, err
		}
		call, _ := ctx.Value(inputCallKey{}).(string)
		return s.readStream(ctx, call, data)
	})
	listTool := mcp.NewToolWithRawSchema("inbox_list", inputToolDescription("inbox_list"), inputListSchema())
	listTool.Annotations.ReadOnlyHint = mcp.ToBoolPtr(true)
	h.server.AddTool(listTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		data, err := json.Marshal(req.GetRawArguments())
		if err != nil {
			return nil, err
		}
		s, err := inputSessionFrom(ctx)
		if err != nil {
			return nil, err
		}
		v, err := s.listInputStreams(ctx, data)
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(v)
		return mcp.NewToolResultText(string(b)), err
	})
}
func (s *inputSession) listInputStreams(ctx context.Context, data []byte) (any, error) {
	if !s.storage.owns(ctx) {
		return inputOwnerValue(ctx, s.storage, "list_streams", func(ctx context.Context) (any, error) { return s.listInputStreams(ctx, data) })
	}

	if err := s.check(ctx); err != nil {
		return nil, err
	}
	q, err := inputstream.DecodeList(data)
	if err != nil {
		return nil, err
	}
	if q.Cursor != "" {
		for i := len(s.storage.catalogs) - 1; i >= 0; i-- {
			v, err := s.storage.catalogs[i].ReadableList(q)
			if err == nil {
				return s.chargeDiscoveryOwned(ctx, v)
			}
			if !errors.Is(err, inputstream.ErrExpired) {
				return nil, err
			}
		}
		return nil, errors.New("Directory expired; call inbox_list with empty arguments to refresh")
	}
	c, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	s.storage.keepInputCatalog(c)
	v, err := c.ReadableList(q)
	if err != nil {
		return nil, err
	}
	return s.chargeDiscoveryOwned(ctx, v)
}
func (s *inputSession) chargeDiscovery(v any) (any, error) {
	return inputOwnerValue(context.Background(), s.storage, "charge_discovery", func(ctx context.Context) (any, error) { return s.chargeDiscoveryOwned(ctx, v) })
}
func (s *inputSession) chargeDiscoveryOwned(ctx context.Context, v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if err := s.coordinate(ctx, func(r inputstream.ExecutionStorage) error { return r.ChargeDiscovery(s.execution, len(b)) }); err != nil {
		if errors.Is(err, inputstream.ErrCapacity) {
			reason := "discovery_budget_exhausted"
			return map[string]string{"stop_reason": reason}, nil
		}
		return nil, err
	}
	s.rememberDirectory(v)
	return v, nil
}
