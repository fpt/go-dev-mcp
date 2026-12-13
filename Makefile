# Version stamped into the VSCode extension and MCPB metadata. Defaults to the
# nearest git tag; a leading "v" is stripped. Override with VERSION=x.y.z.
VERSION ?= $(shell git describe --tags --abbrev=0 2>/dev/null)

run: ## Run the application
	go run godevmcp/main.go serve

build: ## Build the application
	go build -o output/godevmcp godevmcp/main.go

install: ## Install the application
	go install ./godevmcp
	@echo "Installed to $(shell go env GOPATH)/bin/godevmcp"

test: ## Run unit tests (property tests use rapid's default 100 checks)
	go test -v ./...

FUZZTIME ?= 30s
RAPID_CHECKS ?= 10000

test-prop: ## Run property-based tests with more checks (RAPID_CHECKS=10000)
	go test ./pkg/dq ./internal/contentsearch -run 'Prop' -rapid.checks=$(RAPID_CHECKS) -count=1

fuzz: ## Fuzz the dq selector API (FUZZTIME=30s)
	go test ./pkg/dq -run '^$$' -fuzz FuzzSelector -fuzztime $(FUZZTIME)

test-mcp-tool: ## Run MCP tool tests
	(echo '{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2024-11-05", "capabilities": {}, "clientInfo": {"name": "test", "version": "1.0.0"}}}'; echo '{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": {"name": "search_godoc", "arguments": {"query": "mcp-go"}}}') | ./output/godevmcp serve

fmt: ## Run format
	gofumpt -extra -w .
	golangci-lint fmt

lint: ## Run lint
	golangci-lint run

fix: ## Run fix
	golangci-lint run --fix

inspect: ## Run in MCP inspector
	npx @modelcontextprotocol/inspector go run ./godevmcp/main.go serve

vscode-build: ## Build binaries for VSCode extension
	mkdir -p vscext/server
	GOOS=windows GOARCH=amd64 go build -o vscext/server/godevmcp-win64.exe godevmcp/main.go
	GOOS=windows GOARCH=arm64 go build -o vscext/server/godevmcp-win-arm64.exe godevmcp/main.go
	GOOS=darwin GOARCH=arm64 go build -o vscext/server/godevmcp-darwin-arm64 godevmcp/main.go
	GOOS=linux GOARCH=386 go build -o vscext/server/godevmcp-linux-x86 godevmcp/main.go
	GOOS=linux GOARCH=amd64 go build -o vscext/server/godevmcp-linux-amd64 godevmcp/main.go

vscode-check: ## Check TypeScript code for extension
	cd vscext && npm run compile

version: ## Stamp VERSION (latest git tag) into vscext/package.json and mcpb/manifest.json
	@test -n "$(VERSION)" || { echo "No git tag found; set VERSION=x.y.z" >&2; exit 1; }
	sed -i.bak -E 's/^(  "version": )"[^"]*"/\1"$(patsubst v%,%,$(VERSION))"/' vscext/package.json mcpb/manifest.json
	rm -f vscext/package.json.bak mcpb/manifest.json.bak

vscode-package: version vscode-build vscode-check ## Build and package VSCode extension
	cd vscext && npx -y @vscode/vsce@4.0.0 package

vscode-publish: version vscode-build vscode-check ## Build and publish VSCode extension
	cd vscext && npx -y @vscode/vsce@4.0.0 publish

mcpb-build: ## Cross-compile binaries for the MCPB bundle (macOS universal + Windows)
	mkdir -p mcpb/server
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o mcpb/server/godevmcp-darwin-arm64 godevmcp/main.go
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o mcpb/server/godevmcp-darwin-amd64 godevmcp/main.go
	lipo -create -output mcpb/server/godevmcp-darwin mcpb/server/godevmcp-darwin-arm64 mcpb/server/godevmcp-darwin-amd64
	rm -f mcpb/server/godevmcp-darwin-arm64 mcpb/server/godevmcp-darwin-amd64
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o mcpb/server/godevmcp-win32.exe godevmcp/main.go
	# Ensure the executable bit is set so mcpb pack stores it in the archive;
	# Claude Desktop requires the extracted macOS server binary to be executable.
	chmod +x mcpb/server/godevmcp-darwin

mcpb-pack: version mcpb-build ## Build binaries and pack the .mcpb bundle
	mkdir -p output
	npx -y @anthropic-ai/mcpb pack mcpb output/go-dev-mcp.mcpb

help: ## Display this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "%-20s %s\n", $$1, $$2}'
