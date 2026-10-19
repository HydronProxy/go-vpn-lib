# Note: iOS is intentionally unsupported.

BUILD_NAME ?= go-vpn-lib
JAVA_PKG ?= com.proton.gopenpgp

ANDROID_API ?= 25
LDFLAGS ?= -s -w
EXTRA_FLAGS ?= -x

PACKAGES := \
	github.com/ProtonMail/go-srp \
	github.com/ProtonMail/gopenpgp/v2/crypto \
	github.com/ProtonMail/gopenpgp/v2/armor \
	github.com/ProtonMail/gopenpgp/v2/constants \
	github.com/ProtonMail/gopenpgp/v2/models \
	github.com/ProtonMail/gopenpgp/v2/subtle \
	github.com/ProtonMail/gopenpgp/v2/helper \
	github.com/ProtonVPN/go-vpn-lib/ed25519 \
	github.com/ProtonVPN/go-vpn-lib/localAgent \
	github.com/ProtonVPN/go-vpn-lib/vpnPing \
	github.com/ProtonVPN/go-vpn-lib/wgAndroid

MODULES ?= ./localAgent ./ed25519 ./vpnPing

OUTDIR ?= artifacts
AAR_FILE := $(OUTDIR)/$(BUILD_NAME).aar
SOURCES_JAR := $(OUTDIR)/$(BUILD_NAME)-sources.jar

.PHONY: all build test clean

all: build

build:
	@mkdir -p $(OUTDIR)
	gomobile bind \
		-tags mobile \
		-target android \
		-javapkg=$(JAVA_PKG) \
		-androidapi $(ANDROID_API) \
		-ldflags="$(LDFLAGS)" \
		$(EXTRA_FLAGS) \
		-o $(AAR_FILE) \
		$(PACKAGES)

test:
	go test $(MODULES)

clean:
	rm -rf $(OUTDIR)
