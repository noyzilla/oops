---
title: Oops Remote Server Management & Direct SSH Deploy
status: active
tags: [oops-remote, remote-sync, ssh, direct-deploy, docker-compose, overlay]
synapses: ["ARCHITECTURE.md", "CONTEXT.md", "docs/specs/oopsbox.md", "docs/specs/cli.md", "docs/specs/env-sync.md"]
---

# Specification: Oops Remote Server Management & Direct SSH Deploy

- **Status**: Active
- **Target Audience**: Developers, Operators, and AI Coding Agents
- **Parent Architecture**: [ARCHITECTURE.md](../../ARCHITECTURE.md)
- **Ubiquitous Language**: [CONTEXT.md](../../CONTEXT.md)
- **Companion Specs**: [docs/specs/oopsbox.md](oopsbox.md), [docs/specs/cli.md](cli.md), [docs/specs/env-sync.md](env-sync.md)

## Overview & Scope

This specification defines the `oops remote`, `oops deploy`, and `oops push` subsystem. It replaces server-side Git dependencies (bare repositories, hooks, and Git remotes) and external container registry boilerplate with a **Zero-Git Direct SSH Streaming Model**. Remote targets are managed locally as self-contained capsules (`/@<remote>/`), while deployments stream configuration manifests, directory overlays, and built Docker images directly over SSH.

## Domain Context & Ubiquitous Language

Terms strictly follow [CONTEXT.md](../../CONTEXT.md):
- **Remote Host (`@<remote>`)**: Remote server target registered locally inside `/@<remote>/remote.yaml`.
- **Remote Capsule (`/@<remote>/`)**: Directory containing all server-specific manifests (`remote.yaml`, `compose.yaml`, `.env`, and `config/`).
- **Direct SSH Streaming**: Tarball archive streaming over SSH connection directly into the remote working directory.
- **Remote Workspace Path**: The working directory on the server specified in `remote.yaml` (default: `~/oopsbox`).

## Business Rules & Logic Invariants

### 1. Zero-Git Server Architecture
- **No Git on Server**: Remote hosts require only `ssh` and `docker`. No Git installation, Git Bare repository, or Git push hook is required on the server.
- **No Git Remote Configuration**: The CLI does not register Git remotes in `.git/config`. Remote targets are discovered dynamically by scanning `/@*/remote.yaml`.
- **Pure Logical Naming (No `oops-` Prefix)**: Remote targets use clean logical identifiers directly (e.g. `@prod`, `@staging`, `@vps-1`) without legacy Git namespace prefixes.

### 2. Remote Server Connection & Blueprint Initialization (`oops remote connect @<remote>[:<path>]`)

#### Target Naming & SCP-Style Path Resolution [ไวยากรณ์ระบุ Target และ Remote Path]
- **Argument Format**: Accepts `@<host>[:<path>]` or `user@<host>[:<path>]` (e.g. `@prod`, `@prod:~/oopsbox`, `root@192.168.1.50:/opt/oopsbox`).
- **Capsule Name Extraction**: Local capsule directory name always normalizes to `@<host>` (e.g. `root@192.168.1.50:/opt/oopsbox` -> Capsule `/@192.168.1.50/`).
- **SCP/Rsync Colon Path Convention [มาตรฐาน Path ต่อท้ายโคลอน]**:
  - **Omitted (ไม่มี `:`)**: Defaults to `~/oopsbox` in operator's home directory.
  - **Explicit Home (`:~/path`)**: Resolves relative to operator's home directory (e.g. `@prod:~/custom` -> `~/custom`).
  - **Relative to Home (`:path`)**: Unprefixed path is automatically interpreted relative to home (e.g. `@prod:oopsbox` -> `~/oopsbox`).
  - **Absolute Root (`:/path`)**: Starts with `/` for system-wide root directories (e.g. `root@server:/opt/oopsbox` -> `/opt/oopsbox`).
- **Host Collision Resolution Invariant**: If multiple remote environments share the same IP/host (e.g. different users, SSH ports, or keys), operators MUST declare named host entries in `~/.ssh/config` (e.g. `Host prod-api`, `Host staging-db`), and invoke `oops remote connect @prod-api`.

