# Mnemonic

A Go library for agentic memory.

> **Status: pre-alpha.** Nothing here is stable yet — the API, the storage
> format, and the package layout are all expected to change.

## What it is

Mnemonic gives Go agents a place to put what they learn and a way to get it
back when it matters. The goal is a library, not a service: it should drop into
an existing agent loop without dragging in an infrastructure decision.

## Install

```sh
go get github.com/partite-ai/mnemonic
```

## Design

The design is in progress in [`docs/design/`](docs/design/). Start at
[`overview.md`](docs/design/overview.md).

## License

[Apache License 2.0](LICENSE.md)
