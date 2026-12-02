<div align="center">

<br>
<img width="40%" src=".github/assets/Arupa-full-white.svg" alt="Arupa service page" />

[![Release](https://github.com/SteelDrEgg/Arupa/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/SteelDrEgg/Arupa/actions/workflows/release.yml)
[![CI](https://github.com/SteelDrEgg/Arupa/actions/workflows/ci.yml/badge.svg)](https://github.com/SteelDrEgg/Arupa/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
[![Stars](https://img.shields.io/github/stars/SteelDrEgg/Arupa?style=flat-plastic)](https://github.com/SteelDrEgg/Arupa/stargazers)
![License](https://img.shields.io/badge/license-MIT-maroon)

</div>

---

- Documentation: <https://docs.arupa.dev/>.
- Codebase documentation: [ARCHITECTURE.md](ARCHITECTURE.md)

## Building

| Command | Purpose |
| --- | --- |
| `make build` | Regenerate protobuf and adapter code, then build `dist/arupa` |
| `make run` | Run the kernel from source (`go run ./cmd`) |
| `make generate` | Regenerate `internal/service/adapter/*/zz_generated.go` |
| `make proto` | Regenerate gRPC/WASM Go code from `proto/panel.proto`, then `make generate` |
| `make tools` | Install the protobuf generators needed by `make proto` |
