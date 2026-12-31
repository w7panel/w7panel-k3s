IMAGE ?= ccr.ccs.tencentyun.com/afan-public/w7panel-k3s:0.1.7-k3s-ingress-sync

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
