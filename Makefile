CHART_DIR ?= charts/w7panel-k3s
CHART_NAME := w7panel-k3s
VERSION ?=
DIST_DIR ?= dist
ZPK_PROJECT ?= w7panel-k3s
ZPK_HOST ?= zpk.w7.cc
ZPK_OCI_NAMESPACE ?= zpk_oci
ZPK_REFERENCE = $(ZPK_HOST)/$(ZPK_OCI_NAMESPACE)/$(subst -,_,$(ZPK_PROJECT)):$(VERSION)
IMAGE_REPOSITORY ?= ccr.ccs.tencentyun.com/afan-public/w7panel-sysrunc
IMAGE_TAG = $(VERSION)-k3s-ingress-sync
IMAGE = $(IMAGE_REPOSITORY):$(IMAGE_TAG)
CHART_PACKAGE = $(DIST_DIR)/$(CHART_NAME)-$(VERSION).tgz

.PHONY: check-version check-release check-release-tag build-helm build-image push-zpk full

check-version:
	@test -n "$(VERSION)" || { echo 'Set VERSION=x.y.z' >&2; exit 2; }
	@case "$(IMAGE_TAG)" in *[!A-Za-z0-9_.-]*|'') echo 'Invalid image tag: $(IMAGE_TAG)' >&2; exit 2;; esac

check-release: check-version
	@for tool in helm docker go git zpk curl python3; do command -v "$$tool" >/dev/null || { echo "Missing $$tool" >&2; exit 2; }; done
	@test -n "$${ZPK_IDC_PASSWORD:-$${PASSWORD:-}}" || { echo 'Set ZPK_IDC_PASSWORD or PASSWORD' >&2; exit 2; }

check-release-tag: check-version
	@git check-ref-format "refs/tags/$(VERSION)" || { echo 'Invalid Git tag: $(VERSION)' >&2; exit 2; }
	@test -z "$$(git status --porcelain)" || { echo 'Commit all changes before publishing a release' >&2; exit 2; }
	@if git show-ref --verify --quiet "refs/tags/$(VERSION)"; then echo 'Git tag already exists locally: $(VERSION)' >&2; exit 2; fi
	@remote_tag="$$(git ls-remote --refs --tags origin "refs/tags/$(VERSION)")" || exit 1; \
		test -z "$$remote_tag" || { echo 'Git tag already exists on origin: $(VERSION)' >&2; exit 2; }

.NOTPARALLEL: full
full: check-release check-release-tag build-helm build-image push-zpk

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

push-zpk: check-version check-release-tag
	@test -s "$(CHART_PACKAGE)" || { echo 'Build Helm first' >&2; exit 1; }
	@test -n "$${ZPK_IDC_PASSWORD:-$${PASSWORD:-}}" || { echo 'Set ZPK_IDC_PASSWORD or PASSWORD' >&2; exit 2; }
	zpk login --username=w7admin --password="$${ZPK_IDC_PASSWORD:-$${PASSWORD}}" --host="$(ZPK_HOST)"
	@if zpk use --help 2>&1 | grep -q -- '--name'; then \
		zpk use --name="$(ZPK_REFERENCE)"; \
	else \
		zpk use "$(ZPK_REFERENCE)"; \
	fi
	zpk attach add --path="$(CHART_PACKAGE)" --type=helm
	zpk push
	@set -eu; \
		for attempt in 1 2 3 4 5 6 7 8 9 10 11 12; do \
			if curl -fsS --max-time 10 -H 'Content-Type: application/json' \
				-d '{"identifie":"$(ZPK_PROJECT)"}' \
				"https://$(ZPK_HOST)/zpk/respo/open-api/formula/base-info" 2>/dev/null \
				| python3 -c 'import json,sys; data=json.load(sys.stdin); sys.exit(0 if data.get("data", {}).get("latest_version") == sys.argv[1] else 1)' "$(VERSION)" 2>/dev/null; then \
				echo 'ZPK application $(ZPK_PROJECT) version $(VERSION) is visible'; \
				exit 0; \
			fi; \
			sleep 5; \
		done; \
		echo 'ZPK OCI push succeeded, but the application is not visible in the repository API; check the registry push webhook and repository logs' >&2; \
		exit 1
	git tag -a "$(VERSION)" -m "Release $(VERSION)"
	git push origin "refs/tags/$(VERSION)"
