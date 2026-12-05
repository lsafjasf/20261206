.RECIPEPREFIX := >

GO := $(shell if [ -x /home/hj/go124/go/bin/go ]; then echo /home/hj/go124/go/bin/go; else echo go; fi)
GOFLAGS := GOPROXY=off GOTOOLCHAIN=local

.PHONY: fmt vet test race build demo check accept

fmt:
>	$(GO) fmt ./...

vet:
>	$(GOFLAGS) $(GO) vet ./...

test:
>	$(GOFLAGS) $(GO) test -count=1 ./...

race:
>	$(GOFLAGS) $(GO) test -race -count=1 ./...

build:
>	$(GOFLAGS) $(GO) build ./...

demo:
>	$(GOFLAGS) $(GO) run ./cmd/attachsvc demo -data data -artifact-dir artifacts

check:
>	$(GOFLAGS) $(GO) run ./cmd/attachsvc check -data data

accept: fmt vet test race build demo check

smoke: build
>	$(GOFLAGS) $(GO) build -o /tmp/attachsvc-smoke ./cmd/attachsvc
