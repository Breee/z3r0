# OpenShell: CLI command for SandboxUpdates/UpdateSandbox (labels, annotations)

Target: https://github.com/ai-openshell/openshell/issues (feature request; not filed). zero #237, ADR 0077.

## Problem

OpenShell 0.1.13 can change a stopped sandbox's labels and annotations (and image, command, environment) through the gRPC call `openshell.v1.SandboxUpdates/UpdateSandbox` (`proto/openshell.proto`, `UpdateSandboxRequest` fields `labels`, `annotations`; always on since #6351). The `openshell` CLI has no command for it; its own skill says "Do not invent a `sandbox update` command" (`skills/openshell-cli/SKILL.md`). A tool that drives OpenShell through the CLI (as zero does) can set metadata at `sandbox create` only, so any metadata that may change (a display name, an owner after a rename) goes stale.

## Proposal

`openshell sandbox update NAME [--label K=V]... [--annotation K=V]... [--remove-label K] [--remove-annotation K] [--image REF] [--env K=V]...`, mapping to `UpdateSandbox` with `expected_resource_version` read by the CLI, and a clear error when the sandbox is not stopped or the driver does not support a field.

## Versions

OpenShell 0.1.12 / 0.1.13, 2026-12-16.

## Why zero does not need it now

ADR 0077 keeps mutable data out of OpenShell's metadata (the workspace name lives only in zero's state). With this command, zero could also show workspace names in `openshell sandbox list`.
