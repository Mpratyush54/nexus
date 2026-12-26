# Nexus

Nexus keeps coding sessions and project memory available across agents, devices and teammates.

## Find the code

Work area | Start here
--- | ---
Command line and local daemon | [Nexus CLI](cmd/nexus/), [daemon command](cmd/daemon/), [daemon internals](internal/daemon/)
Project context and history | [Context](internal/context/), [session handoff](internal/handoff/), [agent adapters](adapters/)
MCP | [Proxy](cmd/nexus-mcp-proxy/) and [MCP implementation](internal/mcp/)
Cloud API and persistence | [Server command](cmd/server/), [handlers](internal/server/), [storage](internal/store/), [migrations](migrations/)
Web interfaces | [React frontend](frontend/) and [standalone dashboard](web/)
Native apps | [Desktop clients](desktop/), [core](cmd/nexuscore/), [language bindings](bindings/)
Build and operations | [Build scripts](scripts/), [deployment guide](deploy/), [Terraform](infra/terraform/), [CI](.github/workflows/ci.yml)
Product films and demo fixtures | [Video project guide](videos/)

## Local checks

Use the Go version in [go.mod](go.mod). Run these from the repository root with the native dependencies listed in [CI](.github/workflows/ci.yml). The race detector needs a C compiler.

```sh
go build ./...
go vet ./...
go test -race -short -count=1 ./...
```

For frontend-only changes, use the [frontend commands](frontend/README.md). See the [documentation index](docs/README.md) for architecture history. The [initial plan](implementation-plan.md) and [second plan](implementation-plan-v2.md) are historical references.
