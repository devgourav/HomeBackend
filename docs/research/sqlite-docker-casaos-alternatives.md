# Architectural Guide: Running SQLite in Docker on CasaOS Homeservers & Lightweight Database Alternatives

> **Document Classification:** Deep Primary-Source Engineering Report & Implementation Specification  
> **Target Audience:** Systems Architects, Self-Hosters, Homeserver Engineers, and Backend Developers  
> **Target Environments:** CasaOS (IceWhaleTech), Docker Engine / Compose v2, Linux (Debian/Ubuntu/Alpine)  
> **Primary Source Date:** September 2026

---

## 1. Executive Summary & The SQLite Docker Paradigm Paradox

A recurring question among homeserver operators using CasaOS is:  
*"How do I install an official SQLite Docker container from the App Store or Docker Hub to connect my apps to?"*

This question stems from a fundamental mental model misconception. In traditional relational database systems like PostgreSQL, MySQL, or MariaDB, the database engine is a **network server daemon** (`postgres`, `mysqld`) running as an independent process listening on a TCP/IP port (e.g., `5432` or `3306`). Client applications connect to this daemon over the network using specialized wire protocols.

**SQLite is fundamentally different:**
1. **SQLite is an embedded, in-process software library**, not a standalone client-server database engine. It has no network daemon, no background service process, and listens on no network ports.
2. The SQLite engine compiles directly into the client application binary (e.g., via Cgo, native Python `sqlite3`, Rust `rusqlite`, or Node.js `better-sqlite3`).
3. Running a container that *only* executes the SQLite engine makes no sense: once the container starts, there is no network listener to keep it running or accept remote connections. The process immediately terminates unless attached to an interactive shell or a wrapper daemon.

