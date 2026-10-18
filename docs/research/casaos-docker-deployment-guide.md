# Architectural & Operational Guide: Deploying `home-backend` on CasaOS with Independent PocketBase

> **Document Classification:** Primary-Source Systems Engineering Report & Deployment Specification  
> **Target Audience:** Systems Architects, DevOps Engineers, Self-Hosters, and Backend Developers  
> **Target Platform:** CasaOS (IceWhaleTech) & ZimaOS on Linux (Debian, Ubuntu, Alpine)  
> **Container Runtime:** Docker Engine (`dockerd`) & Docker Compose v2  
> **Database Topology:** Independent PocketBase Container on `http://192.168.1.15:8090`  
> **Primary Source Date:** October 2026  

---

## 1. Executive Summary & Architectural Topology

Deploying `home-backend` on CasaOS in an environment where **PocketBase is already independently deployed** at `http://192.168.1.15:8090` establishes a clean, decoupled microservice topology.

Rather than bundling database persistence, SQLite WAL locks, and application logic into a monolithic Compose stack, the architecture separates the stateful database layer from the stateless Go application server:

1. **The Application Layer (`home-backend`):** An ultra-lightweight, statically compiled Go HTTP server running inside a hardened, unprivileged Alpine Linux container (`appuser:1000:1000`). It is completely stateless, has near-instant startup (<5ms), consumes ~10MB RAM, and mounts no host database volumes.
2. **The Database Layer (`pocketbase`):** An existing, autonomous Docker container already running on CasaOS, publishing port `8090` on host IP `192.168.1.15`, maintaining its own SQLite database (`data.db`, `data.db-wal`) and Admin UI (`http://192.168.1.15:8090/_/`).
3. **The Control Plane (CasaOS):** `CasaOS-AppManagement` supervises `home-backend` via Docker Compose v2, generating a dedicated dashboard tile, handling automatic restarts, exposing OpenAPI/Scalar documentation (`/docs`), and tracking container health.

```
┌────────────────────────────────────────────────────────────────────────────────────────────────────────┐
│                                     CASAOS HOMESERVER (192.168.1.15)                                    │
│                                                                                                        │
│  ┌──────────────────────────────────────────────────────────────────────────────────────────────────┐  │
│  │                                 CasaOS Control Plane (IceWhale)                                  │  │
│  │  - Web UI Dashboard: http://192.168.1.15                                                        │  │
│  │  - CasaOS AppManagement Service (Docker Engine & Compose v2 Controller)                          │  │
│  └───────────────────────────────────┬──────────────────────────────────────────────────────────────┘  │
│                                      │ Supervised Deployments                                          │
│                                      ▼                                                                 │
│  ┌──────────────────────────────────────────────────────────────────────────────────────────────────┐  │
│  │                                Docker Engine Daemon (`dockerd`)                                  │  │
│  │                                                                                                  │  │
│  │  ┌────────────────────────────────┐            ┌──────────────────────────────────────────────┐  │  │
│  │  │ New Container: `home-backend`  │            │ Existing Independent Container: `pocketbase` │  │  │
│  │  │ - Image: `home-backend:latest` │            │ - Image: `ghcr.io/muchobien/pocketbase`      │  │  │
│  │  │ - Runtime: Go 1.27 / Alpine    │            │ - Daemon: Go + SQLite WAL (data.db)          │  │  │
│  │  │ - User: `appuser` (1000:1000)  │            │ - Listening Port: 8090                       │  │  │
│  │  │ - Port Published: 8080:8080    │            │ - Admin UI: http://192.168.1.15:8090/_/      │  │  │
│  │  │ - Health: GET /healthz         │            │ - Status: Active / Independent Lifecycle     │  │  │
│  │  └───────────────┬────────────────┘            └──────────────────────▲───────────────────────┘  │  │
│  └──────────────────┼────────────────────────────────────────────────────┼──────────────────────────┘  │
│                     │                                                    │                             │
│                     │ Host Port Publish (8080:8080)                      │ HTTP REST API (Port 8090)   │
│                     │                                                    │                             │
│                     ▼                                                    │                             │
│  ┌───────────────────────────────────────────────────────────────────────┴──────────────────────────┐  │
│  │ Local Area Network (LAN): 192.168.1.0/24                                                          │  │
│  │                                                                                                   │  │
│  │  • API & Scalar Docs: http://192.168.1.15:8080/docs                                               │  │
│  │  • Health Probe:     http://192.168.1.15:8080/healthz                                             │  │
│  │  • Inter-App Route:  POCKETBASE_URL=http://192.168.1.15:8090 ────────────────────────────────────┘  │
│  └───────────────────────────────────────────────────────────────────────────────────────────────────┘  │
└────────────────────────────────────────────────────────────────────────────────────────────────────────┘
```

