module github.com/honeycombio/agentless-integrations-for-aws

// Go 1.27.3 is the first release with crypto/x509 mitigation for CVE-2026-111943
// (compromised eMudhra intermediate CAs), and it is what honeytail 1.12.0 requires.
// Do not lower this: handlers built with an older toolchain still trust chains
// containing those intermediates.
go 1.27.3

require (
	github.com/aws/aws-lambda-go v1.55.1
	github.com/aws/aws-sdk-go-v2 v1.51.1
	github.com/aws/aws-sdk-go-v2/config v1.34.2
	github.com/aws/aws-sdk-go-v2/service/kms v1.65.2
	github.com/aws/aws-sdk-go-v2/service/s3 v1.119.2
	github.com/honeycombio/honeytail v1.12.0
	github.com/honeycombio/libhoney-go v1.27.1
	github.com/sirupsen/logrus v1.10.2
	github.com/stretchr/testify v1.12.1
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.8.1 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.22.2 // indirect
	github.com/aws/aws-sdk-go-v2/feature/ec2/imds v1.20.16 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.19 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.19 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.19 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.31 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/checksum v1.11.20 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.19 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/s3shared v1.21.1 // indirect
	github.com/aws/aws-sdk-go-v2/service/signin v1.16.2 // indirect
	github.com/aws/aws-sdk-go-v2/service/sso v1.41.2 // indirect
	github.com/aws/aws-sdk-go-v2/service/ssooidc v1.46.2 // indirect
	github.com/aws/aws-sdk-go-v2/service/sts v1.57.2 // indirect
	github.com/aws/smithy-go v1.31.2 // indirect
	github.com/facebookgo/clock v0.0.0-20150410010913-600d898af40a // indirect
	github.com/facebookgo/limitgroup v0.0.0-20150612190941-6abd8d71ec01 // indirect
	github.com/facebookgo/muster v0.0.0-20150708232844-fd3d7953fd52 // indirect
	github.com/go-sql-driver/mysql v1.10.1 // indirect
	github.com/honeycombio/mysqltools v0.0.1 // indirect
	github.com/honeycombio/sqlparser v0.0.0-20260310183350-42694197bb29 // indirect
	github.com/klauspost/compress v1.20.3 // indirect
	github.com/kr/logfmt v0.0.0-20210122060352-19f9bcb100e6 // indirect
	github.com/vmihailenco/msgpack/v5 v5.4.1 // indirect
	github.com/vmihailenco/tagparser/v2 v2.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/sys v0.49.0 // indirect
	gopkg.in/alexcesaro/statsd.v2 v2.0.0 // indirect
)
