.PHONY: all build install run clean aio

BINARY_NAME=kagesub

all: build

build:
	@echo "Building KageSub..."
	go build -o $(BINARY_NAME) .

install:
	@echo "Installing KageSub to GOPATH/bin..."
	go install .

run: build
	@echo "Running KageSub..."
	./$(BINARY_NAME)

clean:
	@echo "Cleaning build artifacts..."
	go clean
	rm -f $(BINARY_NAME)

aio: build install
	@echo "AIO Installation complete. KageSub is now installed."