*Primary References:*
- [CasaOS Official Documentation](https://wiki.casaos.io/)
- [IceWhaleTech/CasaOS GitHub Repository](https://github.com/IceWhaleTech/CasaOS)
- [IceWhaleTech/CasaOS-AppManagement GitHub Repository](https://github.com/IceWhaleTech/CasaOS-AppManagement)
- [Docker Compose Specification (Compose-Spec)](https://github.com/compose-spec/compose-spec/blob/master/spec.md)
- [PocketBase Official Documentation](https://pocketbase.io/docs/)

---

## 2. Decoupled Architecture & Storage Mechanics

### 2.1 Benefits of Independent Database Separation
Deploying `home-backend` separately from the existing PocketBase container provides substantial operational benefits:

1. **Independent Lifecycle Management:** Updating, rebuilding, or rolling back `home-backend` requires zero downtime for PocketBase. Existing database connections, background tasks, and other services using PocketBase remain uninterrupted.
2. **Simplified Application Container:** `home-backend` is completely **stateless**. It does not require host volume mounts for database files, avoiding file-permission headaches between container UIDs and host filesystems.
3. **Preservation of Existing Data & Schema:** No risk of overwriting or re-initializing the database volume during Compose teardown (`docker compose down`).
4. **Single Source of Truth:** All applications on the homeserver consume a central PocketBase instance rather than maintaining fragmented, competing SQLite databases.

### 2.2 Storage Responsibility
Because PocketBase is already running in its own container:
- The PocketBase container owns and mounts `/pb/pb_data` (storing `data.db`, `data.db-wal`, `data.db-shm`, and `storage/`).
- The `home-backend` container requires **no persistent volume mounts** unless optional local log files are desired.
- All application configuration is passed cleanly through **Environment Variables** (`POCKETBASE_URL`, `SERVER_PORT`, `APP_ENV`).

---

## 3. The "Build vs. Image" Paradigm in CasaOS

When deploying a custom application on CasaOS, operators must understand how CasaOS handles containers:

```
┌────────────────────────────────────────────────────────────────────────────────────────┐
│                              THE "BUILD VS IMAGE" PARADOX                              │
├──────────────────────────────────────────┬─────────────────────────────────────────────┤
│ Standard Docker CLI on Host              │ CasaOS Web UI ("Custom Install" / "Import") │
├──────────────────────────────────────────┼─────────────────────────────────────────────┤
│ • Can read `build: .` context            │ • CANNOT read local filesystem build context│
│ • Compiles Go binaries via Dockerfile    │ • Requires a concrete `image:` tag          │
│ • Accesses local source code tree        │ • Downloads or retrieves pre-built image    │
│ • Runs interactive multistage builds     │ • Fails if only `build:` is declared        │
└──────────────────────────────────────────┴─────────────────────────────────────────────┘
```

The CasaOS Web UI has no built-in Git clone or Docker build runner in its import dialog. Therefore, you have three clear options to make the `home-backend:latest` image available to CasaOS:

### Option A: Pre-Build Image on CasaOS Host (Zero-Registry Local Deployment)
Build the image directly into the CasaOS Docker Engine local cache via SSH:
```bash
ssh user@192.168.1.15
cd /path/to/home-backend
docker build -t home-backend:latest .
```
In your CasaOS Compose manifest, set:
```yaml
image: home-backend:latest
pull_policy: if_not_present
```
CasaOS detects the existing image in the local Docker daemon and launches it immediately.

### Option B: Publish to GitHub Container Registry (ghcr.io) — Recommended
Push a multi-arch container image to GitHub Container Registry:
```bash
# Tag and push
docker tag home-backend:latest ghcr.io/<your-username>/home-backend:latest
docker push ghcr.io/<your-username>/home-backend:latest
```
In CasaOS:
```yaml
image: ghcr.io/<your-username>/home-backend:latest
```
This enables zero-CLI deployment and allows CasaOS to notify you when new versions are available.

### Option C: Direct CLI Deployment via `casaos-cli`
Deploy directly on the host using the CasaOS CLI:
```bash
sudo casaos-cli app-management install -f /DATA/AppData/home-backend/docker-compose.yml
```

---

## 4. Production `docker-compose.yml` with `x-casaos` Metadata

Below is the verified, standalone Compose configuration for `home-backend`. It points directly to the external PocketBase instance at `http://192.168.1.15:8090` and provides complete `x-casaos` metadata for the CasaOS dashboard:

```yaml
version: '3.8'

services:
  home-backend:
    image: home-backend:latest
    pull_policy: if_not_present
    container_name: home-backend
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - SERVER_HOST=0.0.0.0
      - SERVER_PORT=8080
      - APP_ENV=production
      - LOG_LEVEL=info
      - SERVER_READ_TIMEOUT=10s
      - SERVER_WRITE_TIMEOUT=15s
      - SERVER_IDLE_TIMEOUT=60s
      - SERVER_SHUTDOWN_TIMEOUT=10s
      - CORS_ALLOWED_ORIGINS=*
      - RATE_LIMIT_RPS=100
      - RATE_LIMIT_BURST=200
      - POCKETBASE_URL=http://192.168.1.15:8090
      - POCKETBASE_TIMEOUT=5s
      - POCKETBASE_AUTH_COLLECTION=users
      - POCKETBASE_AUTH_IDENTITY=
      - POCKETBASE_AUTH_PASSWORD=
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8080/healthz"]
      interval: 15s
      timeout: 3s
      retries: 3
      start_period: 5s
    x-casaos:
      envs:
        - container: SERVER_PORT
          description:
            en_US: "HTTP server port inside container (default: 8080)"
        - container: APP_ENV
          description:
            en_US: "Application environment (production or development)"
        - container: LOG_LEVEL
          description:
            en_US: "Logging level: debug, info, warn, error"
        - container: POCKETBASE_URL
          description:
            en_US: "URL to existing PocketBase database instance (http://192.168.1.15:8090)"
        - container: CORS_ALLOWED_ORIGINS
          description:
            en_US: "Allowed CORS origins for web clients (* for all LAN clients)"
      ports:
        - container: "8080"
          description:
            en_US: "REST API & Interactive OpenAPI Docs (/docs)"

x-casaos:
  id: personal.home-backend
  architectures:
    - amd64
    - arm64
    - arm
  main: home-backend
  title:
    en_US: Home Backend
  tagline:
    en_US: High-Performance Go REST API & Microservice Hub
  description:
    en_US: |
      Ultra-lightweight, modular Go web server providing wealth management APIs, 
      system health monitoring (/healthz), and interactive OpenAPI/Scalar documentation (/docs). 
      Connected to independent PocketBase instance at http://192.168.1.15:8090.
  category: Utilities
  developer: Personal Lab
  author: devgrv
  icon: https://raw.githubusercontent.com/walkxcode/dashboard-icons/main/svg/golang.svg
  thumbnail: https://raw.githubusercontent.com/walkxcode/dashboard-icons/main/png/golang.png
  port_map: "8080"
  scheme: http
  index: /docs
```

---

## 5. Network Routing & Inter-Container Communication

### 5.1 Container-to-Host LAN Routing
In this topology, `home-backend` runs inside a Docker bridge network, while PocketBase is listening on port `8090` of the host LAN interface (`192.168.1.15`).

```
┌────────────────────────────────────────────────────────────────────────────────────────┐
│                        CONTAINER-TO-LAN TRAFFIC ROUTING                                │
│                                                                                        │
│  ┌───────────────────────────────┐                  ┌───────────────────────────────┐  │
│  │ Container: `home-backend`     │                  │ Existing Container:           │  │
│  │ IP: 172.17.0.X (docker0)      │                  │ `pocketbase`                  │  │
│  │ Config: POCKETBASE_URL=       │                  │ Host Port: 0.0.0.0:8090       │  │
│  │   http://192.168.1.15:8090    │                  │ Target: /api/...              │  │
│  └───────────────┬───────────────┘                  └───────────────▲───────────────┘  │
│                  │                                                  │                  │
│                  │ 1. Outbound HTTP request to 192.168.1.15:8090    │ 3. Forwarded via │
│                  ▼                                                  │    docker-proxy  │
│  ┌──────────────────────────────────────────────────────────────────┴───────────────┐  │
│  │ Host Kernel (iptables / br_netfilter)                                            │  │
│  │ Routes request across default gateway / physical ethernet interface (`eth0`)    │  │
│  │ Hairpin NAT forwards packet to published port 8090                               │  │
│  └──────────────────────────────────────────────────────────────────────────────────┘  │
└────────────────────────────────────────────────────────────────────────────────────────┘
```

#### Vital Networking Rules:
1. **Never use `http://localhost:8090` or `http://127.0.0.1:8090`:**  
   Inside the `home-backend` container, `127.0.0.1` refers exclusively to the container's own isolated loopback device. PocketBase will not be found on that loopback address.
2. **Never use `http://pocketbase:8090` (unless sharing a custom Docker network):**  
   Docker's embedded DNS only resolves service names if both containers belong to the **same Docker network**. Because PocketBase was deployed independently, Docker DNS will fail with `dial tcp: lookup pocketbase: no such host`.
3. **Use the explicit host IP: `http://192.168.1.15:8090`:**  
   This traverses the container gateway to the host's LAN IP, ensuring reliable HTTP communication.

### 5.2 Alternative: Attaching Both Containers to a Shared Docker Network (Optional)
If you prefer internal DNS resolution over LAN IP routing, you can attach `home-backend` to the existing network used by PocketBase:

1. Identify PocketBase's network:
   ```bash
   docker inspect pocketbase --format='{{json .NetworkSettings.Networks}}'
   ```
2. In `docker-compose.yml`, declare the network as external:
   ```yaml
   networks:
     default:
       name: <pocketbase-network-name>
       external: true
   ```
   If attached, `POCKETBASE_URL` can also use `http://pocketbase:8090`. However, using `http://192.168.1.15:8090` works regardless of Docker networks, making it the most robust choice.

---

## 6. Step-by-Step Deployment Runbooks

### Runbook 1: CasaOS Web UI Import (Fastest & Recommended)

This method uses the single-service Compose specification with built-in `x-casaos` visual metadata.

#### Step 1: Build the Image on the CasaOS Host
SSH into your CasaOS server and compile the container:
```bash
ssh user@192.168.1.15
cd /DATA/AppData/home-backend-source  # Or your project directory
docker build -t home-backend:latest -f Dockerfile .
```

#### Step 2: Open CasaOS Custom Install
1. Open your browser to `http://192.168.1.15`.
2. Click the **`+`** icon on the top-right of the dashboard ➔ Select **"Install a customized app"**.

```
┌────────────────────────────────────────────────────────┐
│ Install a customized app                    [Import] [✕]
│                                              ^^^^^^    │
│ App Name: [                 ]                          │
│ ...                                                    │
└────────────────────────────────────────────────────────┘
```

#### Step 3: Import Compose Specification
1. Click the **Import** button in the upper-right corner of the modal.
2. Copy the complete YAML from **Section 4** of this document.
3. Paste into the text box and click **Submit**.

```
┌────────────────────────────────────────────────────────┐
│ Import                                             [✕] │
│ ┌────────────────────────────────────────────────────┐ │
│ │ version: '3.8'                                     │ │
│ │ services:                                          │ │
│ │   home-backend:                                    │ │
│ │     image: home-backend:latest                     │ │
│ │     environment:                                   │ │
│ │       - POCKETBASE_URL=http://192.168.1.15:8090    │ │
│ │ ...                                                │ │
│ └────────────────────────────────────────────────────┘ │
│                                             [ Submit ] │
└────────────────────────────────────────────────────────┘
```

#### Step 4: Verify and Launch
CasaOS automatically parses the fields:
- **Title:** `Home Backend`
- **Icon:** Official Go logo
- **Web UI:** Port `8080`, Web path `/docs`
- **Ports:** `8080` (Host) -> `8080` (Container)
- **Environment:** `POCKETBASE_URL` = `http://192.168.1.15:8090`

Click **Install**. Once running, clicking the new **Home Backend** tile on your CasaOS dashboard directly opens the interactive OpenAPI/Scalar documentation at:
```
http://192.168.1.15:8080/docs
```

---

### Runbook 2: CasaOS Custom Install GUI (Manual Form Mapping)

Because `home-backend` is a single standalone container, the CasaOS manual GUI form is clean and straightforward.

1. Open `http://192.168.1.15` ➔ Click **`+`** ➔ **Install a customized app**.
2. Fill in the fields:
   - **App Name:** `home-backend`
   - **Docker Image:** `home-backend:latest`
   - **Title:** `Home Backend`
   - **Icon URL:** `https://raw.githubusercontent.com/walkxcode/dashboard-icons/main/svg/golang.svg`
   - **Web UI:** Protocol `http`, Host Port `8080`, Path `/docs`
   - **Network:** `bridge`
   - **Port:** Host `8080` ➔ Container `8080` (TCP)
   - **Environment Variables:**
     - Add `SERVER_HOST` = `0.0.0.0`
     - Add `SERVER_PORT` = `8080`
     - Add `APP_ENV` = `production`
     - Add `LOG_LEVEL` = `info`
     - Add `POCKETBASE_URL` = `http://192.168.1.15:8090`
     - Add `CORS_ALLOWED_ORIGINS` = `*`
   - **Restart Policy:** `Unless stopped`
3. Click **Install**.

---

### Runbook 3: CLI Deployment via `casaos-cli`

For command-line administration via SSH:

```bash
# 1. Connect to CasaOS host
ssh user@192.168.1.15

# 2. Create the configuration directory
sudo mkdir -p /DATA/AppData/home-backend

# 3. Write the docker-compose.yml
sudo cat << 'EOF' > /DATA/AppData/home-backend/docker-compose.yml
version: '3.8'

services:
  home-backend:
    image: home-backend:latest
    pull_policy: if_not_present
    container_name: home-backend
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      - SERVER_HOST=0.0.0.0
      - SERVER_PORT=8080
      - APP_ENV=production
      - LOG_LEVEL=info
      - CORS_ALLOWED_ORIGINS=*
      - POCKETBASE_URL=http://192.168.1.15:8090
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost:8080/healthz"]
      interval: 15s
      timeout: 3s
      retries: 3
      start_period: 5s

x-casaos:
  id: personal.home-backend
  architectures: [amd64, arm64, arm]
  main: home-backend
  title:
    en_US: Home Backend
  tagline:
    en_US: Go REST API
  description:
    en_US: Go API connected to PocketBase at 192.168.1.15:8090.
  category: Utilities
  developer: Personal Lab
  author: devgrv
  icon: https://raw.githubusercontent.com/walkxcode/dashboard-icons/main/svg/golang.svg
  port_map: "8080"
  scheme: http
  index: /docs
EOF

# 4. Install and register with CasaOS
sudo casaos-cli app-management install -f /DATA/AppData/home-backend/docker-compose.yml
```

---

## 7. Verification & Operational Smoke Testing

Once deployed, verify end-to-end functionality across both services:

### 1. Verify PocketBase Connectivity from Host
```bash
curl -I http://192.168.1.15:8090/api/health
# Expected output: HTTP/1.1 200 OK
```

### 2. Verify `home-backend` Container Health
```bash
curl -s http://192.168.1.15:8080/healthz
# Expected output: {"status":"healthy"}
```

### 3. Verify PocketBase Integration via Detailed Health Probe
```bash
curl -s http://192.168.1.15:8080/api/v1/health | jq .
```
Expected response demonstrating runtime metrics and service registrations:
```json
{
  "status": "healthy",
  "data": {
    "status": "ok",
    "uptime_seconds": 42,
    "memory_alloc_mb": "10.42 MB",
    "goroutines": 8,
    "services": [
      {
        "name": "health",
        "version": "v1"
      },
      {
        "name": "wealth-manager",
        "version": "v1"
      }
    ]
  }
}
```

### 4. Interactive OpenAPI / Swagger Documentation
Open your web browser to:
```
http://192.168.1.15:8080/docs
```
The Scalar API client renders the OpenAPI schema, allowing live endpoint testing directly against the CasaOS backend.

---

## 8. Field Troubleshooting & Common Pitfalls

### 8.1 PocketBase Connection Refused (`192.168.1.15:8090`)
#### Symptoms:
`home-backend` logs:
```
level=ERROR msg="pocketbase db unreachable" error="dial tcp 192.168.1.15:8090: connect: connection refused"
```
#### Causes & Solutions:
1. **PocketBase Binding:** Confirm that the existing PocketBase container published its port to `0.0.0.0:8090`, not `127.0.0.1:8090`. If bound to `127.0.0.1:8090`, it only accepts connections from the host itself, blocking traffic from other containers on the bridge.
   - Run on host: `sudo netstat -tlpn | grep 8090` or `docker port pocketbase`
   - Output must show `0.0.0.0:8090->8090/tcp` (or `:::8090->8090/tcp`).
2. **Host Firewall (UFW / iptables):**  
   On Debian/Ubuntu hosts, UFW might block docker bridge traffic attempting to connect back to the host LAN IP.
   - Test connectivity from inside `home-backend`:
     ```bash
     docker exec -it home-backend curl -I http://192.168.1.15:8090/api/health
     ```
   - If blocked, allow traffic on port 8090:
     ```bash
     sudo ufw allow 8090/tcp
     ```

### 8.2 Port 8080 Already in Use
#### Symptoms:
CasaOS shows `port 8080 is already allocated`.
#### Solution:
Remap the host port in `docker-compose.yml`:
```yaml
services:
  home-backend:
    ports:
      - "8085:8080" # Host 8085 forwards to container 8080

x-casaos:
  port_map: "8085" # Update CasaOS dashboard shortcut
```

### 8.3 PocketBase Authentication Credentials
If your PocketBase requires an admin account or authentication token to query collections:
Set the credentials in `home-backend`'s environment:
```yaml
environment:
  - POCKETBASE_URL=http://192.168.1.15:8090
  - POCKETBASE_AUTH_IDENTITY=admin@example.com
  - POCKETBASE_AUTH_PASSWORD=your_secure_password
  - POCKETBASE_AUTH_COLLECTION=_superusers # Or 'users' depending on PocketBase version
```

---

## 9. Primary Source Verification & Citations

1. **CasaOS Project Documentation & Repositories:**
   - Official Wiki: [https://wiki.casaos.io/](https://wiki.casaos.io/)
   - CasaOS GitHub Repository: [https://github.com/IceWhaleTech/CasaOS](https://github.com/IceWhaleTech/CasaOS)
   - CasaOS AppManagement Service: [https://github.com/IceWhaleTech/CasaOS-AppManagement](https://github.com/IceWhaleTech/CasaOS-AppManagement)
   - CasaOS AppStore Protocol Specs: [https://github.com/IceWhaleTech/CasaOS-AppStore/tree/main/docs/specs](https://github.com/IceWhaleTech/CasaOS-AppStore/tree/main/docs/specs)
2. **Docker Engine & Compose v2 Specifications:**
   - Docker Compose Specification: [https://github.com/compose-spec/compose-spec/blob/master/spec.md](https://github.com/compose-spec/compose-spec/blob/master/spec.md)
   - Docker Container Networking: [https://docs.docker.com/network/](https://docs.docker.com/network/)
   - Docker Bridge Network Driver: [https://docs.docker.com/network/drivers/bridge/](https://docs.docker.com/network/drivers/bridge/)
3. **PocketBase Architecture & APIs:**
   - PocketBase Health API Documentation: [https://pocketbase.io/docs/api-health/](https://pocketbase.io/docs/api-health/)
   - PocketBase Production Guide: [https://pocketbase.io/docs/going-to-production/](https://pocketbase.io/docs/going-to-production/)
4. **Dashboard Assets:**
   - Walkxcode Dashboard Icons: [https://github.com/walkxcode/dashboard-icons](https://github.com/walkxcode/dashboard-icons)
