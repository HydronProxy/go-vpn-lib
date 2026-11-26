module github.com/ProtonVPN/go-vpn-lib

go 1.23.4

require (
	github.com/ProtonMail/go-srp v0.0.7
	github.com/ProtonMail/gopenpgp/v2 v2.9.0-proton.1
	github.com/miekg/dns v1.1.62
	github.com/pkg/errors v0.9.1
	github.com/stretchr/testify v1.12.1
	github.com/things-go/go-socks5 v0.1.3
	golang.org/x/mobile v0.0.0-20250808145247-395d808d53cd
	golang.org/x/net v0.43.0
	golang.org/x/sys v0.35.0
	golang.zx2c4.com/wireguard v0.0.20230223
)

require (
	github.com/ProtonMail/bcrypt v0.0.0-20210511135022-227b4adcab57 // indirect
	github.com/ProtonMail/go-crypto v1.3.0-proton // indirect
	github.com/ProtonMail/go-mime v0.0.0-20230322103455-7d82a3887f2f // indirect
	github.com/andybalholm/brotli v1.0.6 // indirect
	github.com/cloudflare/circl v1.6.0 // indirect
	github.com/cronokirby/saferith v0.33.0 // indirect
	github.com/google/btree v1.0.1 // indirect
	github.com/klauspost/compress v1.17.4 // indirect
	github.com/refraction-networking/utls v1.6.7 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/crypto v0.41.0 // indirect
	golang.org/x/mod v0.27.0 // indirect
	golang.org/x/sync v0.16.0 // indirect
	golang.org/x/text v0.28.0 // indirect
	golang.org/x/time v0.5.0 // indirect
	golang.org/x/tools v0.36.0 // indirect
	golang.zx2c4.com/wintun v0.0.0-20230126152724-0fa3db229ce2 // indirect
	gvisor.dev/gvisor v0.0.0-20230927004350-cbd86285d259 // indirect
)

replace golang.zx2c4.com/wireguard v0.0.20230223 => github.com/HydronProxy/wireguard-go v0.0.0-20261013003533-e80cad6da08f
