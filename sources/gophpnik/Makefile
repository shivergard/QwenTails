.PHONY: build test vet release clean

build:
	go build -trimpath -o dist/php53 ./cmd/php53

test:
	go test ./...

vet:
	go vet ./...

release:
	python3 scripts/build_all.py

clean:
	rm -rf dist .build-cache
