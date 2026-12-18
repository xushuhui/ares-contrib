module example

go 1.27.0

replace github.com/xushuhui/ares => /Users/xsh/gp/ares

replace github.com/xushuhui/ares-contrib => /Users/xsh/gp/ares-contrib

require (
	github.com/xushuhui/ares v0.0.0
	github.com/xushuhui/ares-contrib v0.0.0-00010101000000-000000000000
)

require golang.org/x/time v0.8.0 // indirect
