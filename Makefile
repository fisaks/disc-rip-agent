# Settings of this machine go in .env.dev (not in git), e.g. VID=http://vid.example:3051
# Or on the command line: make windows VID=http://vid.example:3051 VERSION=1.0.0
-include .env.dev
VID ?=
VERSION ?= dev

.PHONY: windows test vet clean

windows:
	@test -n "$(VID)" || (echo "usage: make windows VID=http://host:3051 [VERSION=1.0.0]"; exit 1)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-X main.version=$(VERSION) -X main.vidAddress=$(VID)" -o disc-rip-agent.exe ./cmd/disc-rip-agent

vet:
	go vet ./...
	GOOS=windows go vet ./...

test:
	go test ./...

clean:
	rm -f disc-rip-agent.exe
