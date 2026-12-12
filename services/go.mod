module github.com/brinestone/mogtrade/services

go 1.26.6

require (
	github.com/fergusstrange/embedded-postgres/v2 v2.0.0
	github.com/golang-migrate/migrate/v4 v4.20.1
	github.com/jackc/pgx/v5 v5.13.0
	github.com/oklog/ulid/v2 v2.1.2
	github.com/shopspring/decimal v1.4.0
)

require (
	github.com/brinestone/mogtrade/core v0.0.0
	github.com/brinestone/mogtrade/infra v0.0.0
	github.com/jackc/pgconn v1.14.3
	golang.org/x/crypto v0.58.0
)

require (
	github.com/docker/go-connections v0.8.2 // indirect
	github.com/jackc/chunkreader/v2 v2.0.1 // indirect
	github.com/jackc/pgerrcode v0.0.0-20220416144525-469b46aa5efa // indirect
	github.com/jackc/pgio v1.0.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgproto3/v2 v2.3.3 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/lib/pq v1.10.9 // indirect
	github.com/moby/moby/client v0.6.2 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace (
	github.com/brinestone/mogtrade/core => ../core
	github.com/brinestone/mogtrade/infra => ../infra
)
