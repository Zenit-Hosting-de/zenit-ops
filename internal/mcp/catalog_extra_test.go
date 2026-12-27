package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

func newExtraTestServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "extra-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.Close()
	})
	return srv, dataDir, wsDir
}

func validateJSONSchemaObject(t *testing.T, path string, schema map[string]any, isRoot bool, requirePropDesc bool) {
	t.Helper()
	if schema == nil {
		t.Errorf("%s: schema is nil", path)
		return
	}

	rawType, hasType := schema["type"]
	if !hasType {
		t.Errorf("%s: missing schema \"type\"", path)
		return
	}
	schemaType, ok := rawType.(string)
	if !ok || strings.TrimSpace(schemaType) == "" {
		t.Errorf("%s: schema \"type\" must be non-empty string, got %T (%v)", path, rawType, rawType)
		return
	}
	switch schemaType {
	case "object", "array", "string", "integer", "number", "boolean", "null":
	default:
		t.Errorf("%s: unsupported schema \"type\" %q", path, schemaType)
	}

	if isRoot && schemaType != "object" {
		t.Errorf("%s: root inputSchema must have type \"object\", got %q", path, schemaType)
	}

	if rawDesc, hasDesc := schema["description"]; hasDesc {
		desc, ok := rawDesc.(string)
		if !ok || strings.TrimSpace(desc) == "" {
			t.Errorf("%s: schema \"description\" must be non-empty string, got %T (%v)", path, rawDesc, rawDesc)
		}
	} else if !isRoot && requirePropDesc {
		t.Errorf("%s: missing property \"description\"", path)
	}

	if rawEnum, hasEnum := schema["enum"]; hasEnum {
		switch vals := rawEnum.(type) {
		case []string:
			if len(vals) == 0 {
				t.Errorf("%s: empty enum slice", path)
			}
			seen := make(map[string]bool, len(vals))
			for _, v := range vals {
				if v != strings.TrimSpace(v) {
					t.Errorf("%s: enum entry %q has leading/trailing whitespace", path, v)
				}
				if seen[v] {
					t.Errorf("%s: duplicate enum entry %q", path, v)
				}
				seen[v] = true
			}
		case []any:
			if len(vals) == 0 {
				t.Errorf("%s: empty enum slice", path)
			}
		default:
			t.Errorf("%s: unexpected enum type %T", path, rawEnum)
		}
	}

	switch schemaType {
	case "object":
		propsMap := map[string]any{}
		if rawProps, hasProps := schema["properties"]; hasProps {
			pm, ok := rawProps.(map[string]any)
			if !ok || pm == nil {
				t.Errorf("%s: \"properties\" must be non-nil map[string]any, got %T", path, rawProps)
				return
			}
			propsMap = pm
			for propName, propRaw := range pm {
				if strings.TrimSpace(propName) == "" {
					t.Errorf("%s: empty property name", path)
					continue
				}
				propSchema, ok := propRaw.(map[string]any)
				if !ok {
					t.Errorf("%s.properties.%s: must be map[string]any, got %T", path, propName, propRaw)
					continue
				}
				validateJSONSchemaObject(t, path+".properties."+propName, propSchema, false, isRoot && requirePropDesc)
			}
		} else if isRoot {
			t.Errorf("%s: root object schema missing \"properties\"", path)
		}

		if rawReq, hasReq := schema["required"]; hasReq {
			var reqNames []string
			switch rv := rawReq.(type) {
			case []string:
				reqNames = rv
			case []any:
				for _, item := range rv {
					s, ok := item.(string)
					if !ok {
						t.Errorf("%s: required entry must be string, got %T", path, item)
						continue
					}
					reqNames = append(reqNames, s)
				}
			default:
				t.Errorf("%s: \"required\" must be []string or []any, got %T", path, rawReq)
			}
			seenReq := make(map[string]bool, len(reqNames))
			for _, reqName := range reqNames {
				if strings.TrimSpace(reqName) == "" {
					t.Errorf("%s: empty entry in \"required\"", path)
					continue
				}
				if seenReq[reqName] {
					t.Errorf("%s: duplicate entry %q in \"required\"", path, reqName)
				}
				seenReq[reqName] = true
				if _, exists := propsMap[reqName]; !exists {
					t.Errorf("%s: required field %q is not defined in \"properties\"", path, reqName)
				}
			}
		}

		if rawAdd, hasAdd := schema["additionalProperties"]; hasAdd {
			switch addVal := rawAdd.(type) {
			case bool:
			case map[string]any:
				if addType, ok := addVal["type"].(string); !ok || strings.TrimSpace(addType) == "" {
					t.Errorf("%s.additionalProperties: missing or empty type", path)
				}
			default:
				t.Errorf("%s: unexpected additionalProperties type %T", path, rawAdd)
			}
		}

	case "array":
		rawItems, hasItems := schema["items"]
		if !hasItems {
			t.Errorf("%s: array schema missing \"items\"", path)
			return
		}
		itemsSchema, ok := rawItems.(map[string]any)
		if !ok || itemsSchema == nil {
			t.Errorf("%s.items: must be non-nil map[string]any, got %T", path, rawItems)
			return
		}
		// Item schemas do not always repeat descriptions already provided on the parent array property.
		itemType, ok := itemsSchema["type"].(string)
		if !ok || strings.TrimSpace(itemType) == "" {
			t.Errorf("%s.items: missing or empty \"type\"", path)
			return
		}
		if itemType == "object" {
			validateJSONSchemaObject(t, path+".items", itemsSchema, true, false)
		}
	}
}