As stated directly in the official SQLite documentation:
> *"SQLite does not compete with client/server databases. SQLite competes with `fopen()`."*  
> — [SQLite.org: Appropriate Uses For SQLite](https://www.sqlite.org/whentouse.html)

### How SQLite Is Actually Run with Docker on CasaOS

There are three legitimate architectural patterns for utilizing SQLite in containerized homeserver environments like CasaOS:

```
┌─────────────────────────────────────────────────────────────────────────────────────────┐
│                                    CASAOS HOMESERVER                                    │
│                                                                                         │
│  ┌───────────────────────────────┐               ┌───────────────────────────────────┐  │
│  │ Pattern A: Embedded App       │               │ Pattern B: Web UI / Manager       │  │
│  │                               │               │                                   │  │
│  │  ┌─────────────────────────┐  │               │  ┌─────────────────────────────┐  │  │
│  │  │ Application Container   │  │               │  │ sqlite-web / Datasette      │  │  │
│  │  │ (Go / Node / Python)    │  │               │  │ Web UI Container            │  │  │
│  │  │   [SQLite Engine (C)]   │  │               │  │   [SQLite Engine (C)]       │  │  │
│  │  └────────────┬────────────┘  │               │  └──────────────┬──────────────┘  │  │
│  └───────────────┼───────────────┘               └─────────────────┼─────────────────┘  │
│                  │ Direct POSIX I/O                                │ Direct POSIX I/O   │
│                  ▼                                                 ▼                    │
│  ┌───────────────────────────────────────────────────────────────────────────────────┐  │
│  │ Host Storage: /DATA/AppData/<app-name>/data/app.db (-wal, -shm)                   │  │
│  │ (Local NVMe/SATA Filesystem: ext4 / btrfs / zfs)                                  │  │
│  └───────────────────────────────────────────────────────────────────────────────────┘  │
│                                                                                         │
│  ┌───────────────────────────────────────────────────────────────────────────────────┐  │
│  │ Pattern C: Network Daemon Wrapper (PocketBase / rqlite / libSQL sqld)             │  │
│  │                                                                                   │  │
│  │  ┌─────────────────────────────────────────────────────────────────────────────┐  │  │
│  │  │ Container: Embedded SQLite + HTTP/WebSocket/gRPC API Daemon                 │  │  │
│  │  │ Exposed Port (e.g., 8090, 4001, 8080) ◄─── External Clients Over LAN/Docker  │  │  │
│  │  └──────────────────────────────────────┬──────────────────────────────────────┘  │  │
│  │                                         ▼ Direct POSIX I/O                        │  │
│  │  Persistent Host Mount: /DATA/AppData/<wrapper>/data                              │  │
│  └───────────────────────────────────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Deep Dive: SQLite Core Architecture & Operational Physics

To operate SQLite reliably inside Docker containers on a homeserver, one must understand how it interacts with the underlying operating system kernel and storage devices.

### 2.1 In-Process Architecture vs. Client-Server Architecture

| Dimension | Client-Server RDBMS (PostgreSQL, MariaDB) | Embedded RDBMS (SQLite) |
| :--- | :--- | :--- |
| **Execution Model** | Separate server daemon process (`postgres`) | Linked library running inside the host application thread |
| **Communication** | TCP/IP sockets, Unix domain sockets, wire protocol | Direct memory calls via C API / FFI (function calls) |
| **Network Overhead** | Serialization, packetization, context switching (~1-5ms) | Zero network hop, nanosecond-level function calls |
| **Resource Isolation**| Database process memory is separate from application | Database cache resides within application process memory |
| **Administration** | Requires user roles, grants, connection pooling | Zero administration; single file on disk |

### 2.2 Concurrency, Locking, and the WAL Revolution

Historically, SQLite operated exclusively using a **rollback journal** (modes: `DELETE`, `TRUNCATE`, `PERSIST`). In rollback mode:
- Writing requires an exclusive lock on the entire database file.
- **Readers block writers, and writers block readers.**
- A slow read query will stall all incoming write transactions with an `SQLITE_BUSY` error.

Beginning with SQLite version 3.7.0, SQLite introduced **Write-Ahead Logging (WAL)**:
> *"WAL is significantly faster in most scenarios. WAL provides more concurrency as readers do not block writers and a writer does not block readers. Reading and writing can proceed concurrently."*  
> — [SQLite.org: Write-Ahead Logging (WAL)](https://www.sqlite.org/wal.html)

#### How WAL Mode Works:
1. Changes are not written directly to the database file (`app.db`). Instead, they are appended sequentially to an auxiliary write-ahead log file (`app.db-wal`).
2. A separate shared-memory file (`app.db-shm`) acts as an index into the `-wal` file so that reader processes know where to look for the most current page state.
3. Readers continue reading untouched pages from `app.db` while simultaneously reading uncommitted/committed changes from `app.db-wal` via `app.db-shm`.
4. Periodically (by default when the WAL reaches 1000 pages, or when manually triggered via `PRAGMA wal_checkpoint`), a **checkpoint** transfers pages from `-wal` back into the main `.db` file.

#### The Golden SQLite PRAGMA Configuration:
To make an application using SQLite production-grade inside a Docker container, execute these PRAGMAs immediately upon opening every connection:

```sql
-- 1. Enable Write-Ahead Logging for non-blocking concurrent reads & writes
PRAGMA journal_mode = WAL;

-- 2. Wait up to 5000 milliseconds when lock contention occurs instead of failing instantly
PRAGMA busy_timeout = 5000;

-- 3. In WAL mode, NORMAL synchronous provides full ACID durability against application crashes
--    and OS crashes on modern hardware while eliminating redundant fsync() calls.
PRAGMA synchronous = NORMAL;

-- 4. Enforce relational integrity (foreign keys are disabled by default in SQLite for legacy backwards compatibility)
PRAGMA foreign_keys = ON;

-- 5. Allocate 64MB of RAM for the pager cache (negative value specifies cache size in KiB)
PRAGMA cache_size = -64000;

-- 6. Store temporary tables and indexes in memory rather than writing them to disk
PRAGMA temp_store = MEMORY;
```

*Primary References:*  
- [SQLite PRAGMA Commands](https://www.sqlite.org/pragma.html)  
- [File Locking and Concurrency in SQLite](https://www.sqlite.org/lockingv3.html)

### 2.3 The Network Storage Danger: Why NFS / SMB / CIFS Corrupt SQLite

A critical mistake in homeserver environments is mounting an SQLite database file over a network share (e.g., an NFS export or Samba share from TrueNAS or Unraid mounted into CasaOS).

Official SQLite documentation is unequivocal on this risk:
> *"SQLite uses file locks on the database file, and on the write-ahead log or WAL file, to coordinate access between concurrent processes... Some filesystems contain bugs in their locking logic such that the locks do not always behave as advertised. This is especially true of network filesystems and NFS in particular. If SQLite is used on a filesystem where the locking primitives contain bugs, and if two or more threads or processes try to access the same database at the same time, then database corruption might result."*  
> — [SQLite.org: How To Corrupt An SQLite Database File](https://www.sqlite.org/howtocorrupt.html#_file_locking_problems)

Furthermore, according to [SQLite.org: WAL Documentation](https://www.sqlite.org/wal.html#overview):
> *"All processes using a database must be on the same host computer; WAL does not work over a network filesystem. This is because WAL requires all processes to share a small amount of memory (via the `-shm` file) and processes on separate host machines obviously cannot share memory with each other."*

**Rule for CasaOS Users:**  
Always ensure that `/DATA/AppData/<app-name>` resides on **locally attached block storage** (SATA SSD/HDD or NVMe formatted with `ext4`, `btrfs`, or `xfs`). **Never** store active SQLite database files on remote SMB/NFS mounts.

---

## 3. CasaOS Architecture & Container Storage Topography

CasaOS is an open-source, lightweight "home cloud OS" developed by IceWhale Technology, designed around personal storage and home server scenarios.

*Primary References:*  
- [CasaOS Official Documentation](https://wiki.casaos.io/)  
- [CasaOS GitHub Organization](https://github.com/IceWhaleTech/CasaOS)  
- [CasaOS AppManagement Repository](https://github.com/IceWhaleTech/CasaOS-AppManagement)

### 3.1 Under the Hood: Docker Engine & Compose v2
CasaOS does not reinvent container virtualization. It runs as a management layer directly on top of:
- Standard Linux (Debian, Ubuntu, or Raspberry Pi OS)
- Standard **Docker Engine (`dockerd`)**
- Standard **Docker Compose v2**

When an application is installed via the CasaOS Web UI (from the App Store or via "Custom Install"), CasaOS generates a standard Compose file stored under:
`/var/lib/casaos/apps/<app-id>/docker-compose.yml`

### 3.2 Filesystem Hierarchy: The `/DATA/` Convention
CasaOS enforces a standardized storage convention across the system:

```
/DATA/
├── AppData/          <── Primary location for all application persistent state & databases
│   ├── home-backend/
│   │   ├── config/
│   │   └── data/     <── Where app.db, app.db-wal, and app.db-shm MUST live
│   ├── sqlite-web/
│   └── pocketbase/
├── Documents/
├── Downloads/
├── Gallery/
└── Media/
```

#### Why `/DATA/AppData/<app-name>` is the Designated Path:
1. **CasaOS Backup and Migration:** CasaOS backup tools, container backup scripts, and snapshot routines recognize `/DATA/AppData/` as the stateful directory.
2. **Permission Management:** The default CasaOS administrative user owns `/DATA`. Standard Docker daemon containers can read and write bind mounts located here without complex SELinux or AppArmor policy violations.
3. **Storage Pooling:** In multi-drive CasaOS configurations (MergeFS or ZimaOS drive pooling), `/DATA` represents the unified storage mount.

---

## 4. Three Practical Patterns for Running SQLite in Docker on CasaOS

Here are the concrete, copy-paste-ready implementations for deploying SQLite on CasaOS.

---

### Pattern A: Application-Embedded SQLite (The Industry Standard)

In 95% of real-world use cases, you deploy your custom backend application (in Go, Python, Node.js, Rust, etc.) inside Docker, and that application natively reads and writes an SQLite database file mounted from CasaOS host storage.

#### Architecture:
- Container runs the application binary.
- Host storage at `/DATA/AppData/<app-name>/data` is bind-mounted to `/app/data` inside the container.
- File locks are held locally via the Linux kernel on the host block storage.

#### Complete `docker-compose.yml` (CasaOS Compatible):

```yaml
version: '3.8'

services:
  myapp:
    image: ghcr.io/myorg/myapp:latest
    container_name: myapp
    restart: unless-stopped
    user: "1000:1000" # Run as non-root host user to maintain clean file ownership
    ports:
      - "8080:8080"
    environment:
      - DATABASE_PATH=/app/data/production.db
      - SQLITE_JOURNAL_MODE=WAL
      - SQLITE_BUSY_TIMEOUT=5000
      - APP_ENV=production
    volumes:
      # Bind mount host CasaOS AppData to container persistent storage
      - /DATA/AppData/myapp/data:/app/data:rw
    healthcheck:
      test: ["CMD", "wget", "--no-verbose", "--tries=1", "--spider", "http://localhost:8080/healthz"]
      interval: 15s
      timeout: 3s
      retries: 3
      start_period: 5s
    x-casaos:
      envs:
        - container: DATABASE_PATH
          description: Path to SQLite DB file
        - container: SQLITE_JOURNAL_MODE
          description: SQLite journal mode (WAL recommended)
      ports:
        - container: "8080"
          description: Application Web API Port
      volumes:
        - container: /app/data
          description: Persistent SQLite Database Directory
```

#### Code Integration Example (Go / `mattn/go-sqlite3`):
```go
package main

import (
    "database/sql"
    "log"
    _ "github.com/mattn/go-sqlite3"
)

func initDB(dbPath string) (*sql.DB, error) {
    // Enable WAL mode, busy timeout, foreign keys, and synchronous=NORMAL directly in the DSN
    dsn := dbPath + "?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_foreign_keys=ON"
    db, err := sql.Open("sqlite3", dsn)
    if err != nil {
        return nil, err
    }
    
    // SQLite can handle many concurrent readers, but only 1 writer at a time.
    // Setting MaxOpenConns prevents thread pool exhaustion on single-file locks.
    db.SetMaxOpenConns(25)
    db.SetMaxIdleConns(5)
    
    return db, nil
}
```

---

### Pattern B: Standalone Web GUI & Management Services

If you already have SQLite `.db` files generated by your applications on CasaOS and you want a visual web interface to browse tables, run SQL queries, view schemas, and export CSV/JSON data from your browser, deploy a web-based SQLite manager.

#### Option 1: `coleifer/sqlite-web` (Full Read/Write Web Manager)
*Primary Source:* [coleifer/sqlite-web GitHub Repository](https://github.com/coleifer/sqlite-web)

`sqlite-web` is a lightweight web application written in Python (Flask + Peewee) that provides an intuitive interface for inspecting and editing SQLite databases.

##### CasaOS `docker-compose.yml`:
```yaml
name: casaos-sqlite-web

services:
  sqlite-web:
    image: ghcr.io/coleifer/sqlite-web:latest
    container_name: sqlite-web
    restart: unless-stopped
    ports:
      - "8085:8080" # Maps CasaOS Host port 8085 to container internal 8080
    environment:
      # Optional: set password protection
      # - SQLITE_WEB_PASSWORD=YourSecureHomeserverPassword
      - SQLITE_WEB_READ_ONLY=false
    volumes:
      # Mount the folder containing your SQLite files to /data inside the container
      - /DATA/AppData/sqlite-manager/data:/data:rw
    command: ["sqlite_web", "-H", "0.0.0.0", "-p", "8080", "-x", "/data/my_database.db"]
    x-casaos:
      architectures:
        - amd64
        - arm64
        - arm
      main: sqlite-web
      description:
        en_us: Lightweight Web-based administration tool for SQLite databases.
      tag: Utilities
      thumbnail: https://raw.githubusercontent.com/coleifer/sqlite-web/master/docs/img/logo.png
      title:
        en_us: SQLite Web Manager
      ports:
        - container: "8080"
          description: Web Interface
      volumes:
        - container: /data
          description: Host directory containing .db files
```

##### Step-by-Step Installation via CasaOS Web UI ("Custom Install"):
1. Create the persistent database directory on your host:
   ```bash
   mkdir -p /DATA/AppData/sqlite-manager/data
   touch /DATA/AppData/sqlite-manager/data/my_database.db
   ```
2. Open your browser and navigate to the **CasaOS Dashboard** (`http://<casaos-ip>`).
3. Click on the **App Store** icon on the dashboard.
4. In the top-right corner of the App Store modal, click **"Custom Install"** (represented by a terminal icon or import button).
5. Fill in the fields:
   - **App Name:** `SQLite Web`
   - **Image:** `ghcr.io/coleifer/sqlite-web:latest`
   - **Web UI:** Host Port `8085` -> Container Port `8080` (Protocol: `TCP`)
   - **Network:** `bridge`
   - **Volume 1:**
     - Host: `/DATA/AppData/sqlite-manager/data`
     - Container: `/data`
     - Permissions: `Read/Write`
   - **CMD / Command:**
     `sqlite_web -H 0.0.0.0 -p 8080 -x /data/my_database.db`
   - **Restart Policy:** `unless-stopped`
6. Click **Submit**. CasaOS pulls the container and creates an application tile on your dashboard.
7. Click the tile to open the web management interface at `http://<casaos-ip>:8085`.

---

#### Option 2: `datasette` (Interactive Read-Only Analytics & Instant JSON API)
*Primary Source:* [Datasette Official Docs](https://datasette.io/) | [Datasette GitHub](https://github.com/simonw/datasette)

Datasette by Simon Willison is an open-source multi-tool for exploring and publishing data stored in SQLite. It automatically generates full REST APIs, faceted search interfaces, and spatial visualizations.

##### CasaOS `docker-compose.yml`:
```yaml
name: casaos-datasette

services:
  datasette:
    image: datasetteproject/datasette:latest
    container_name: datasette
    restart: unless-stopped
    ports:
      - "8001:8001"
    volumes:
      - /DATA/AppData/datasette/data:/mnt:ro # Mounted read-only for safety
    command: ["datasette", "serve", "/mnt", "--host", "0.0.0.0", "--port", "8001", "--cors", "--inspect-file=/mnt/inspect.json"]
    x-casaos:
      main: datasette
      title:
        en_us: Datasette
      tag: Data Analytics
```

---

### Pattern C: HTTP & Network Wrappers for SQLite

If your goal is to have multiple separate services, microservices, or external devices query an SQLite database over your local network using HTTP REST or WebSockets, use a network daemon wrapper.

#### 1. PocketBase (Single Binary SQLite + REST API + Auth + Admin Dashboard)
*Primary Source:* [PocketBase Documentation](https://pocketbase.io/docs/)  
PocketBase wraps SQLite in a single Go binary that provides real-time Server-Sent Events, authentication, and a complete admin panel. Detailed setup is covered in Section 5.1.

#### 2. rqlite (Distributed SQLite over Raft Consensus)
*Primary Source:* [rqlite.io](https://rqlite.io/) | [rqlite GitHub](https://github.com/rqlite/rqlite)  
rqlite is a lightweight, distributed relational database that uses SQLite as its storage engine and Raft for consensus across multiple nodes, exposing a clean HTTP/JSON API.

##### CasaOS `docker-compose.yml`:
```yaml
name: casaos-rqlite

services:
  rqlite:
    image: rqlite/rqlite:latest
    container_name: rqlite
    restart: unless-stopped
    ports:
      - "4001:4001" # HTTP API
      - "4002:4002" # Raft inter-node consensus (optional for single node)
    volumes:
      - /DATA/AppData/rqlite/data:/rqlite/file:rw
    command: ["-node-id", "1", "-http-addr", "0.0.0.0:4001", "-raft-addr", "0.0.0.0:4002", "/rqlite/file/data"]
```

Querying rqlite over HTTP:
```bash
curl -XPOST 'http://<casaos-ip>:4001/db/execute?pretty' \
  -H "Content-Type: application/json" \
  -d '[["CREATE TABLE devices (id INTEGER NOT NULL PRIMARY KEY, name TEXT);"], ["INSERT INTO devices(name) VALUES(\"HomeServer-01\");"]]'
```

#### 3. Turso libSQL / `sqld` (SQLite over HTTP / WebSockets)
*Primary Source:* [Turso libSQL GitHub](https://github.com/tursodatabase/libsql)  
libSQL is an open-source, open-contribution fork of SQLite developed by Turso. Its server daemon (`sqld`) provides a wire protocol over HTTP and WebSockets, bringing true client-server capability to SQLite.

##### CasaOS `docker-compose.yml`:
```yaml
name: casaos-libsql

services:
  libsql:
    image: ghcr.io/tursodatabase/libsql-server:latest
    container_name: libsql-server
    restart: unless-stopped
    ports:
      - "8080:8080" # HTTP/WebSocket API
      - "5001:5001" # Internal gRPC replication
    environment:
      - SQLD_NODE=primary
      - SQLD_HTTP_LISTEN_ADDR=0.0.0.0:8080
    volumes:
      - /DATA/AppData/libsql/data:/var/lib/sqld:rw
```

---

## 5. Lightweight & Fast Database Alternatives for CasaOS

If your goal is to run a database service inside Docker that client applications across your homeserver can query over the network, here are the top lightweight alternatives evaluated from primary sources.

---

### Alternative 1: PocketBase (The Premier Lightweight Backend)
*Primary Source:* [PocketBase Documentation](https://pocketbase.io/) | [PocketBase GitHub](https://github.com/pocketbase/pocketbase)

PocketBase is an open-source Go backend consisting of an embedded SQLite database with real-time subscriptions, user/auth management, and an administration dashboard.

#### Why It Excels on CasaOS:
- **Idle Memory:** ~15MB to 30MB RAM.
- **Single Container / Binary:** Zero external dependencies.
- **Built-in Admin UI:** Comes with a web GUI at `/_/` where you can create collections, define validation rules, manage API keys, and test queries.
- **Performance:** Handles thousands of requests per second easily on low-power Intel N100 or Raspberry Pi hardware.

#### CasaOS `docker-compose.yml`:
```yaml
name: casaos-pocketbase

services:
  pocketbase:
    image: ghcr.io/muchobien/pocketbase:latest
    container_name: pocketbase
    restart: unless-stopped
    ports:
      - "8090:8090"
    volumes:
      - /DATA/AppData/pocketbase/pb_data:/pb_data:rw
      - /DATA/AppData/pocketbase/pb_public:/pb_public:rw
    command:
      - --http=0.0.0.0:8090
      - --dir=/pb_data
      - --publicDir=/pb_public
      - --encryptionEnv=PB_ENCRYPTION_KEY
    environment:
      - PB_ENCRYPTION_KEY=a_random_32_character_hex_string_here
    healthcheck:
      test: ["CMD", "wget", "--no-verbose", "--tries=1", "--spider", "http://localhost:8090/api/health"]
      interval: 30s
      timeout: 3s
      retries: 3
    x-casaos:
      main: pocketbase
      title:
        en_us: PocketBase
      description:
        en_us: Open Source backend in 1 file with embedded SQLite, Auth, Realtime DB, and Admin UI.
      ports:
        - container: "8090"
          description: PocketBase API and Admin UI (/_/)
      volumes:
        - container: /pb_data
          description: PocketBase database files and uploads
```
*Access the Web Dashboard at:* `http://<casaos-ip>:8090/_/`

---

### Alternative 2: SurrealDB (The Rust-Powered Multi-Model Engine)
*Primary Source:* [SurrealDB Documentation](https://surrealdb.com/docs) | [SurrealDB GitHub](https://github.com/surrealdb/surrealdb)

SurrealDB is an end-to-end cloud-native database written in Rust. It unifies relational tables, document schemas, graph queries, and vector search into a single SQL-like language (SurQL).

#### Why It Excels on CasaOS:
- **Idle Memory:** ~25MB to 50MB RAM.
- **Embedded Storage Engine:** Uses RocksDB or memory for underlying storage; no heavy daemon dependencies.
- **Multi-Protocol:** Direct HTTP REST, WebSockets, SurQL query language, and native language SDKs.
- **Modern Capabilities:** Native JSON structures, graph edges (`RELATE user->purchased->item`), and record-level permissions.

#### CasaOS `docker-compose.yml`:
```yaml
name: casaos-surrealdb

services:
  surrealdb:
    image: surrealdb/surrealdb:latest
    container_name: surrealdb
    restart: unless-stopped
    user: "0:0"
    ports:
      - "8000:8000"
    volumes:
      - /DATA/AppData/surrealdb/data:/data:rw
    command:
      - start
      - --log=info
      - --user=root
      - --pass=CasaOS_SurrealDB_Secret_2026
      - --bind=0.0.0.0:8000
      - file:/data/database.db
    healthcheck:
      test: ["CMD", "/surreal", "isready", "--endpoint", "http://localhost:8000"]
      interval: 15s
      timeout: 3s
      retries: 3
    x-casaos:
      main: surrealdb
      title:
        en_us: SurrealDB
      description:
        en_us: Fast multi-model database (document, graph, relational) in Rust.
      ports:
        - container: "8000"
          description: SurrealDB HTTP/WebSocket API
      volumes:
        - container: /data
          description: Persistent storage directory
```

---

### Alternative 3: PostgreSQL Alpine (Tuned for Low-Memory Homeservers)
*Primary Source:* [PostgreSQL Official Documentation](https://www.postgresql.org/docs/) | [PostgreSQL Docker Official Image](https://hub.docker.com/_/postgres)

When you need a traditional relational client-server database with full SQL standards, JSONB, triggers, and extensions (like `pgvector` or `PostGIS`), PostgreSQL running on Alpine Linux is the gold standard.

While standard PostgreSQL defaults can consume 150MB+ RAM at boot, tuning `shared_buffers`, `max_connections`, and `work_mem` reduces its idle memory footprint to **~35MB to 50MB RAM**, making it suitable for low-power homeservers.

#### CasaOS `docker-compose.yml`:
```yaml
name: casaos-postgres

services:
  postgres:
    image: postgres:16-alpine
    container_name: postgres
    restart: unless-stopped
    ports:
      - "5432:5432"
    environment:
      - POSTGRES_USER=casaos_admin
      - POSTGRES_PASSWORD=YourStrongHomeserverPassword123!
      - POSTGRES_DB=homedb
      - PGDATA=/var/lib/postgresql/data/pgdata
    volumes:
      - /DATA/AppData/postgres/data:/var/lib/postgresql/data:rw
    # Low-memory homeserver optimization arguments:
    command: >
      postgres
      -c shared_buffers=32MB
      -c max_connections=20
      -c work_mem=1MB
      -c maintenance_work_mem=16MB
      -c effective_cache_size=128MB
      -c checkpoint_completion_target=0.7
      -c wal_buffers=4MB
      -c min_wal_size=32MB
      -c max_wal_size=256MB
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U casaos_admin -d homedb"]
      interval: 10s
      timeout: 3s
      retries: 5
    x-casaos:
      main: postgres
      title:
        en_us: PostgreSQL (Alpine Low-RAM)
      description:
        en_us: Production RDBMS tuned for low memory usage on home servers.
      ports:
        - container: "5432"
          description: PostgreSQL Wire Protocol Port
      volumes:
        - container: /var/lib/postgresql/data
          description: Database clusters and tablespaces
```

---

### Alternative 4: DuckDB (Vectorized In-Process OLAP)
*Primary Source:* [DuckDB Documentation](https://duckdb.org/docs/) | [DuckDB GitHub](https://github.com/duckdb/duckdb)

DuckDB is known as the "SQLite for Analytics". It is an in-process SQL OLAP database management system.

#### Key Features:
- **Columnar Engine:** Executes queries against columns instead of rows, utilizing CPU SIMD vectorization.
- **Single File Storage:** Stored as a single file on disk (like SQLite).
- **Direct Querying:** Can directly query Parquet, Arrow, CSV, and JSON files without prior ingestion.
- **When to Use:** Use DuckDB in your CasaOS containers when performing heavy data aggregation, log analysis, IoT sensor telemetry analysis, or home metric reporting, rather than standard transactional CRUD operations.

---

### Alternative 5: Redis Alpine (Ultra-Fast In-Memory Key-Value)
*Primary Source:* [Redis Documentation](https://redis.io/docs/) | [Redis Docker Official Image](https://hub.docker.com/_/redis)

For session state, rate limiting, pub/sub messaging, and caching:
- **Idle Memory:** ~10MB to 15MB RAM.
- **Latency:** Sub-millisecond execution times.
- **Persistence:** Configurable via RDB snapshots and Append-Only Files (AOF).

#### CasaOS `docker-compose.yml`:
```yaml
name: casaos-redis

services:
  redis:
    image: redis:7-alpine
    container_name: redis
    restart: unless-stopped
    ports:
      - "6379:6379"
    volumes:
      - /DATA/AppData/redis/data:/data:rw
    command: >
      redis-server
      --save 60 1
      --loglevel notice
      --maxmemory 128mb
      --maxmemory-policy allkeys-lru
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 10s
      timeout: 3s
      retries: 3
```

---

## 6. Comprehensive Architectural & Operational Comparison Matrix

| Engine & Pattern | Primary Architecture | Idle Memory (RAM) | Active Protocol | Concurrency Model | CasaOS Setup Complexity | Ideal Homeserver Use Cases | Primary Tradeoffs / Limitations |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **SQLite (Embedded in App)** | In-process C/FFI library | **0 MB** (Shared with App) | C API / Direct Memory | Multi-reader, single-writer (WAL mode) | ★☆☆☆☆ (Native) | Self-contained apps, local backends, low-to-medium traffic services | Cannot be queried across LAN without application APIs; strict local FS requirement |
| **SQLite + Web UI (`sqlite-web`)** | Python/Flask wrapper around SQLite | **~25 MB** | HTTP Web UI (Browser) | Web browser sessions (single-writer) | ★★☆☆☆ (Easy) | Inspecting, debugging, and maintaining `.db` files generated by other apps | Not an API server for applications; designed for human inspection |
| **rqlite** | Distributed SQLite + Raft | **~20 MB - 35 MB** | HTTP / JSON REST API | Raft Consensus; single-leader write serialization | ★★★☆☆ (Medium) | Multi-node high-availability homeservers, fault-tolerant clusters | SQL dialect differences through HTTP payload serialization; no native ORM support |
| **Turso libSQL (`sqld`)** | SQLite C-fork + Rust server | **~25 MB - 40 MB** | HTTP / WebSockets / gRPC | Multi-reader, serialized single-writer, read-replicas | ★★★☆☆ (Medium) | Client-server SQLite over LAN, edge sync, microservices needing SQLite | Newer ecosystem; distinct from vanilla SQLite client drivers |
| **PocketBase** | Go binary + Embedded SQLite | **~15 MB - 30 MB** | HTTP REST + SSE Realtime | SQLite WAL + Go Goroutines | ★☆☆☆☆ (Very Easy) | All-in-one backend: mobile apps, home web apps, instant Auth & Admin UI | Schema tightly coupled to PocketBase collection engine; not arbitrary SQL over TCP |
| **SurrealDB** | Rust Multi-Model (Doc/Graph/Relational) | **~25 MB - 50 MB** | HTTP / WebSockets / SurQL | Multi-version concurrency control (MVCC) | ★★☆☆☆ (Easy) | Complex relational graphs, JSON documents, real-time live queries | SurQL syntax learning curve; relatively young query planner |
| **PostgreSQL Alpine (Tuned)** | Client-Server Process RDBMS | **~35 MB - 50 MB** | PostgreSQL TCP Socket (`5432`) | Robust MVCC, true multi-writer concurrency | ★★☆☆☆ (Easy) | Complex enterprise apps, standard ORMs, Nextcloud, Immich, pgvector | Requires credential management and manual tuning for low-memory efficiency |
| **DuckDB** | In-process Columnar OLAP | **0 MB** (Shared with App) | C / Python / Arrow FFI | Vectorized batch reads | ★☆☆☆☆ (Native) | IoT sensor log crunching, home energy metrics, Parquet/CSV analytics | Not designed for continuous transactional row-by-row updates (OLTP) |
| **Redis Alpine** | In-Memory Key-Value Store | **~10 MB - 15 MB** | Redis Serialization Protocol (RESP) | Single-threaded event loop (in-memory) | ★☆☆☆☆ (Very Easy) | Caching, session storage, task queues, pub/sub notifications | In-memory dataset bounded by physical RAM; not an RDBMS |

---

## 7. Best Practices for Homeserver Database Management on CasaOS

### 7.1 Linux File Permissions & UID/GID Alignment
In Docker on CasaOS, file permission mismatches often manifest as:
`attempt to write a readonly database (code 8)`

**Why this happens:**  
When an application creates or updates a WAL-mode SQLite database, it must have write permissions not only for `app.db`, but also for:
1. `app.db-wal` (created on the fly)
2. `app.db-shm` (created on the fly)
3. **The parent directory containing `app.db`** (required to create lock and journal files)

#### Host Setup Recipe:
```bash
# 1. Create the persistent application folder
mkdir -p /DATA/AppData/myapp/data

# 2. Assign ownership to user 1000 (standard CasaOS / Debian non-root user)
chown -R 1000:1000 /DATA/AppData/myapp/data

# 3. Grant read, write, and execute permissions to the directory
chmod 775 /DATA/AppData/myapp/data
```

Ensure your `docker-compose.yml` includes `user: "1000:1000"` so container-generated files match host user permissions.

---

### 7.2 Zero-Downtime Safe Backup Strategies

> [!CAUTION]
> **Never** back up an active SQLite database using standard `cp` or `rsync` while the application is running in WAL mode!  
> If `cp` reads `app.db` while a transaction commits into `app.db-wal`, the copied database will be in an inconsistent, torn-page state, causing database corruption (`SQLITE_CORRUPT`).

*Primary Source:* [SQLite.org: Online Backup API](https://www.sqlite.org/backup.html)

#### Method 1: The CLI Backup Command (Safe & Atomic)
Run the atomic `.backup` command directly against the running container or host binary:
```bash
# Execute safe online backup using the sqlite3 CLI tool
sqlite3 /DATA/AppData/myapp/data/app.db ".backup '/DATA/AppData/myapp/data/backup-$(date +%Y%m%d%H%M%S).db'"
```

#### Method 2: Dockerized Automated Backup Cron
Deploy a dedicated, lightweight cron container to run hourly atomic backups:

```yaml
services:
  sqlite-backup:
    image: alpine:latest
    container_name: sqlite-backup
    restart: unless-stopped
    volumes:
      - /DATA/AppData/myapp/data:/data:ro
      - /DATA/AppData/myapp/backups:/backups:rw
    command: >
      sh -c "
      apk add --no-cache sqlite;
      while true; do
        echo 'Running atomic SQLite backup...';
        sqlite3 /data/app.db \".backup '/backups/backup-$$(date +\\%Y\\%m\\%d_\\%H\\%M\\%S).db'\";
        find /backups -name 'backup-*.db' -mtime +7 -delete;
        sleep 86400;
      done
      "
```

---

### 7.3 Periodic Maintenance: VACUUM and WAL Truncation

Over months of home server operation, SQLite database files accumulate free pages (fragmentation) after deletions.

Execute periodic maintenance via SQL:
```sql
-- 1. Force all WAL entries back into the main database file and truncate WAL to zero bytes
PRAGMA wal_checkpoint(TRUNCATE);

-- 2. Rebuild the database file, defragmenting storage and returning unused space to the filesystem
VACUUM;

-- 3. Optimize query planner statistics based on recent query patterns
PRAGMA optimize;
```

---

## 8. Primary Source Bibliography & Citations

1. **SQLite Architectural Documentation:**
   - *Appropriate Uses For SQLite:* [https://www.sqlite.org/whentouse.html](https://www.sqlite.org/whentouse.html)
   - *How To Corrupt An SQLite Database File:* [https://www.sqlite.org/howtocorrupt.html](https://www.sqlite.org/howtocorrupt.html)
   - *Write-Ahead Logging (WAL):* [https://www.sqlite.org/wal.html](https://www.sqlite.org/wal.html)
   - *File Locking And Concurrency In SQLite Version 3:* [https://www.sqlite.org/lockingv3.html](https://www.sqlite.org/lockingv3.html)
   - *SQLite PRAGMA Statements:* [https://www.sqlite.org/pragma.html](https://www.sqlite.org/pragma.html)
   - *Using the SQLite Online Backup API:* [https://www.sqlite.org/backup.html](https://www.sqlite.org/backup.html)

2. **CasaOS Documentation & Repositories:**
   - *CasaOS Official Wiki & Guide:* [https://wiki.casaos.io/](https://wiki.casaos.io/)
   - *CasaOS Source Code Repository:* [https://github.com/IceWhaleTech/CasaOS](https://github.com/IceWhaleTech/CasaOS)
   - *CasaOS AppManagement Specification:* [https://github.com/IceWhaleTech/CasaOS-AppManagement](https://github.com/IceWhaleTech/CasaOS-AppManagement)

3. **Management GUIs & Network Wrappers:**
   - *coleifer/sqlite-web:* [https://github.com/coleifer/sqlite-web](https://github.com/coleifer/sqlite-web)
   - *Datasette Project:* [https://datasette.io/](https://datasette.io/) | [https://github.com/simonw/datasette](https://github.com/simonw/datasette)
   - *rqlite (Distributed SQLite):* [https://rqlite.io/](https://rqlite.io/) | [https://github.com/rqlite/rqlite](https://github.com/rqlite/rqlite)
   - *Turso libSQL / sqld:* [https://github.com/tursodatabase/libsql](https://github.com/tursodatabase/libsql)

4. **Lightweight Database Alternatives:**
   - *PocketBase:* [https://pocketbase.io/docs/](https://pocketbase.io/docs/) | [https://github.com/pocketbase/pocketbase](https://github.com/pocketbase/pocketbase)
   - *SurrealDB:* [https://surrealdb.com/docs](https://surrealdb.com/docs) | [https://github.com/surrealdb/surrealdb](https://github.com/surrealdb/surrealdb)
   - *PostgreSQL Alpine:* [https://hub.docker.com/_/postgres](https://hub.docker.com/_/postgres) | [https://www.postgresql.org/docs/](https://www.postgresql.org/docs/)
   - *DuckDB:* [https://duckdb.org/docs/](https://duckdb.org/docs/) | [https://github.com/duckdb/duckdb](https://github.com/duckdb/duckdb)
   - *Redis Official:* [https://redis.io/docs/](https://redis.io/docs/) | [https://hub.docker.com/_/redis](https://hub.docker.com/_/redis)