#### First-Time Detection & Blueprint Initialization State Machine [โฟลว์ตรวจสอบและสร้างค่าเริ่มต้นจาก Blueprint]
When executing `oops remote connect @<remote>[:<path>]`:

- **Connection Manifest (`/@<host>/remote.yaml`)**:
  ```yaml
  host: user@192.168.1.50 # SSH connection target or ~/.ssh/config alias
  path: ~/oopsbox         # Remote working directory
  tunnel:
    mode: port            # "port" (L4 forwarding) or "mesh" (L3 user-space routing)
    services:             # Default services forwarded by 'oops tunnel @<remote>'
      - mysql
      - redis
  ```
- **Blueprint-Driven Initialization [การสร้างค่าเริ่มต้นเมื่อเชื่อมต่อเครื่องใหม่]**:
  - If remote server already contains `compose.yaml`, `oops.yaml`, or `.oopsallow`: Automatically pulls them down into `/@<host>/` following `.oopsallow`.
  - If remote server is fresh (no manifests): Generates capsule manifests from workspace blueprint templates:
    - `/@<host>/compose.yaml` initialized from `compose.yaml.example` (with safe commented `x-oops-stack:` and `oops_default` network).
    - `/@<host>/oops.yaml` initialized from `oops.yaml.example` enforcing **Single-TLD Identity** (`dns.tld: <remoteName>`) and default subnet (`network.subnet: 10.240.0.0/24`).
      - Single-network host: Defaults to `/24` (`10.240.0.0/24`) aligning with `compose.yaml` `oops_default`.
      - Multi-remote mesh: Operators assign distinct `/24` subnets (e.g. `@server1: 10.240.0.0/24`, `@server2: 10.240.1.0/24`) to eliminate tunnel route collisions.
      - Multi-network host: Expand to `/16` (e.g. `10.240.0.0/16`) if hosting multiple isolated internal Docker networks.
    - `/@<host>/.oopsallow` initialized from `.oopsallow.example` (bidirectional sync whitelist).
    - `/@<host>/.env` initialized from `.env.example` with cryptographically secure random `OOPS_SECRET` and `OOPS_DB_*_PASSWORD` credentials.
    - `/@<host>/remote.yaml` initialized with remote connection details and commented tunnel configuration blueprint.
    - `/@<host>/{config,data,backups}/` initialized matching standard Oopsbox directory hierarchy to support `oops backup` and configuration overlays.
  - **One-Time macOS Resolver Setup**: Upon successful connect, automatically configures `/etc/resolver/<remote>` pointing to local Oops container IP, eliminated recurring sudo prompts during daily tunnel up/down. Automatic resolver cleanup occurs when executing `oops remote remove` or `oops remote rename`.
- **Remote Server Oopsbox Provisioning**:
  - Automatically ensures standard Oopsbox directory hierarchy exists on the remote host (`<remotePath>/{config,data,backups}`).
  - When connecting to a fresh remote host (`!remoteHasWorkspace`), performs initial streaming delivery of required stack manifests (`compose.<stack>.yaml`) and capsule overlay manifests directly to the remote server so the Oopsbox workspace is fully initialized and operational immediately upon connection.
- **Capsule Isolation Invariant**: All remote host manifests (`.env`, `compose.yaml`, `oops.yaml`, `compose*.local.yaml`, `config/`) remain strictly inside `/@<host>/` and never mutate root workspace files.

#### Automated Prerequisite Bootstrap [การติดตั้ง Prerequisite อัตโนมัติ]
Before workspace detection and sync, `oops remote connect` automatically inspects whether `docker compose` and `oops` CLI are installed on the remote server:
- If missing, automatically installs `docker-compose-plugin` (supporting COS, Debian/Ubuntu `apt-get`, and CentOS/RHEL `yum/dnf`) and downloads the latest `oops` CLI binary into `/usr/local/bin/oops` (or `/var/lib/google/bin/oops` on COS).
- Operators can also run `oops remote setup [@<remote>]` at any time to explicitly install or force-upgrade `oops` CLI and `docker compose` to their latest releases.

