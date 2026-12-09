.PHONY: all build test clean

all: build

build:
	go build -o sheetmemo .

install:
	go install .

test:
	go test ./...

clean:
	rm -f sheetmemo
