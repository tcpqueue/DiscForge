.PHONY: test linux windows
test:
	go test ./disc ./mmc
linux:
	mkdir -p dist
	CGO_CFLAGS="$(CGO_CFLAGS) -ffile-prefix-map=$(CURDIR)=." CGO_ENABLED=1 go build -trimpath -tags netgo -ldflags '-s -w' -o dist/discforge-$$(go env GOARCH) .
windows:
	mkdir -p dist
	CGO_CFLAGS="$(CGO_CFLAGS) -ffile-prefix-map=$(CURDIR)=." CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc CGO_LDFLAGS=-static go build -trimpath -tags netgo,nomanifest -ldflags '-s -w -H=windowsgui' -o dist/DiscForge.exe .
