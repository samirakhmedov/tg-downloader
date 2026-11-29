init:
	make clean

	make install

	make config-gen

	make db-gen
	
	go mod tidy

db-gen:
	go generate ./ent

tidy:
	go mod tidy

config-gen:
	rm -rf env

	pkl eval config/Config.pkl

	go tool pkl-gen-go config/templates/TgDownloaderConfig.pkl

install:
	go mod download
	go mod tidy

build:
	go build -o build/tg-downloader .

COVERAGE_PROFILE ?= build/coverage.out
COVERAGE_THRESHOLD ?= 70

.PHONY: coverage
coverage:
	mkdir -p $(dir $(COVERAGE_PROFILE))
	go test -count=1 -coverpkg=./src/... -coverprofile=$(COVERAGE_PROFILE) ./...
	go tool cover -func=$(COVERAGE_PROFILE) | awk -v min=$(COVERAGE_THRESHOLD) '/^total:/ { pct = $$NF; sub(/%/, "", pct); found = 1 } END { if (!found) { print "coverage: total line not found"; exit 1 } printf "coverage: total %.1f%% (threshold %s%%)\n", pct, min; if (pct + 0 < min + 0) { print "coverage: below threshold"; exit 1 } }'

run:
	rm -rf build

	make build

	./build/tg-downloader

clean:
	rm -rf build
	rm -rf env