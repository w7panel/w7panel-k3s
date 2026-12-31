CHART_DIR ?= charts/w7panel-k3s
CHART_NAME := $(shell sed -n 's/^name:[[:space:]]*//p' $(CHART_DIR)/Chart.yaml | head -n 1 | tr -d '"')
CHART_VERSION := $(shell sed -n 's/^version:[[:space:]]*//p' $(CHART_DIR)/Chart.yaml | head -n 1 | tr -d '"')
VERSION ?= $(CHART_VERSION)
DIST_DIR ?= dist
ZPK_NAME ?= w7panel-k3s
ZPK_HOST ?= zpk.idc.w7.com
ZPK_BIN ?= /usr/local/bin/zpk
ZPK_DOWNLOAD_URL ?= https://github.com/w7panel/w7panel-zpk/releases/download/latest/zpk_linux_amd64_v2
ZPK_PROXY_URL ?= $(if $(filter https://gh-proxy.org/%,$(ZPK_DOWNLOAD_URL)),$(ZPK_DOWNLOAD_URL),https://gh-proxy.org/$(ZPK_DOWNLOAD_URL))
IMAGE_REPOSITORY ?= ccr.ccs.tencentyun.com/afan-public/w7panel-k3s
IMAGE_TAG = $(VERSION)-k3s-ingress-sync
IMAGE = $(IMAGE_REPOSITORY):$(IMAGE_TAG)
CHART_PACKAGE = $(DIST_DIR)/$(CHART_NAME)-$(VERSION).tgz

.PHONY: check-version check-release ensure-zpk build-helm build-image push-zpk full

check-version:
	@test -n "$(CHART_NAME)" && test -n "$(CHART_VERSION)" || { echo 'Chart.yaml needs name and version' >&2; exit 2; }
	@test -n "$(VERSION)" || { echo 'Set VERSION or Chart.yaml version' >&2; exit 2; }
	@case "$(IMAGE_TAG)" in *[!A-Za-z0-9_.-]*|'') echo 'Invalid image tag: $(IMAGE_TAG)' >&2; exit 2;; esac

check-release: check-version
	@for tool in helm docker go curl tar; do command -v "$$tool" >/dev/null || { echo "Missing $$tool" >&2; exit 2; }; done
	@test -n "$${ZPK_DOCKER_PASSWORD:-$${ZPK_IDC_PASSWORD:-$${PASSWORD:-}}}" || { echo 'Set ZPK_DOCKER_PASSWORD, ZPK_IDC_PASSWORD or PASSWORD' >&2; exit 2; }

ensure-zpk:
	@set -eu; if ! test -x "$(ZPK_BIN)"; then \
		mkdir -p "$(dir $(ZPK_BIN))"; \
		curl -fsSL --retry 3 --connect-timeout 10 --max-time 120 -o "$(ZPK_BIN).tmp" "$(ZPK_PROXY_URL)"; \
		chmod +x "$(ZPK_BIN).tmp" && mv "$(ZPK_BIN).tmp" "$(ZPK_BIN)"; \
	fi
	@"$(ZPK_BIN)" app --help >/dev/null || { echo 'ZPK_BIN must point to the v2 CLI with app support' >&2; exit 2; }

.NOTPARALLEL: full
full: check-release ensure-zpk build-helm build-image push-zpk

build-helm: check-version
	@test -s "$(CHART_DIR)/files/sysrunc.tgz" || { echo 'Missing embedded files/sysrunc.tgz' >&2; exit 1; }
	@set -eu; \
		stage="$$(mktemp -d)"; \
		trap 'rm -rf -- "$$stage"' EXIT; \
		cp -R "$(CHART_DIR)" "$$stage/$(CHART_NAME)"; \
		sed -i 's|^    repository: .*|    repository: $(IMAGE_REPOSITORY)|; s|^    tag: .*|    tag: $(IMAGE_TAG)|' "$$stage/$(CHART_NAME)/values.yaml"; \
		helm lint "$$stage/$(CHART_NAME)" --strict; \
		mkdir -p "$(DIST_DIR)"; \
		helm package "$$stage/$(CHART_NAME)" --version "$(VERSION)" --destination "$(DIST_DIR)"

build-image: check-version
	$(MAKE) -C ingress-sync push IMAGE="$(IMAGE)"

push-zpk: check-version ensure-zpk
	@test -s "$(CHART_PACKAGE)" || { echo 'Run make build-helm first' >&2; exit 2; }
	@test -n "$${ZPK_DOCKER_PASSWORD:-$${ZPK_IDC_PASSWORD:-$${PASSWORD:-}}}" || { echo 'Set ZPK_DOCKER_PASSWORD, ZPK_IDC_PASSWORD or PASSWORD' >&2; exit 2; }
	@set -eu; \
		publish_dir=$$(mktemp -d); \
		trap 'rm -rf "$$publish_dir"' EXIT; \
		export XDG_CONFIG_HOME="$$publish_dir/config"; \
		mkdir -p "$$XDG_CONFIG_HOME" "$$publish_dir/helm"; \
		tar -xzf "$(CHART_PACKAGE)" -C "$$publish_dir/helm"; \
		"$(ZPK_BIN)" login --username="$${ZPK_DOCKER_USERNAME:-w7admin}" --password="$${ZPK_DOCKER_PASSWORD:-$${ZPK_IDC_PASSWORD:-$${PASSWORD:-}}}" --host="$(ZPK_HOST)"; \
		"$(ZPK_BIN)" app pull "$(ZPK_NAME)" --path="$$publish_dir/app"; \
		"$(ZPK_BIN)" app update helm --path="$$publish_dir/app" --dir="$$publish_dir/helm"; \
		"$(ZPK_BIN)" app push --path="$$publish_dir/app" --publish
