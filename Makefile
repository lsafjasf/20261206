# Runtime code is pure Go standard library. The two generators only run at
# build time and use local system resources (glibc charmap and iconv).

.PHONY: all generate test run vet fmt clean

all: generate build

generate:
	go run ./cmd/gencharmap -charmap /usr/share/i18n/charmaps/GBK.gz -out internal/charmap/gbk_table.go
	go run ./cmd/genmock -out testdata/mock

build:
	go build ./...

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

run:
	go run ./cmd/server -addr :8080 -mock testdata/mock -archive data/archive

clean:
	rm -rf data
