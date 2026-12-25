.PHONY: build-arm build-native clean deploy test test-docker help

# Configuration
PI_HOST ?= pi@10.0.1.10
PI_TARGET_DIR ?= /home/pi
BINARY_NAME = domino-frame

# Default target
help:
	@echo "📸 Photo Frame Build System"
	@echo ""
	@echo "Targets:"
	@echo "  build-arm     - Cross-compile for ARM (Raspberry Pi)"
	@echo "  build-native  - Build for current system"
	@echo "  test          - Run tests (Linux)"
	@echo "  test-docker   - Run tests in Docker, for macOS"
	@echo "  clean         - Clean build artifacts"
	@echo "  deploy        - Deploy ARM binary to Pi"
	@echo ""
	@echo "Environment Variables:"
	@echo "  PI_HOST=${PI_HOST}"
	@echo "  PI_TARGET_DIR=${PI_TARGET_DIR}"

# Build for ARM64 Linux using Docker's native ARM64 Linux environment.
build-arm:
	@echo -e "\n🔨 Building for ARM64 Linux..."
	@docker build --platform linux/arm64 --file Dockerfile.build-arm --output type=local,dest=. .
	@echo "✅ ARM binary ready: ${BINARY_NAME}-arm"

# Build for native system
build-native:
	@echo -e "\n🔨 Building for native system..."
	go build -o ${BINARY_NAME} .
	@echo "✅ Native binary ready: ${BINARY_NAME}"

# Run the tests; test-docker does it on macOS, where the app doesn't build
test:
	go test ./...

test-docker:
	@docker build --platform linux/arm64 --file Dockerfile.build-arm --target build --tag domino-frame-build .
	@docker run --rm domino-frame-build go test ./...

# Clean build artifacts
clean:
	@echo "🧹 Cleaning up..."
	rm -f ${BINARY_NAME} ${BINARY_NAME}-arm ${BINARY_NAME}-native
	rm -rf result
	go clean

# Deploy to Raspberry Pi
deploy: build-arm
	@echo "🚀 Deploying to Pi at ${PI_HOST}..."
	@scp -q -i ~/.ssh/id_ndo4 ${BINARY_NAME}-arm ${PI_HOST}:${PI_TARGET_DIR}/${BINARY_NAME}.new
	@ssh -i ~/.ssh/id_ndo4 ${PI_HOST} 'mv ${PI_TARGET_DIR}/${BINARY_NAME}.new ${PI_TARGET_DIR}/${BINARY_NAME} && sudo systemctl restart ${BINARY_NAME}'
	@echo "✅ Deployment complete"

# Development helpers
dev-native:
	nix develop

dev-arm:
	nix develop .#arm

# Quick development cycle
dev: build-native
	./${BINARY_NAME} -windowed

# Check if we're in the flake environment
check-env:
	@echo "Go version: $(shell go version)"
	@echo "GOOS: $(shell go env GOOS)"
	@echo "GOARCH: $(shell go env GOARCH)"
	@echo "CGO_ENABLED: $(shell go env CGO_ENABLED)"
