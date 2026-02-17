package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

// ── JSON-RPC types ──

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ── MCP types ──

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type capabilities struct {
	Tools *toolsCap `json:"tools,omitempty"`
}

type toolsCap struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type initializeResult struct {
	ProtocolVersion string       `json:"protocolVersion"`
	Capabilities    capabilities `json:"capabilities"`
	ServerInfo      serverInfo   `json:"serverInfo"`
}

type tool struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	InputSchema toolSchema `json:"inputSchema"`
}

type toolSchema struct {
	Type       string              `json:"type"`
	Properties map[string]property `json:"properties"`
	Required   []string            `json:"required,omitempty"`
}

type property struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum,omitempty"`
}

type toolsListResult struct {
	Tools []tool `json:"tools"`
}

type callToolParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type imageContent struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type callToolResult struct {
	Content []any `json:"content"`
	IsError bool  `json:"isError,omitempty"`
}

// ── Server ──

type mcpServer struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

func main() {
	apiKey := os.Getenv("APIAI_API_KEY")
	if apiKey == "" {
		fmt.Fprintf(os.Stderr, "APIAI_API_KEY environment variable is required\n")
		os.Exit(1)
	}

	baseURL := os.Getenv("APIAI_BASE_URL")
	if baseURL == "" {
		baseURL = "https://apiai.me"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	s := &mcpServer{
		apiKey:  apiKey,
		baseURL: baseURL,
		http:    &http.Client{Timeout: 120 * time.Second},
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 10*1024*1024), 10*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}

		var req jsonRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			s.writeError(nil, -32700, "Parse error")
			continue
		}

		s.handleRequest(req)
	}
}

func (s *mcpServer) handleRequest(req jsonRPCRequest) {
	switch req.Method {
	case "initialize":
		s.respond(req.ID, initializeResult{
			ProtocolVersion: "2024-11-05",
			Capabilities: capabilities{
				Tools: &toolsCap{},
			},
			ServerInfo: serverInfo{
				Name:    "apiai",
				Version: "1.0.0",
			},
		})

	case "notifications/initialized":
		// No response needed for notifications

	case "tools/list":
		s.respond(req.ID, toolsListResult{Tools: s.toolDefinitions()})

	case "tools/call":
		var params callToolParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.writeError(req.ID, -32602, "Invalid params")
			return
		}
		result := s.callTool(params)
		s.respond(req.ID, result)

	default:
		s.writeError(req.ID, -32601, "Method not found: "+req.Method)
	}
}

// ── Tool definitions ──

func (s *mcpServer) toolDefinitions() []tool {
	return []tool{
		{
			Name:        "list_workflows",
			Description: "List all available workflows and pipelines you have access to. Returns names, slugs, endpoints, parameters, pricing, and whether prompt is supported.",
			InputSchema: toolSchema{
				Type:       "object",
				Properties: map[string]property{},
			},
		},
		{
			Name:        "list_flows",
			Description: "List your custom flows (multi-step pipelines). Each flow chains multiple workflows together.",
			InputSchema: toolSchema{
				Type:       "object",
				Properties: map[string]property{},
			},
		},
		{
			Name:        "generate_image",
			Description: "Generate an image from a text prompt using a workflow that supports prompts. Returns the image as base64.",
			InputSchema: toolSchema{
				Type: "object",
				Properties: map[string]property{
					"workflow": {Type: "string", Description: "Workflow slug (e.g. 'create-image'). Use list_workflows to see available options."},
					"prompt":   {Type: "string", Description: "Text prompt describing the image to generate."},
				},
				Required: []string{"workflow", "prompt"},
			},
		},
		{
			Name:        "edit_image",
			Description: "Edit an existing image using a workflow. Send an image (as base64 or file path) with an optional prompt. Returns the processed image as base64.",
			InputSchema: toolSchema{
				Type: "object",
				Properties: map[string]property{
					"workflow":   {Type: "string", Description: "Workflow slug (e.g. 'remove-background'). Use list_workflows to see available options."},
					"image_data": {Type: "string", Description: "Base64-encoded image data."},
					"image_path": {Type: "string", Description: "Local file path to an image. Used if image_data is not provided."},
					"prompt":     {Type: "string", Description: "Optional prompt for workflows that support it."},
				},
				Required: []string{"workflow"},
			},
		},
		{
			Name:        "run_flow",
			Description: "Execute a custom flow (multi-step pipeline). Can generate from prompt or process an existing image through multiple steps.",
			InputSchema: toolSchema{
				Type: "object",
				Properties: map[string]property{
					"flow":       {Type: "string", Description: "Flow slug (e.g. 'create-and-remove-bg'). Use list_flows to see available options."},
					"prompt":     {Type: "string", Description: "Text prompt (for flows that support it)."},
					"image_data": {Type: "string", Description: "Base64-encoded input image (optional for prompt-supporting flows)."},
					"image_path": {Type: "string", Description: "Local file path to an image. Used if image_data is not provided."},
				},
				Required: []string{"flow"},
			},
		},
		{
			Name:        "check_balance",
			Description: "Check your current account balance.",
			InputSchema: toolSchema{
				Type:       "object",
				Properties: map[string]property{},
			},
		},
		{
			Name:        "get_account",
			Description: "Get your account details including email, company, API key, and balance.",
			InputSchema: toolSchema{
				Type:       "object",
				Properties: map[string]property{},
			},
		},
	}
}

