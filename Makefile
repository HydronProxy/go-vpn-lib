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
# Tested on the attached Android device or emulator, unless SKIP_ANDROID_TEST is set
ANDROID_MODULES ?= ./wgAndroid ./wgAndroid/dns ./wgAndroid/proxy
# Extra go test flags for test-android, e.g. -exec to run the test binaries somewhere other than the device
ANDROID_TEST_FLAGS ?=

OUTDIR ?= artifacts
AAR_FILE := $(OUTDIR)/$(BUILD_NAME).aar
SOURCES_JAR := $(OUTDIR)/$(BUILD_NAME)-sources.jar

.PHONY: all build test test-android clean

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

test: $(if $(SKIP_ANDROID_TEST),,test-android)
	go test $(MODULES)

test-android:
	ANDROID_API=$(ANDROID_API) go run ./wgAndroid/cmd/androidtest $(ANDROID_TEST_FLAGS) $(ANDROID_MODULES)

clean:
	rm -rf $(OUTDIR)
