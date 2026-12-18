module github.com/xushuhui/ares-contrib/examples/servers

go 1.27.0

replace github.com/xushuhui/ares => ../../../ares

replace github.com/xushuhui/ares-contrib/server/cron => ../../server/cron

replace github.com/xushuhui/ares-contrib/server/kafka => ../../server/kafka

require (
	github.com/xushuhui/ares v0.0.0-00010101000000-000000000000
	github.com/xushuhui/ares-contrib/server/cron v0.0.0-00010101000000-000000000000
	github.com/xushuhui/ares-contrib/server/kafka v0.0.0-00010101000000-000000000000
)

require (
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/pierrec/lz4/v4 v4.1.34 // indirect
	github.com/robfig/cron/v3 v3.0.1 // indirect
	github.com/twmb/franz-go v1.22.4 // indirect
	github.com/twmb/franz-go/pkg/kmsg v1.15.2 // indirect
)