func TestMCPCatalogExtra(t *testing.T) {
	t.Run("All96ToolsHaveValidNamesDescriptionsAndSchemas", func(t *testing.T) {
		const wantCount = 96
		if len(toolCatalog) != wantCount {
			t.Fatalf("expected %d entries in toolCatalog, got %d", wantCount, len(toolCatalog))
		}
		catalog := Catalog()
		if len(catalog) != wantCount {
			t.Fatalf("expected %d entries from Catalog(), got %d", wantCount, len(catalog))
		}

		seen := make(map[string]bool, len(toolCatalog))
		for i, def := range toolCatalog {
			name := def.Info.Name
			if strings.TrimSpace(name) == "" {
				t.Fatalf("tool[%d]: empty name", i)
			}
			if name != strings.TrimSpace(name) || strings.ContainsAny(name, " \t\r\n") {
				t.Errorf("tool[%d] %q: name contains leading/trailing or internal whitespace", i, name)
			}
			if !strings.HasPrefix(name, "zenit_") {
				t.Errorf("tool[%d] %q: expected zenit_ prefix", i, name)
			}
			if seen[name] {
				t.Errorf("duplicate tool name %q", name)
			}
			seen[name] = true

			if strings.TrimSpace(def.Info.Category) == "" {
				t.Errorf("tool %q: empty category", name)
			}
			if strings.TrimSpace(def.Info.Description) == "" {
				t.Errorf("tool %q: empty description", name)
			}

			validateJSONSchemaObject(t, name+".inputSchema", def.InputSchema, true, true)

			raw, err := json.Marshal(def.InputSchema)
			if err != nil {
				t.Errorf("tool %q: InputSchema failed json.Marshal: %v", name, err)
				continue
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Errorf("tool %q: InputSchema failed json.Unmarshal round-trip: %v", name, err)
			}
		}

		srv, _, _ := newExtraTestServer(t)
		resp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":10,"method":"tools/list"}`))
		if resp == nil || resp.Error != nil {
			t.Fatalf("tools/list failed: %+v", resp)
		}
		listRes, ok := resp.Result.(toolsListResult)
		if !ok {
			t.Fatalf("expected toolsListResult, got %T", resp.Result)
		}
		if len(listRes.Tools) != wantCount {
			t.Fatalf("expected %d tools in tools/list result, got %d", wantCount, len(listRes.Tools))
		}
		listSeen := make(map[string]bool, len(listRes.Tools))
		for i, tool := range listRes.Tools {
			if tool.Name != toolCatalog[i].Info.Name {
				t.Errorf("tools/list[%d]: name mismatch got %q want %q", i, tool.Name, toolCatalog[i].Info.Name)
			}
			if tool.Description != toolCatalog[i].Info.Description {
				t.Errorf("tools/list[%d] (%s): description mismatch", i, tool.Name)
			}
			if tool.InputSchema == nil {
				t.Errorf("tools/list[%d] (%s): nil inputSchema", i, tool.Name)
			}
			if listSeen[tool.Name] {
				t.Errorf("tools/list: duplicate tool %q", tool.Name)
			}
			listSeen[tool.Name] = true
		}

		// Calling an unregistered tool returns callToolResult with isError=true rather than a protocol error.
		callResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"zenit_nonexistent_tool","arguments":{}}}`))
		if callResp == nil || callResp.Error != nil {
			t.Fatalf("expected tool-level error result for unknown tool, got %+v", callResp)
		}
		callRes, ok := callResp.Result.(callToolResult)
		if !ok || !callRes.IsError || len(callRes.Content) == 0 || !strings.Contains(callRes.Content[0].Text, "Unbekanntes Tool") {
			t.Fatalf("unexpected result for unknown tool: %+v", callResp.Result)
		}
	})

	t.Run("PromptsListingRenderingAndErrorPaths", func(t *testing.T) {
		srv, dataDir, _ := newExtraTestServer(t)
		dxStore := config.NewDXStore(dataDir)

		titleOnly, err := dxStore.UpsertTemplate(config.SavedTemplate{
			Kind:   config.TemplateKindPrompt,
			Title:  "Title Only Template",
			Prompt: "Check {{target}}, {{target}}, {{bad key}}, {{}}, and {{context}} plus {{unclosed",
		})
		if err != nil {
			t.Fatalf("UpsertTemplate titleOnly: %v", err)
		}
		if _, err := dxStore.UpsertTemplate(config.SavedTemplate{
			Kind:        config.TemplateKindPrompt,
			Description: "Description Only Template",
			Prompt:      "Inspect service {{service}}",
		}); err == nil {
			t.Fatalf("expected UpsertTemplate to reject empty title")
		}
		titledWithDesc, err := dxStore.UpsertTemplate(config.SavedTemplate{
			Kind:        config.TemplateKindPrompt,
			Title:       "Service Inspect",
			Description: "Description Template",
			Prompt:      "Inspect service {{service}}",
		})
		if err != nil {
			t.Fatalf("UpsertTemplate titledWithDesc: %v", err)
		}

		// Verify pure helpers directly for edge cases.
		if got := formatPromptDescription(config.SavedTemplate{Title: "T", Description: "D"}); got != "T — D" {
			t.Errorf("formatPromptDescription(T,D) = %q, want %q", got, "T — D")
		}
		if got := formatPromptDescription(config.SavedTemplate{Title: "T"}); got != "T" {
			t.Errorf("formatPromptDescription(T) = %q, want %q", got, "T")
		}
		if got := formatPromptDescription(config.SavedTemplate{Description: "D"}); got != "D" {
			t.Errorf("formatPromptDescription(D) = %q, want %q", got, "D")
		}

		extracted := extractPromptArguments(titleOnly.Prompt)
		if len(extracted) != 2 || extracted[0].Name != "target" || extracted[1].Name != "context" {
			t.Fatalf("unexpected extracted prompt arguments: %+v", extracted)
		}

		rendered := renderPromptText("Deploy {{env}}", map[string]string{
			"env":     "prod",
			"blank":   "   ",
			"zeta":    "last",
			"alpha":   "first",
			"context": "extra notes",
		})
		wantRendered := "Deploy prod\n\nalpha: first\nzeta: last\n\nZusätzlicher Kontext:\nextra notes"
		if rendered != wantRendered {
			t.Fatalf("renderPromptText =\n%q\nwant:\n%q", rendered, wantRendered)
		}
		if got := renderPromptText("Static prompt", nil); got != "Static prompt" {
			t.Fatalf("renderPromptText(nil) = %q", got)
		}

		// prompts/list contains unique prompts with non-empty names and includes our custom entries.
		listResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`))
		if listResp == nil || listResp.Error != nil {
			t.Fatalf("prompts/list failed: %+v", listResp)
		}
		listRes, ok := listResp.Result.(promptsListResult)
		if !ok {
			t.Fatalf("expected promptsListResult, got %T", listResp.Result)
		}
		seen := make(map[string]mcpPrompt, len(listRes.Prompts))
		for _, p := range listRes.Prompts {
			if strings.TrimSpace(p.Name) == "" {
				t.Errorf("prompt with empty name: %+v", p)
			}
			if _, dup := seen[p.Name]; dup {
				t.Errorf("duplicate prompt %q in prompts/list", p.Name)
			}
			seen[p.Name] = p
		}
		if p, ok := seen[titleOnly.ID]; !ok || p.Description != "Title Only Template" {
			t.Errorf("title-only prompt missing or wrong description: found=%v prompt=%+v", ok, p)
		}
		if p, ok := seen[titledWithDesc.ID]; !ok || p.Description != "Service Inspect — Description Template" {
			t.Errorf("titled prompt missing or wrong description: found=%v prompt=%+v", ok, p)
		}

		// Case-insensitive match in prompts/get succeeds.
		reqRaw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "prompts/get",
			"params": map[string]any{
				"name":      strings.ToUpper(titledWithDesc.ID),
				"arguments": map[string]string{"service": "billing-api"},
			},
		})
		getResp := srv.handleRawMessage(context.Background(), reqRaw)
		if getResp == nil || getResp.Error != nil {
			t.Fatalf("case-insensitive prompts/get failed: %+v", getResp)
		}
		getRes, ok := getResp.Result.(getPromptResult)
		if !ok || len(getRes.Messages) != 1 || getRes.Messages[0].Content.Text != "Inspect service billing-api" {
			t.Fatalf("unexpected prompts/get result: %+v", getResp.Result)
		}

		// Unknown prompt returns -32602.
		missingResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"no-such-prompt"}}`))
		if missingResp == nil || missingResp.Error == nil || missingResp.Error.Code != errCodeInvalidParams {
			t.Fatalf("expected invalid params for missing prompt, got %+v", missingResp)
		}

		// Notifications return nil.
		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"prompts/list"}`)); n != nil {
			t.Fatalf("expected nil for prompts/list notification, got %+v", n)
		}
		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"prompts/get","params":{"name":"x"}}`)); n != nil {
			t.Fatalf("expected nil for prompts/get notification, got %+v", n)
		}
	})

	t.Run("ResourcesListingFallbacksAndErrorPaths", func(t *testing.T) {
		srv, _, wsDir := newExtraTestServer(t)

		listResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`))
		if listResp == nil || listResp.Error != nil {
			t.Fatalf("resources/list failed: %+v", listResp)
		}
		listRes, ok := listResp.Result.(resourcesListResult)
		if !ok || len(listRes.Resources) != 5 {
			t.Fatalf("expected 5 resources, got %+v", listResp.Result)
		}
		seenURIs := make(map[string]bool, len(listRes.Resources))
		for _, r := range listRes.Resources {
			if !strings.HasPrefix(r.URI, "zenit://workspace/") {
				t.Errorf("unexpected resource URI scheme: %q", r.URI)
			}
			if seenURIs[r.URI] {
				t.Errorf("duplicate resource URI %q", r.URI)
			}
			seenURIs[r.URI] = true
			if strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Description) == "" || r.MimeType != "text/markdown" {
				t.Errorf("invalid resource metadata: %+v", r)
			}
		}

		readText := func(uri string) string {
			t.Helper()
			rawReq, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"method":  "resources/read",
				"params":  map[string]string{"uri": uri},
			})
			resp := srv.handleRawMessage(context.Background(), rawReq)
			if resp == nil || resp.Error != nil {
				t.Fatalf("resources/read(%q) failed: %+v", uri, resp)
			}
			res, ok := resp.Result.(readResourceResult)
			if !ok || len(res.Contents) != 1 {
				t.Fatalf("unexpected resources/read(%q) result: %+v", uri, resp.Result)
			}
			return res.Contents[0].Text
		}

		// Empty workspace returns clean placeholder markdown for file-backed resources.
		for uri, wantSubstr := range map[string]string{
			resourceURIAgentsMD:  "No AGENTS.md found",
			resourceURIHandoff:   "No session handoff found",
			resourceURIMemory:    "No workspace memory entries found",
			resourceURIContracts: "No CONTRACTS.md found",
		} {
			if got := readText(uri); !strings.Contains(got, wantSubstr) {
				t.Errorf("empty workspace %s: got %q, want substring %q", uri, got, wantSubstr)
			}
		}
		if got := readText(resourceURIAgentBrief); strings.TrimSpace(got) == "" {
			t.Errorf("empty workspace agent-brief returned empty text")
		}

		// Whitespace-only file and directory with candidate name are skipped by readSafeWorkspaceFile.
		if err := os.WriteFile(filepath.Join(wsDir, "AGENTS.md"), []byte("   \n\t  "), 0o644); err != nil {
			t.Fatalf("write whitespace AGENTS.md: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(wsDir, "CONTRACTS.md"), 0o755); err != nil {
			t.Fatalf("mkdir CONTRACTS.md: %v", err)
		}
		if got := readText(resourceURIAgentsMD); !strings.Contains(got, "No AGENTS.md found") {
			t.Errorf("expected whitespace AGENTS.md to be skipped, got %q", got)
		}
		if got := readText(resourceURIContracts); !strings.Contains(got, "No CONTRACTS.md found") {
			t.Errorf("expected directory CONTRACTS.md to be skipped, got %q", got)
		}

		// Empty workspacePath short-circuits safely.
		emptyWSServer := &Server{workspacePath: ""}
		if text, ok := emptyWSServer.readSafeWorkspaceFile("AGENTS.md"); ok || text != "" {
			t.Errorf("expected empty workspacePath to return (\"\", false), got (%q, %v)", text, ok)
		}

		// Handoff and memory store fallbacks when workspace files are absent.
		if _, err := srv.handoffStore.Create(handoff.CreateInput{
			WorkspaceID:   srv.workspaceID,
			WorkspaceName: "ExtraWS",
			Title:         "Extra Handoff",
			Trigger:       handoff.TriggerManual,
			Summary:       "Resume extra work.",
		}); err != nil {
			t.Fatalf("handoffStore.Create: %v", err)
		}
		if _, err := srv.memStore.Create(srv.workspaceID, memory.Entry{
			Type:    memory.TypeConvention,
			Title:   "Extra Convention",
			Content: "Use table-driven tests.",
		}); err != nil {
			t.Fatalf("memStore.Create: %v", err)
		}
		if got := readText(resourceURIHandoff); !strings.Contains(got, "Resume extra work.") {
			t.Errorf("expected handoff store fallback, got %q", got)
		}
		if got := readText(resourceURIMemory); !strings.Contains(got, "Use table-driven tests.") {
			t.Errorf("expected memory store fallback, got %q", got)
		}

		// Unknown URI returns resource-not-found (-32002).
		unknownResp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"zenit://workspace/missing"}}`))
		if unknownResp == nil || unknownResp.Error == nil || unknownResp.Error.Code != errCodeResourceNotFound {
			t.Fatalf("expected errCodeResourceNotFound, got %+v", unknownResp)
		}

		// Notifications return nil.
		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"resources/list"}`)); n != nil {
			t.Fatalf("expected nil for resources/list notification, got %+v", n)
		}
		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"resources/read","params":{"uri":"zenit://workspace/agents-md"}}`)); n != nil {
			t.Fatalf("expected nil for resources/read notification, got %+v", n)
		}
	})
}

func TestProtocolExtra(t *testing.T) {
	srv, _, _ := newExtraTestServer(t)

	t.Run("MalformedJSONAndInvalidRequests", func(t *testing.T) {
		malformed := []string{"", "{", "not-json", `{"jsonrpc":"2.0","id":1} trailing`, `[]`}
		for i, raw := range malformed {
			resp := srv.handleRawMessage(context.Background(), []byte(raw))
			if resp == nil || resp.Error == nil {
				t.Fatalf("case %d (%q): expected parse error, got %+v", i, raw, resp)
			}
			if resp.Error.Code != errCodeParseError {
				t.Errorf("case %d (%q): got error code %d, want %d", i, raw, resp.Error.Code, errCodeParseError)
			}
			if string(resp.ID) != "null" {
				t.Errorf("case %d (%q): got id %s, want null", i, raw, string(resp.ID))
			}
		}

		// Missing or whitespace-only method with id returns -32600; without id returns nil.
		for _, tc := range []struct {
			name    string
			payload string
			wantNil bool
			wantID  string
		}{
			{"empty method with numeric id", `{"jsonrpc":"2.0","id":7,"method":""}`, false, "7"},
			{"whitespace method with string id", `{"jsonrpc":"2.0","id":"abc","method":"   "}`, false, `"abc"`},
			{"missing method with zero id", `{"jsonrpc":"2.0","id":0}`, false, "0"},
			{"missing method notification", `{"jsonrpc":"2.0"}`, true, ""},
			{"empty method with null id", `{"jsonrpc":"2.0","id":null,"method":""}`, true, ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp := srv.handleRawMessage(context.Background(), []byte(tc.payload))
				if tc.wantNil {
					if resp != nil {
						t.Fatalf("expected nil response, got %+v", resp)
					}
					return
				}
				if resp == nil || resp.Error == nil || resp.Error.Code != errCodeInvalidRequest {
					t.Fatalf("expected errCodeInvalidRequest (%d), got %+v", errCodeInvalidRequest, resp)
				}
				if string(resp.ID) != tc.wantID {
					t.Errorf("got id %s, want %s", string(resp.ID), tc.wantID)
				}
			})
		}
	})

	t.Run("UnknownMethod", func(t *testing.T) {
		resp := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":"u-1","method":"zenit/unknown"}`))
		if resp == nil || resp.Error == nil {
			t.Fatalf("expected method not found error, got %+v", resp)
		}
		if resp.Error.Code != errCodeMethodNotFound {
			t.Errorf("got code %d, want %d", resp.Error.Code, errCodeMethodNotFound)
		}
		if !strings.Contains(resp.Error.Message, "zenit/unknown") {
			t.Errorf("expected method name in error message, got %q", resp.Error.Message)
		}
		if string(resp.ID) != `"u-1"` {
			t.Errorf("got id %s, want \"u-1\"", string(resp.ID))
		}

		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"zenit/unknown"}`)); n != nil {
			t.Fatalf("expected nil for unknown notification, got %+v", n)
		}
	})

	t.Run("InvalidParams", func(t *testing.T) {
		methods := []struct {
			method      string
			badPayloads []string
		}{
			{
				method: "tools/call",
				badPayloads: []string{
					`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":   }`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{bad}}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[]}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":"str"}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{}}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":""}}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"   "}}`,
					`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":123}}`,
				},
			},
			{
				method: "resources/read",
				badPayloads: []string{
					`{"jsonrpc":"2.0","id":1,"method":"resources/read"}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{bad}}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":[]}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{}}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":""}}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"   "}}`,
					`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":true}}`,
				},
			},
			{
				method: "prompts/get",
				badPayloads: []string{
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get"}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{bad}}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":123}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{}}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":""}}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"   "}}`,
					`{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"ok","arguments":"not-a-map"}}`,
				},
			},
		}

		for _, group := range methods {
			for i, raw := range group.badPayloads {
				resp := srv.handleRawMessage(context.Background(), []byte(raw))
				if resp == nil || resp.Error == nil {
					t.Errorf("%s[%d] (%s): expected error, got %+v", group.method, i, raw, resp)
					continue
				}
				// Syntactically invalid JSON inside params triggers parse error; valid JSON with bad params triggers -32602.
				wantCode := errCodeInvalidParams
				if strings.Contains(raw, "{bad}") || strings.Contains(raw, ":   }") {
					wantCode = errCodeParseError
				}
				if resp.Error.Code != wantCode {
					t.Errorf("%s[%d] (%s): got code %d, want %d (msg=%q)", group.method, i, raw, resp.Error.Code, wantCode, resp.Error.Message)
				}
			}
		}

		// Valid outer JSON with non-object JSON params triggers -32602 via json.Unmarshal(req.Params, &params).
		for _, method := range []string{"tools/call", "resources/read", "prompts/get"} {
			raw := fmt.Sprintf(`{"jsonrpc":"2.0","id":9,"method":%q,"params":"wrong"}`, method)
			resp := srv.handleRawMessage(context.Background(), []byte(raw))
			if resp == nil || resp.Error == nil || resp.Error.Code != errCodeInvalidParams {
				t.Errorf("%s string params: got %+v, want code %d", method, resp, errCodeInvalidParams)
			}
		}

		// tools/call as notification returns nil without executing.
		if n := srv.handleRawMessage(context.Background(), []byte(`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"zenit_env_status"}}`)); n != nil {
			t.Fatalf("expected nil for tools/call notification, got %+v", n)
		}
	})

	t.Run("NotificationsServeStdioRecoveryAndHelpers", func(t *testing.T) {
		for _, method := range []string{"initialize", "notifications/initialized", "initialized", "notifications/cancelled", "ping", "tools/list"} {
			if n := srv.handleRawMessage(context.Background(), []byte(fmt.Sprintf(`{"jsonrpc":"2.0","method":%q}`, method))); n != nil {
				t.Errorf("notification %q returned %+v, want nil", method, n)
			}
			resp := srv.handleRawMessage(context.Background(), []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":5,"method":%q}`, method)))
			if resp == nil || resp.Error != nil {
				t.Errorf("request %q failed: %+v", method, resp)
			}
		}

		if err := srv.ServeStdio(context.Background(), nil, &bytes.Buffer{}); err == nil {
			t.Errorf("expected error for nil reader")
		}
		if err := srv.ServeStdio(context.Background(), &bytes.Buffer{}, nil); err == nil {
			t.Errorf("expected error for nil writer")
		}

		// ServeStdio skips blank lines, emits -32700 on malformed JSON, handles cancel notifications gracefully,
		// emits -32601 on unknown method, and still responds to subsequent valid ping.
		input := strings.Join([]string{
			"",
			"   ",
			"{not-valid-json",
			`{"jsonrpc":"2.0","method":"notifications/cancelled"}`,
			`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":null}}`,
			`{"jsonrpc":"2.0","method":"notifications/cancelled","params":"bad"}`,
			`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"missing-id"}}`,
			`{"jsonrpc":"2.0","id":2,"method":"does/not/exist"}`,
			`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
			`{"jsonrpc":"2.0","method":"tools/call","params":{"name":"zenit_env_status"}}`,
		}, "\n") + "\n"

		var out bytes.Buffer
		if err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
			t.Fatalf("ServeStdio: %v", err)
		}

		var got []rpcResponse
		sc := bufio.NewScanner(&out)
		for sc.Scan() {
			var r rpcResponse
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				t.Fatalf("unmarshal response %q: %v", sc.Text(), err)
			}
			got = append(got, r)
		}
		if len(got) != 3 {
			t.Fatalf("expected 3 responses, got %d: %s", len(got), out.String())
		}
		if got[0].Error == nil || got[0].Error.Code != errCodeParseError {
			t.Errorf("response[0]: expected parse error, got %+v", got[0])
		}
		if got[1].Error == nil || got[1].Error.Code != errCodeMethodNotFound || string(got[1].ID) != "2" {
			t.Errorf("response[1]: expected method not found for id=2, got %+v", got[1])
		}
		if got[2].Error != nil || string(got[2].ID) != "3" {
			t.Errorf("response[2]: expected successful ping for id=3, got %+v", got[2])
		}

		// canonicalRPCIDKey and isConcurrentMCPMethod edge cases.
		if k := canonicalRPCIDKey(nil); k != "" {
			t.Errorf("canonicalRPCIDKey(nil) = %q, want empty", k)
		}
		if k := canonicalRPCIDKey(json.RawMessage("  null ")); k != "" {
			t.Errorf("canonicalRPCIDKey(null) = %q, want empty", k)
		}
		if k := canonicalRPCIDKey(json.RawMessage(`  "id-1"  `)); k != `"id-1"` {
			t.Errorf("canonicalRPCIDKey(string) = %q", k)
		}
		if k := canonicalRPCIDKey(json.RawMessage(`{ "a" : 1 }`)); k != `{"a":1}` {
			t.Errorf("canonicalRPCIDKey(object) = %q", k)
		}
		if k := canonicalRPCIDKey(json.RawMessage(`{invalid`)); k != `{invalid` {
			t.Errorf("canonicalRPCIDKey(invalid) = %q", k)
		}

		for _, m := range []string{"tools/call", "resources/list", "resources/read", "prompts/list", "prompts/get"} {
			if !isConcurrentMCPMethod(m) {
				t.Errorf("expected %q to be concurrent", m)
			}
		}
		for _, m := range []string{"initialize", "ping", "tools/list", "unknown"} {
			if isConcurrentMCPMethod(m) {
				t.Errorf("expected %q not to be concurrent", m)
			}
		}
	})
}
