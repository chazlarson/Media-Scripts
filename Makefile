APP := media-scripts
VERSION ?= 2.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)
DIST := dist

.PHONY: build build-all test clean docker

build:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP) ./cmd/media-scripts

build-all:
	@mkdir -p $(DIST)
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-darwin-arm64 ./cmd/media-scripts
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-darwin-amd64 ./cmd/media-scripts
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-windows-amd64.exe ./cmd/media-scripts
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-windows-arm64.exe ./cmd/media-scripts
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-linux-amd64 ./cmd/media-scripts
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(APP)-linux-arm64 ./cmd/media-scripts
	@ls -lh $(DIST)/

test:
	go test -v ./...

docker:
	docker build -t $(APP):$(VERSION) -t $(APP):latest .

clean:
	rm -rf $(DIST)