// ── Tool dispatch ──

func (s *mcpServer) callTool(params callToolParams) callToolResult {
	switch params.Name {
	case "list_workflows":
		return s.toolListWorkflows()
	case "list_flows":
		return s.toolListFlows()
	case "generate_image":
		return s.toolGenerateImage(params.Arguments)
	case "edit_image":
		return s.toolEditImage(params.Arguments)
	case "run_flow":
		return s.toolRunFlow(params.Arguments)
	case "check_balance":
		return s.toolCheckBalance()
	case "get_account":
		return s.toolGetAccount()
	default:
		return errorResult("Unknown tool: " + params.Name)
	}
}

// ── Tool implementations ──

func (s *mcpServer) toolListWorkflows() callToolResult {
	body, err := s.apiGet("/api/workflows")
	if err != nil {
		return errorResult("Failed to list workflows: " + err.Error())
	}

	var workflows []map[string]any
	if err := json.Unmarshal(body, &workflows); err != nil {
		return errorResult("Failed to parse workflows: " + err.Error())
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Found %d workflows:\n\n", len(workflows)))
	for _, w := range workflows {
		slug, _ := w["slug"].(string)
		name, _ := w["name"].(string)
		desc, _ := w["description"].(string)
		endpoint, _ := w["endpoint"].(string)
		wtype, _ := w["type"].(string)
		price, _ := w["price_per_request"].(float64)
		supportsPrompt, _ := w["supports_prompt"].(bool)

		sb.WriteString(fmt.Sprintf("- %s (slug: %s)\n", name, slug))
		if desc != "" {
			sb.WriteString(fmt.Sprintf("  %s\n", desc))
		}
		sb.WriteString(fmt.Sprintf("  Endpoint: %s | Type: %s\n", endpoint, wtype))
		if price > 0 {
			sb.WriteString(fmt.Sprintf("  Price: $%.4f per request\n", price))
		} else {
			sb.WriteString("  Price: Free\n")
		}
		if supportsPrompt {
			sb.WriteString("  Supports prompt: yes\n")
		}

		if params, ok := w["params"].([]any); ok && len(params) > 0 {
			sb.WriteString("  Parameters:\n")
			for _, p := range params {
				pm, _ := p.(map[string]any)
				pName, _ := pm["name"].(string)
				pDesc, _ := pm["description"].(string)
				pDefault, _ := pm["default_value"].(string)
				pRequired, _ := pm["required"].(bool)
				reqLabel := "optional"
				if pRequired {
					reqLabel = "required"
				}
				sb.WriteString(fmt.Sprintf("    - %s (%s): %s", pName, reqLabel, pDesc))
				if pDefault != "" {
					sb.WriteString(fmt.Sprintf(" [default: %s]", pDefault))
				}
				sb.WriteString("\n")
			}
		}
		sb.WriteString("\n")
	}

	return textResult(sb.String())
}

func (s *mcpServer) toolListFlows() callToolResult {
	body, err := s.apiGet("/api/flows")
	if err != nil {
		return errorResult("Failed to list flows: " + err.Error())
	}

	var flows []map[string]any
	if err := json.Unmarshal(body, &flows); err != nil {
		return errorResult("Failed to parse flows: " + err.Error())
	}

	if len(flows) == 0 {
		return textResult("No custom flows found. Create one from the dashboard.")
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Found %d flows:\n\n", len(flows)))
	for _, f := range flows {
		name, _ := f["name"].(string)
		slug, _ := f["slug"].(string)
		supportsPrompt, _ := f["supports_prompt"].(bool)
		price, _ := f["price_per_request"].(float64)

		sb.WriteString(fmt.Sprintf("- %s (slug: %s)\n", name, slug))
		sb.WriteString(fmt.Sprintf("  Endpoint: /api/flow/%s\n", slug))
		if price > 0 {
			sb.WriteString(fmt.Sprintf("  Price: $%.4f per request\n", price))
		} else {
			sb.WriteString("  Price: Free\n")
		}
		if supportsPrompt {
			sb.WriteString("  Supports prompt: yes\n")
		}

		if steps, ok := f["steps"].([]any); ok && len(steps) > 0 {
			var stepNames []string
			for _, step := range steps {
				sm, _ := step.(map[string]any)
				sName, _ := sm["workflow_name"].(string)
				stepNames = append(stepNames, sName)
			}
			sb.WriteString(fmt.Sprintf("  Pipeline: %s\n", strings.Join(stepNames, " -> ")))
		}

		if params, ok := f["params"].([]any); ok && len(params) > 0 {
			sb.WriteString("  Parameters:\n")
			for _, p := range params {
				pm, _ := p.(map[string]any)
				pName, _ := pm["name"].(string)
				pDesc, _ := pm["description"].(string)
				sb.WriteString(fmt.Sprintf("    - %s: %s\n", pName, pDesc))
			}
		}
		sb.WriteString("\n")
	}

	return textResult(sb.String())
}

func (s *mcpServer) toolGenerateImage(args map[string]any) callToolResult {
	workflow, _ := args["workflow"].(string)
	prompt, _ := args["prompt"].(string)
	if workflow == "" || prompt == "" {
		return errorResult("Both 'workflow' and 'prompt' are required.")
	}

	body, contentType, err := buildMultipartForm(nil, "", prompt, nil)
	if err != nil {
		return errorResult("Failed to build request: " + err.Error())
	}

	respBody, err := s.apiPostMultipart("/api/process/"+workflow, body, contentType)
	if err != nil {
		return errorResult("Failed to generate image: " + err.Error())
	}

	return imageResult(respBody, http.DetectContentType(respBody))
}

func (s *mcpServer) toolEditImage(args map[string]any) callToolResult {
	workflow, _ := args["workflow"].(string)
	if workflow == "" {
		return errorResult("'workflow' is required.")
	}

	imageBytes, err := resolveImage(args)
	if err != nil {
		return errorResult(err.Error())
	}
	if imageBytes == nil {
		return errorResult("Either 'image_data' (base64) or 'image_path' is required.")
	}

	prompt, _ := args["prompt"].(string)

	extraParams := map[string]string{}
	for k, v := range args {
		if k == "workflow" || k == "image_data" || k == "image_path" || k == "prompt" {
			continue
		}
		if sv, ok := v.(string); ok {
			extraParams[k] = sv
		}
	}

	body, contentType, err := buildMultipartForm(imageBytes, "image.png", prompt, extraParams)
	if err != nil {
		return errorResult("Failed to build request: " + err.Error())
	}

	respBody, err := s.apiPostMultipart("/api/process/"+workflow, body, contentType)
	if err != nil {
		return errorResult("Failed to edit image: " + err.Error())
	}

	return imageResult(respBody, http.DetectContentType(respBody))
}

func (s *mcpServer) toolRunFlow(args map[string]any) callToolResult {
	flow, _ := args["flow"].(string)
	if flow == "" {
		return errorResult("'flow' is required.")
	}

	prompt, _ := args["prompt"].(string)
	imageBytes, _ := resolveImage(args)

	if imageBytes == nil && prompt == "" {
		return errorResult("Either 'prompt' or an image ('image_data'/'image_path') is required.")
	}

	filename := ""
	if imageBytes != nil {
		filename = "image.png"
	}

	body, contentType, err := buildMultipartForm(imageBytes, filename, prompt, nil)
	if err != nil {
		return errorResult("Failed to build request: " + err.Error())
	}

	respBody, err := s.apiPostMultipart("/api/flow/"+flow, body, contentType)
	if err != nil {
		return errorResult("Failed to run flow: " + err.Error())
	}

	return imageResult(respBody, http.DetectContentType(respBody))
}

func (s *mcpServer) toolCheckBalance() callToolResult {
	body, err := s.apiGet("/api/account/balance")
	if err != nil {
		return errorResult("Failed to check balance: " + err.Error())
	}

	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return errorResult("Failed to parse balance: " + err.Error())
	}

	balance, _ := result["balance"].(float64)
	return textResult(fmt.Sprintf("Current balance: $%.2f", balance))
}

func (s *mcpServer) toolGetAccount() callToolResult {
	body, err := s.apiGet("/api/account")
	if err != nil {
		return errorResult("Failed to get account: " + err.Error())
	}

	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return errorResult("Failed to parse account: " + err.Error())
	}

	email, _ := result["email"].(string)
	company, _ := result["company"].(string)
	balance, _ := result["balance"].(float64)
	apiKey, _ := result["api_key"].(string)

	masked := apiKey
	if len(apiKey) > 8 {
		masked = apiKey[:8] + "********"
	}

	return textResult(fmt.Sprintf(
		"Account Details:\n  Email: %s\n  Company: %s\n  Balance: $%.2f\n  API Key: %s",
		email, company, balance, masked,
	))
}

