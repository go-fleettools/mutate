module github.com/go-fleettools/mutate/tools/covblocks

// Side module pinning a fleet tool for "go tool covblocks": "go run pkg@version"
// asks sum.golang.org about the LATEST release and broke on every new tag.
go 1.27.4

tool github.com/go-fleettools/fleettools/cmd/covblocks

require (
	github.com/go-fleettools/fleettools v0.161.0 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/spf13/cobra v1.10.2 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
)
