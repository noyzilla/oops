---
name: oops
description: >-
  Configure, develop, tunnel, and deploy applications on Oops and Oopsbox. Use whenever
  a project uses oops, oopsbox, <service>.oops or *.web.oops domains, compose.<stack>.yaml
  manifests, shared local services (mysql.oops, postgres.oops, redis.oops), direct SSH
  container image streaming (oops push), remote capsule deployment (oops deploy, oops rx @remote),
  or secure remote database tunneling (oops tunnel).
---

# Oops & Oopsbox Application Integration Guide

`oops` is a multi-stack Docker Compose orchestrator, embedded DNS daemon, and zero-Git SSH deployment CLI. `oopsbox` (`~/oopsbox` on developer workstations, `/opt/oopsbox` on servers) is the shared turnkey infrastructure workspace providing local HTTPS (`*.web.oops`), automatic `<service>.oops` DNS resolution, segmented networks, shared databases/storage, and remote server capsules (`/@<remote>/`).

## Non-Negotiable Rules for AI Agents

- **Reuse Oopsbox Shared Services**: Do NOT add standalone MySQL, PostgreSQL, Redis, Caddy, Mailpit, or SeaweedFS containers to an application repository when running on `oopsbox`. Connect to existing `oopsbox` services over `<service>.oops` DNS and segmented networks.
- **Strict `.yaml` Extension**: `oops` only discovers `.yaml` files (`compose.yaml`, `compose.<stack>.yaml`, `oops.yaml`). Never create `docker-compose.yml`, `compose.yml`, or `*.yml` files for Oops stacks.
- **Zero External Registry Required**: Unless the project explicitly uses GHCR/GAR/Docker Hub, stream locally built images directly to remote hosts over SSH via `oops push <image> @<remote>` instead of configuring external container registries.
- **Pure Delivery vs Execution**: `oops push` transfers Docker images and `oops deploy` transfers Compose/config manifests; neither auto-restarts remote containers. Always run `oops rx @<remote> up /<stack>` (or `update`) to apply changes on the remote host.
- **Run From Any Project Directory**: `oops` automatically resolves the active `oopsbox` workspace via `-C/--dir`, `~/.oops/active_box`, `OOPSBOX_DIR`, `~/oopsbox`, or `/opt/oopsbox`. Commands like `oops push`, `oops rx`, `oops db`, and `oops tunnel` work directly from application repositories.

---

## Service Discovery, DNS & Networks

### DNS Hostname Conventions
- **Local & Inter-Container (`<service>.oops`)**: Every Compose service running inside `oopsbox` is automatically resolvable on both the host workstation and across attached containers as `<service>.oops`:
  - `mysql.oops:3306`
  - `postgres.oops:5432`
  - `redis.oops:6379`
  - `host.oops` (workstation host gateway) / `vm.oops` (container VM)
- **Custom & Wildcard Hostnames**:
  - Exact match: `hostname: myapp.oops` (or label `oops.dns.hostname: myapp.oops`) resolves `myapp.oops` to the container IP.
  - Wildcard match: Leading dot `hostname: .myapp.oops` resolves both `myapp.oops` and `*.myapp.oops`.
- **Local Trusted HTTPS (`*.web.oops`)**:
  - Attach web services to `oops_edge` and route `https://<app>.web.oops` to `<service>.oops:<port>` in `~/oopsbox/config/caddy/Caddyfile` (or modular Caddy snippet).
- **Remote Tunnel DNS (`<service>.<remote>`)**:
  - Active `oops tunnel` connections register Single-TLD domains `<service>.<remote>:<port>` (e.g. `mysql.prod:3306`, `redis.prod:6379`) without binding or colliding on `localhost` ports.

### Segmented Docker Networks
Attach each service strictly to the networks it requires (least privilege):
- `oops_default`: Default isolated sandbox network.
- `oops_edge`: Public/local ingress network shared with Caddy Edge Proxy.
- `oops_db`: Internal database network (`mysql`, `postgres`, `redis`).
- `oops_storage`: Object storage network (`seaweedfs`).

### Provisioning Isolated Databases
Provision per-app databases and least-privilege credentials via `oops db`:
```bash
# Relational DB name allows at most one underscore (e.g. myapp or myapp_prod)
oops db mysql create myapp
oops db postgres create myapp

# Redis uses key-prefix ACL namespace (~myapp:*) with +@all -@dangerous +info
oops db redis create myapp

# Inspect or rotate credentials
oops db mysql list
oops db mysql passwd myapp
```

---

