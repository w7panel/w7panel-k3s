IMAGE ?= ccr.ccs.tencentyun.com/afan-public/w7panel-sysrunc:v0.1.6-k3s-ingress-sync-20261228-2

.PHONY: test build image push
test:
	go test ./...

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/ingress-sync .

image: build
	docker build -t $(IMAGE) .

push: image
	docker push $(IMAGE)
