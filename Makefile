# Settings of this machine go in .env.dev (not in git), e.g. VID=http://vid.example:3051
# Or on the command line: make windows VID=http://vid.example:3051 VERSION=1.0.0
-include .env.dev
VID ?=
# A build with an INSTANCE (dev, or the name of a site) has names of its own, so that agents of different VIDs can be installed on one computer.
INSTANCE ?=
INSTANCE_FLAG = -X github.com/fisaks/disc-rip-agent/internal/instance.Name=$(INSTANCE)
# Every instance builds into a folder of its own, build/<instance> (build/default without one), so a build for one VID never replaces the
# files another VID serves.
OUT = build/$(if $(INSTANCE),$(INSTANCE),default)
# A build without a VERSION gets the time, so every build counts as new to the agents that check for updates.
VERSION ?= dev-$(shell date +%Y%m%d%H%M%S)

.PHONY: windows source-version test vet clean

windows:
	@test -n "$(VID)" || (echo "usage: make windows VID=http://host:3051 [VERSION=1.0.0]"; exit 1)
	mkdir -p $(OUT)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-X main.version=$(VERSION) -X main.vidAddress=$(VID) $(INSTANCE_FLAG)" -o $(OUT)/disc-rip-agent.exe ./cmd/disc-rip-agent
	echo $(VERSION) > $(OUT)/disc-rip-agent.version
	# The installer carries the agent inside it (go:embed), so it is built after the agent.
	cp $(OUT)/disc-rip-agent.exe cmd/setup-vid-disc-agent/disc-rip-agent.exe
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$(INSTANCE_FLAG)" -o $(OUT)/setup-vid-disc-agent.exe ./cmd/setup-vid-disc-agent

# A version that changes only when the agent program does: a hash of its sources (not tests, docs, the installer or the Makefile) and the
# VID address baked into it. Includes uncommitted changes. Used for releases, so that a deploy without a change to the agent is no update.
source-version:
	@{ echo "$(VID)$(INSTANCE)"; git ls-files -co --exclude-standard -- cmd/disc-rip-agent internal go.mod go.sum ':!*_test.go' | sort | while read -r f; do [ -f "$$f" ] && sha256sum "$$f"; done; } | sha256sum | cut -c1-12

vet:
	go vet ./...
	# The installer embeds a built agent, so it is checked by `make windows`, which builds it.
	GOOS=windows go vet $$(go list ./... | grep -v setup-vid-disc-agent)

test:
	go test ./...

clean:
	rm -rf build cmd/setup-vid-disc-agent/disc-rip-agent.exe