## Writing an Application Stack (`compose.<stack>.yaml`)

Keep an application's Oops stack template in the app repo (e.g. `deployments/oops/compose.<app>.yaml`) and place active manifests in `~/oopsbox/compose.<app>.yaml` (local) or `~/oopsbox/@<remote>/compose.<app>.yaml` (remote-specific).

```yaml
x-oops-stack:
  - myapp-api
  - myapp-worker

services:
  myapp-api:
    extends:
      file: common.yaml
      service: common-logging
    image: myapp:latest
    container_name: myapp-api
    hostname: myapp-api.oops
    restart: unless-stopped
    environment:
      - TZ=Asia/Bangkok
      - DATABASE_URL=postgres://myapp:${MYAPP_DB_PASSWORD}@postgres.oops:5432/myapp
      - REDIS_ADDR=redis.oops:6379
    volumes:
      - ./data/myapp:/data
    networks:
      - oops_default
      - oops_edge
      - oops_db
    labels:
      oops.enable: "true"
      oops.health.url: "http://127.0.0.1:8080/health"

  myapp-worker:
    extends:
      file: common.yaml
      service: common-logging
    image: myapp:latest
    container_name: myapp-worker
    hostname: myapp-worker.oops
    restart: unless-stopped
    command: ["./worker"]
    networks:
      - oops_default
      - oops_db

networks:
  oops_edge:
    external: true
  oops_db:
    external: true
```

### Stack Registration & Persistence Rules
- **`x-oops-stack` Auto-Start Whitelist**: Add `- /<app>` to `x-oops-stack:` in `~/oopsbox/compose.yaml` (or `~/oopsbox/@<remote>/compose.yaml`) if `/<app>` should boot automatically on `oops up` and be included in default `oops deploy @<remote>`.
- **Storage & Config Separation**:
  - Versioned config files belong in `config/<service>/` (synced when permitted by `.oopsallow`).
  - Live runtime state and sealed secrets belong in `data/<service>/` (never synced by `oops remote pull`).

---

## Local Operations CLI Reference

```bash
# Start default x-oops-stack, a specific stack, or a single service
oops up
oops up /myapp
oops up /myapp/myapp-api

# Wildcard targeting (prefix.., ..suffix, ..substring..)
oops restart myapp..
oops logs ..worker -f

# Stop all except core stacks, or switch active stack
oops stop -x /edge -x /db
oops switch /myapp

# Inspect status and live telemetry
oops ps
oops stats --no-stream
```

---

## Remote Deployment & Direct SSH Image Push

Remote environments live in capsules under `~/oopsbox/@<remote>/` (`remote.yaml`, `compose.yaml`, `oops.yaml`, `.env`, `.oopsallow`).

### Connect or Inspect Remotes
```bash
oops remote list
oops remote connect @prod:~/oopsbox
```

### Standard Build -> Push Image -> Deploy Manifests -> Start Flow
Execute from the application repository when deploying new code and stack updates to `@<remote>`:

```bash
# Build image matching remote CPU architecture (arm64 or amd64)
docker build -t myapp:latest .
# Or cross-build when local arch differs from remote server:
docker buildx build --platform linux/amd64 -t myapp:latest --load .

# Stream local Docker image(s) compressed over SSH directly into remote Docker daemon
oops push myapp:latest @prod

# Stream stack & capsule manifests to remote (run if compose/config/.env changed)
oops deploy /myapp @prod

# Start or recreate services on remote server over SSH
oops rx @prod up /myapp

# Verify remote container health and logs
oops rx @prod ps
oops rx @prod logs myapp-api --tail 50
```

### Remote Execution (`oops rx`)
`oops rx [@<remote>] <cmd>` runs any operational `oops` command on the remote host inside its `oopsbox` directory:
```bash
oops rx @prod ps
oops rx @prod restart /myapp
oops rx @prod db postgres create myapp
oops rx @prod backup-db
```

---

## Secure Remote Database & Service Tunneling (`oops tunnel`)

Access remote databases or internal services without exposing public ports on the server and without binding ports on local `localhost`:

```bash
# Start tunnel using default services configured in /@<remote>/remote.yaml
oops tunnel @prod

# Or specify target services explicitly (ports auto-detected from remote containers)
oops tunnel up @prod postgres redis
oops tunnel up @prod --mesh

# Connect from local apps or DB clients via Single-TLD DNS:
#   postgres.prod:5432
#   redis.prod:6379

# Inspect or stop active tunnels
oops tunnel list
oops tunnel down @prod
```
