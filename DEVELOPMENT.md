# Development

## Prerequisites

Nix provides the Go toolchain and native graphics dependencies for Linux through `flake.nix`.

## macOS

Build the ARM64 Linux binary for the frame, and run the tests, with [Docker Desktop](https://www.docker.com/products/docker-desktop/):

```bash
make build-arm
make test-docker
```

`make build-arm` produces `domino-frame-arm`. See [DEPLOY.md](DEPLOY.md) for the deployment steps.

Native macOS builds are not currently supported. The application uses Bluetooth Low Energy peripheral APIs that `tinygo.org/x/bluetooth` exposes on Linux but not macOS.

## Linux native development

Start the default development shell, then build or run the application:

```bash
nix develop
make build-native
./domino-frame -windowed
```

`make dev` builds and starts the native binary in one command.

## ARM64 build on Linux

Use the ARM development shell to cross-compile for a Raspberry Pi:

```bash
nix develop .#arm
make build-arm
```

This produces `domino-frame-arm`. Use `make clean` to remove local binaries and Nix build output.

See [DEPLOY.md](DEPLOY.md) for the deployment steps.

## Useful variables

`make deploy` accepts these optional variables:

```bash
PI_HOST=pi@10.0.1.10
PI_TARGET_DIR=/home/pi
```

See [DEPLOY.md](DEPLOY.md) for target setup and service installation.
