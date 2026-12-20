module wii-karaoke-u-nex

go 1.26.5

require (
	github.com/PretendoNetwork/nex-go/v2 v2.1.3
	github.com/PretendoNetwork/nex-protocols-common-go/v2 v2.4.0
	github.com/PretendoNetwork/nex-protocols-go/v2 v2.2.1
	github.com/PretendoNetwork/plogger-go v1.1.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/joho/godotenv v1.5.1
	github.com/lib/pq v1.10.9
	golang.org/x/image v0.49.0
	golang.org/x/text v0.45.0
)

require (
	github.com/dolthub/maphash v0.1.0 // indirect
	github.com/fatih/color v1.18.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/jwalton/go-supportscolor v1.2.0 // indirect
	github.com/klauspost/compress v1.18.0 // indirect
	github.com/lxzan/gws v1.8.8 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/rasky/go-lzo v0.0.0-20200203143853-96a758eda86e // indirect
	github.com/superwhiskers/crunch/v3 v3.5.7 // indirect
	golang.org/x/exp v0.0.0-20250408133849-7e4ce0ab07d0 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.31.0 // indirect
)

// Local fork of nex-protocols-common-go (ranking fixes), copied from angry-birds-trilogy-nex.
replace github.com/PretendoNetwork/nex-protocols-common-go/v2 => ./third_party/nex-protocols-common-go-patch