### 3. Symmetric Git/Remote Synchronization Model

Oops adopts a clean, bidirectional synchronization model modeled after Git remotes, governing outgoing and incoming file transfers via `/@<remote>/.oopsallow`:

```text
Local Capsule (/@<remote>/) ───[oops remote push / oops deploy]───> Remote Server (~/oopsbox/)
Local Capsule (/@<remote>/) <───[oops remote pull]────────────────── Remote Server (~/oopsbox/)
Local Docker Daemon         ───[oops push <image>... @<remote>]───> Remote Docker Daemon
Container Execution         ───[oops rx up / down / restart]──────> Remote Docker Daemon
```

#### Outgoing Delivery: `oops remote push` *(Alias: `oops deploy`)*
Pure streaming delivery of application manifests and capsule overrides. **No automatic container startup**:
- **Target Specification (`[/<stack1>,/<stack2>] [@<remote>]`)**:
  - Operators can target a single stack (`/app`) or a cluster of stacks using comma-separated notation (`/app,/db`).
  - Order-agnostic: `@<remote>` can be specified before or after target stacks.
  - **Capsule-Scoped Default Delivery (Omitted Stack Invariant)**: When no target stack `/stack` is specified (e.g. `oops deploy @remote` or `oops remote push @remote`), scope is strictly bound to the target capsule `/@<remote>/`. The resolver inspects only stacks declared in the capsule (`/@<remote>/compose.<stack>.yaml`) and stacks/services referenced in `/@<remote>/compose.yaml` under `x-oops-stack:`. Root workspace stacks (`compose.<stack>.yaml`) that are NOT present or referenced in the capsule are strictly ignored and never shipped to the remote.
