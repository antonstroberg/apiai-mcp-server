# apiai-mcp-server

MCP (Model Context Protocol) server for [apiai.me](https://apiai.me) — use AI image processing tools directly from your editor.

## Install

### macOS (Apple Silicon)
```bash
sudo curl -L https://github.com/antonstroberg/apiai-mcp-server/releases/latest/download/apiai-mcp-server-darwin-arm64 -o /usr/local/bin/apiai-mcp-server && sudo chmod +x /usr/local/bin/apiai-mcp-server
```

### macOS (Intel)
```bash
sudo curl -L https://github.com/antonstroberg/apiai-mcp-server/releases/latest/download/apiai-mcp-server-darwin-amd64 -o /usr/local/bin/apiai-mcp-server && sudo chmod +x /usr/local/bin/apiai-mcp-server
```

### Linux (x86_64)
```bash
sudo curl -L https://github.com/antonstroberg/apiai-mcp-server/releases/latest/download/apiai-mcp-server-linux-amd64 -o /usr/local/bin/apiai-mcp-server && sudo chmod +x /usr/local/bin/apiai-mcp-server
```

### Windows
Download `apiai-mcp-server-windows-amd64.exe` from the [releases page](https://github.com/antonstroberg/apiai-mcp-server/releases/latest).

## Configure your editor

### VS Code (Copilot) — `.vscode/mcp.json`
```json
{
  "servers": {
    "apiai": {
      "command": "apiai-mcp-server",
      "env": {
        "APIAI_API_KEY": "ak_xxxx",
        "APIAI_BASE_URL": "https://apiai.me"
      }
    }
  }
}
```

### Cursor — `.cursor/mcp.json`
```json
{
  "mcpServers": {
    "apiai": {
      "command": "apiai-mcp-server",
      "env": {
        "APIAI_API_KEY": "ak_xxxx",
        "APIAI_BASE_URL": "https://apiai.me"
      }
    }
  }
}
```

## Available tools

| Tool | Description |
|------|-------------|
| `remove_background` | Remove background from an image |
| `generate_image` | Generate an image from a text prompt |
| `upscale_image` | Upscale an image |
| `crop_image` | Smart-crop an image |
| `extract_colors` | Extract dominant colors from an image |
| `check_transparency` | Check if an image has transparency |
| `greyscale` | Convert an image to greyscale |
| `stealth_mode` | Apply stealth watermark to an image |

## License

MIT