// ── HTTP helpers ──

func (s *mcpServer) apiGet(path string) ([]byte, error) {
	req, err := http.NewRequest("GET", s.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", s.apiKey)

	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, truncBody(string(body), 300))
	}
	return body, nil
}

func (s *mcpServer) apiPostMultipart(path string, body *bytes.Buffer, contentType string) ([]byte, error) {
	req, err := http.NewRequest("POST", s.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", s.apiKey)
	req.Header.Set("Content-Type", contentType)

	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]any
		if json.Unmarshal(respBody, &errResp) == nil {
			if msg, ok := errResp["error"].(string); ok {
				return nil, fmt.Errorf("%s", msg)
			}
		}
		return nil, fmt.Errorf("API error (status %d): %s", resp.StatusCode, truncBody(string(respBody), 300))
	}

	return respBody, nil
}

// ── Multipart form builder ──

func buildMultipartForm(imageBytes []byte, filename, prompt string, extraParams map[string]string) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	if imageBytes != nil && filename != "" {
		part, err := w.CreateFormFile("image", filename)
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(imageBytes); err != nil {
			return nil, "", err
		}
	}

	if prompt != "" {
		if err := w.WriteField("prompt", prompt); err != nil {
			return nil, "", err
		}
	}

	for k, v := range extraParams {
		if err := w.WriteField(k, v); err != nil {
			return nil, "", err
		}
	}

	if err := w.Close(); err != nil {
		return nil, "", err
	}

	return &buf, w.FormDataContentType(), nil
}

