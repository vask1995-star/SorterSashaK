package web

// BuildVersion and BuildTime are injected via -ldflags at release build time.
var (
	BuildVersion = "dev"
	BuildTime    = ""
)
