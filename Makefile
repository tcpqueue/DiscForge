VERSION := $(strip $(shell cat internal/buildinfo/VERSION))
LDFLAGS := -s -w -X discforge/internal/buildinfo.Version=$(VERSION)
TAGS ?= netgo
WINCC ?= x86_64-w64-mingw32-gcc
HOSTARCH := $(shell go env GOARCH)
export CGO_CFLAGS := $(CGO_CFLAGS) -ffile-prefix-map=$(CURDIR)=. -fmacro-prefix-map=$(CURDIR)=.
.PHONY: test race vet linux windows resources acceptance deb checksums cli

test:
	CGO_ENABLED=1 go test -tags '$(TAGS)' ./...
race:
	CGO_ENABLED=1 go test -race -tags '$(TAGS)' ./...
vet:
	CGO_ENABLED=1 go vet -tags '$(TAGS)' ./...
cli:
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o dist/discforge-cli ./cmd/discforge-cli
linux:
	mkdir -p dist
	CGO_ENABLED=1 go build -buildmode=pie -trimpath -tags '$(TAGS)' -ldflags '$(LDFLAGS)' -o dist/discforge-$(HOSTARCH) .
	CGO_ENABLED=1 go build -buildmode=pie -trimpath -ldflags '$(LDFLAGS)' -o dist/udfmount-$(HOSTARCH) ./cmd/udfmount
resources:
	WINCC='$(WINCC)' bash packaging/resources.sh
windows: resources
	mkdir -p dist
	GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC='$(WINCC)' CGO_LDFLAGS=-static go build -trimpath -tags '$(TAGS),nomanifest' -ldflags '$(LDFLAGS) -H=windowsgui' -o dist/DiscForge.exe .
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o dist/discforge-cli.exe ./cmd/discforge-cli
acceptance:
	mkdir -p dist
	CGO_ENABLED=1 go build -trimpath -tags '$(TAGS),acceptance,nomanifest' -ldflags '$(LDFLAGS)' -o dist/discforge-qa .
deb: linux
	bash packaging/package.sh $(HOSTARCH)
checksums:
	bash packaging/checksums.sh dist