// ── Image resolution ──

func resolveImage(args map[string]any) ([]byte, error) {
	if data, ok := args["image_data"].(string); ok && data != "" {
		decoded, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 in 'image_data': %w", err)
		}
		return decoded, nil
	}

	if path, ok := args["image_path"].(string); ok && path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("could not read image file '%s': %w", path, err)
		}
		return data, nil
	}

	return nil, nil
}

// ── Response helpers ──

func (s *mcpServer) respond(id json.RawMessage, result any) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}
	data, _ := json.Marshal(resp)
	fmt.Fprintf(os.Stdout, "%s\n", data)
}

func (s *mcpServer) writeError(id json.RawMessage, code int, message string) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &jsonRPCError{Code: code, Message: message},
	}
	data, _ := json.Marshal(resp)
	fmt.Fprintf(os.Stdout, "%s\n", data)
}

func textResult(text string) callToolResult {
	return callToolResult{
		Content: []any{textContent{Type: "text", Text: text}},
	}
}

func imageResult(data []byte, mimeType string) callToolResult {
	encoded := base64.StdEncoding.EncodeToString(data)
	return callToolResult{
		Content: []any{
			imageContent{Type: "image", Data: encoded, MimeType: mimeType},
			textContent{Type: "text", Text: fmt.Sprintf("Image generated (%d bytes, %s)", len(data), mimeType)},
		},
	}
}

func errorResult(msg string) callToolResult {
	return callToolResult{
		Content: []any{textContent{Type: "text", Text: msg}},
		IsError: true,
	}
}

func truncBody(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
