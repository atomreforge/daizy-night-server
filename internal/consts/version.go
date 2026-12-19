package consts

// Version is the server version reported by the authenticated ping endpoint
// (GET /api/v1/ping -> "server ok version <Version>").
//
// It can be overridden at build time:
//
//	go build -ldflags "-X github.com/atomreforge/daizy-night-server/internal/consts.Version=v0.9.0" ./cmd/main.go
var Version = "v0.8.3"
