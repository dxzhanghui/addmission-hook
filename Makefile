MAKEFLAGS += --jobs all
GO := go
VERSION ?= $(shell git describe --tags --always)
REPO := hub.virtaitech.com/orionx/dev/orionx-k8s-admission-webhooks
DATE_TAG := $(shell date +%Y%m%d%H%M)
TRIVY := trivy

define push_image
	docker tag ${1} ${1}-$(DATE_TAG)-$(shell docker images --filter="reference=${1}" --quiet)
	docker push ${1}-$(DATE_TAG)-$(shell docker images --filter="reference=${1}" --quiet)
	docker rmi ${1}
endef

define check_image
	if [ -n "`which $(TRIVY)`" ]; then ${TRIVY} image ${1}-$(DATE_TAG)-$(shell docker images --filter="reference=${1}" --quiet); fi
endef

default: test build

test:
	${GO} vet ./...
	${GO} test ./...

build:
	CGO_ENABLED=0 ${GO} build -trimpath -ldflags "\
		-X main.version=${VERSION} \
		-X main.date=$(shell date +%Y-%m-%d) \
		-X main.branch=$(shell git rev-parse --abbrev-ref HEAD) \
		-X main.commit=$(shell git rev-parse HEAD)" \
		.

build-arm:
	GOOS=linux GOARCH=arm64 GOARM=7 CC=aarch64-linux-gnu-gcc CXX=aarch64-linux-gnu-g++ CGO_ENABLED=0 AR=aarch64-linux-gnu-ar ${GO} build -trimpath -ldflags "\
		-X main.version=${VERSION} \
		-X main.date=$(shell date +%Y-%m-%d) \
		-X main.branch=$(shell git rev-parse --abbrev-ref HEAD) \
		-X main.commit=$(shell git rev-parse HEAD)" \
		.

build-image: govendor
	docker build --build-arg VERSION=${VERSION} \
		-t ${REPO}:${VERSION} .

build-image-arm: govendor
	docker build --build-arg VERSION=${VERSION} \
		-t ${REPO}:${VERSION}-arm -f ./Dockerfile.arm64 .

govendor:
	${GO} mod vendor

image: build-image
	$(call push_image,${REPO}:${VERSION})
	$(call check_image,${REPO}:${VERSION})

image-arm: build-image-arm
	$(call push_image,${REPO}:${VERSION}-arm)
	$(call check_image,${REPO}:${VERSION}-arm)