- **Strict Pre-Flight Dependency Guard & `depends_on` Warnings**:
  - If a targeted stack depends on another stack (e.g. `/app` has `depends_on: [mysql]` or `x-oops-stack: [/db/mysql]`):
    - **Remote Capsule Scope Precedence**: If `/db` is already declared in `/@<remote>/compose.db.yaml` or referenced in `/@<remote>/compose.yaml` (`x-oops-stack:`), the push proceeds without error because `@<remote>` local scope already provides it.
    - **Explicit Inclusion Requirement**: When an explicit stack target (e.g. `oops deploy /app @remote`) is given and `/db` exists ONLY in the root workspace `compose.db.yaml` and is NOT in `/@<remote>/`, pushing `/app` alone is strictly rejected with Exit Code 1. The operator MUST explicitly include it (`/app,/db`) or declare `/db` in `x-oops-stack:`.
    - **Undeclared `depends_on` Pre-Flight Warning**: If a service in `compose.<stack>.yaml` declares `depends_on: [<target>]`, and `<target>` is omitted from `x-oops-stack:` (either a local service omitted from `compose.<stack>.yaml`'s `x-oops-stack:`, or a cross-stack service not declared in `compose.<stack>.yaml` or `/@<remote>/compose.yaml` `x-oops-stack:`), the CLI emits an explicit warning (`! Warning: ...`) during `oops deploy` / `oops remote push` to alert the operator that the dependency will not auto-start on `oops up`.
- **Step 1 — Base Stack & Config Streaming**:
  - Resolves required stacks (`compose.<stack>.yaml`) and service configuration directories (`config/<service>/`) referenced via `x-oops-stack:` and `depends_on:`.
  - **Local & Remote Precedence Invariant**: If a stack `compose.<stack>.yaml` or `config/<service>/` is already overridden within the `/@<remote>/` capsule, the algorithm strictly avoids streaming the root workspace copy so the capsule version takes precedence.
  - Excludes local `./compose.yaml`, `./oops.yaml`, `oopsbox.yaml`, `*.local.yaml`, `/@*`, `.git`, `.scratch`, and `data/`.
- **Step 2 — Capsule Overlay Streaming (Filtered via `.oopsallow`)**:
  - Streams files in `/@<remote>/` that strictly match `/@<remote>/.oopsallow` (`compose.yaml` -> `~/oopsbox/compose.yaml`, `oops.yaml` -> `~/oopsbox/oops.yaml`, `.env`, `compose.local.yaml`, `compose.<stack>.local.yaml`, `compose.<stack>.yaml`, `config/*`).
- **Step 3 — Post-Delivery Prompt**:
  - Outputs summary of transferred manifests (and any pre-flight `depends_on` warnings).
  - Prompts operator: `==> Push complete. Run 'oops rx [@<remote>] up [/<stack1>,/<stack2>]' to start or restart services.`

#### Incoming Synchronization: `oops remote pull`
Downloads configurations, overrides, and secrets from the remote server into the local capsule:
- **Default-Deny Protection (`.oopsallow`)**:
  - Filters remote files strictly using patterns defined in `/@<remote>/.oopsallow` (e.g. `.env`, `compose.yaml`, `oops.yaml`, `compose*.local.yaml`, `config/**`).
  - Hard-excludes `data/**`, `backups/**`, `*.log`, `*.sock`, `.git/**` to prevent accidental multi-gigabyte data dumps into local capsules.
- **Zero Local Mutation**: Writes exclusively into `/@<remote>/`. Root files remain untouched.

#### Outgoing Container Image Delivery: `oops push <image>... [@<remote>]` [การส่ง Docker Image ผ่าน SSH โดยตรง]
Streams one or more locally built container images directly into the remote server Docker daemon over SSH without requiring an external container registry:
- **Argument & Workspace Resolution (`<image>... [@<remote>] [-r, --remote <remote>]`)**:
  - Order-agnostic `@<remote>`: Accepts `@<remote>` before or after `<image>...` arguments, or via `-r` / `--remote`. Duplicate image references are deduplicated while preserving argument order.
  - **Run-From-Anywhere Capability**: Resolves workspace via `ResolveWorkDir` (`-C/--dir`, `.`, `~/.oops/active_box`, `OOPSBOX_DIR`, `~/oopsbox`, `/opt/oopsbox`), allowing operators to execute `oops push myapp:latest @prod` directly from any application source repository outside `~/oopsbox`.
  - **Default Remote & Ad-Hoc SSH Fallback**: When `@<remote>` is omitted, falls back to `@prod` or the first registered remote in `/@*/remote.yaml`; fails fast if zero remotes are registered. When `@<remote>` matches a registered capsule, uses `host` from `remote.yaml`; otherwise treats `@<user@host>` as a direct SSH destination.
- **Pre-Flight Local Image Verification**:
  - Executes `docker image inspect` locally for every target `<image>` prior to opening an SSH session, reporting `<os>/<arch>` and uncompressed size while failing fast if any image does not exist locally.
- **Gzip-Compressed Single-Stream Pipeline**:
  - Executes a single `docker save -- <images...>` stream (deduplicating shared layers across multiple images), compresses in-process via Go `compress/gzip`, and pipes directly into `ssh -o StrictHostKeyChecking=accept-new <host> "gzip -dc | docker load"`.
  - **Integrity Guard on Source Error**: Finalizes the gzip trailer only when `docker save` exits cleanly (`Exit Code 0`), ensuring remote `gzip -dc` rejects truncated archives if local export fails mid-stream.
  - **Remote Execution Guard**: `oops rx` explicitly rejects forwarding `push` (`oops rx push`) because image streaming originates from the local workstation.

### 4. Remote Server Management & Execution Commands
- **List Remotes (`oops remote list`)**: Discovers and prints all registered environments by reading `/@*/remote.yaml`.
- **Remote Setup (`oops remote setup [@<remote>]`)**: Installs or upgrades `docker-compose-plugin` and `oops` CLI binary to the latest version on the remote server over SSH.
- **Remote Repair (`oops remote repair [@<remote>]` / `oops remote doctor`)**: Audits and repairs workspace directory hierarchy and missing blueprint files on both the local capsule and the remote server.
- **Remove Remote (`oops remote remove @<remote>`)**: Deletes the local `/@<remote>/` directory.
- **Remote Execute (`oops rx [@<remote>] <oops-cmd> [args...]`)**: Forwards and executes `oops` subcommands on the remote server inside the target workspace directory via SSH (e.g. `oops rx ps` -> executes `oops ps` on server).

### 5. Self-Healing Workspace Invariant
- **Automatic Idempotent Directory Guarantee**: All remote delivery operations (`oops remote push`, `oops deploy`, `oops remote pull`, `oops remote connect`, `oops remote repair`) ensure the standard Oopsbox directory structure (`<remotePath>/{config,data,backups}`) exists on the remote host before executing file operations.
- **Local Capsule Blueprint Backfill**: Operations backfill missing core manifests (`compose.yaml`, `oops.yaml`, `.oopsallow`, `.env`, `config/`) idempotently without overwriting customized user files.

---

## Interface & Data Contracts

### CLI Subcommands Specification

| Command | Arguments / Flags | Description |
| :--- | :--- | :--- |
| `oops remote connect` | `@<remote>[:<path>] [path] [--path <p>]` | Connects to remote host, auto-bootstraps environment, initializes capsule with blueprints, writes `/@<host>/remote.yaml` |
| `oops remote setup` | `[@<remote>]` | Installs or upgrades `docker-compose-plugin` and `oops` CLI to the latest version on the remote server |
| `oops remote repair` | `[@<remote>]` | Audits and repairs directory structure and blueprint manifests on local capsule and remote server (alias: `doctor`) |
| `oops remote push` | `[/<stack1>,/<stack2>] [@<remote>]` | Streams manifests and capsule overlay to remote server (filtered by `.oopsallow`; pure delivery, no auto-start) |
| `oops remote pull` | `[/<stack1>,/<stack2>] [@<remote>]` | Downloads remote configs and manifests into local capsule `/@<remote>/` (filtered by `.oopsallow`) |
| `oops deploy` | `[/<stack1>,/<stack2>] [@<remote>]` | Exact ergonomic alias for `oops remote push` |
| `oops push` | `<image>... [@<remote>] [-r, --remote <remote>]` | Streams local Docker images compressed with gzip over SSH directly into remote `docker load` |
| `oops remote list` | *(none)* | Discovers and lists all registered remotes |
| `oops remote remove` | `@<remote>` | Removes registered remote capsule directory `/@<remote>/` |
| `oops rx` | `[@<remote>] <oops-cmd> [args...]` | Forwards oops command over SSH to remote target (e.g. `oops rx up /crm`, `oops rx ps`) |

---

## Dependency & Blast-Radius Matrix

- **Upstream Callers**: Developer terminal (`oops remote`, `oops deploy`, `oops push`, `oops rx`).
- **Downstream Dependencies**: Local Docker CLI (`docker image inspect`, `docker save`), native SSH client (`ssh`, `scp`), remote Docker daemon (`docker load`).
- **Bounded Blast Radius**:
  - `cmd/remote.go`: CLI commands for remote server management, `connect`, `push`, `pull`, `list`, `remove`.
  - `cmd/deploy.go`: CLI command for streaming deployment (delegates to push).
  - `cmd/push.go`: CLI command for direct SSH container image streaming (`oops push`).
  - `cmd/rx.go`: CLI command for remote command forwarding.
  - `internal/remote/`: Connection resolver, remote config loader, SSH tar and Docker image streamer.
  - `internal/sync/`: `.oopsallow` whitelist filter engine for bidirectional sync.

---

## Verification & Acceptance Criteria

- **Targeted Test Command**: `go test -v -race ./cmd/... ./internal/remote/... ./internal/sync/...`
- **Acceptance Scenarios**:
  - `oops remote connect @prod` connects to remote, verifies state, and initializes `remote.yaml`, `compose.yaml`, `oops.yaml`, and `.oopsallow` from blueprints if fresh.
  - `oops remote list` accurately lists all directories matching `/@*/remote.yaml`.
  - `oops remote push @prod` / `oops deploy @prod` streams selective stack/services and capsule overlay without running `docker compose up -d`.
  - `oops remote pull @prod` downloads remote configs matching `.oopsallow` into `/@prod/` without downloading `data/` or `backups/`.
  - `oops push myapp:latest @prod` verifies `myapp:latest` locally via `docker image inspect` and streams the gzip-compressed `docker save` archive over SSH into remote `docker load` from any local directory.
