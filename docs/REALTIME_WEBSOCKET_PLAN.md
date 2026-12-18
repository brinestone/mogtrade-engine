# Real-Time WebSocket Streaming Plan

> **Central Reference:** [architecture.md](design-analysis/architecture.md)

## Overview

This document captures the finalized architecture and implementation plan for exposing a unified, unversioned real-time WebSocket endpoint (`/realtime/ws`) to stream live public market data and authenticated user-private updates across processes. It replaces the legacy `/v1/market/feed` SSE endpoint.

---

## 1. Settled Design Decisions

| Area | Decision |
| :--- | :--- |
| **Domain Scope** | Unified multiplexed stream carrying both public market channels and authenticated user-private channels. |
| **Legacy SSE** | Deprecate and remove `GET /v1/market/feed` SSE in `app/controller/market.go`; migrate to WebSockets. |
| **Routing** | Dedicated unversioned `Realtime` controller mounted at `/realtime` (`POST /realtime/ticket`, `GET /realtime/ws`). |
| **Authentication** | Short-lived, single-use opaque ticket issued via `POST /realtime/ticket` (JWT-protected), stored in Redis (`~30s` TTL), and consumed atomically on `GET /realtime/ws?ticket=...`. |
| **Public Access** | Unauthenticated connections are allowed for public channels (`ticker:*`, `trades:*`). Private channels (`orders`, `wallet`, `portfolio`) require an authenticated connection. Connection identity is immutable for its lifetime. |
| **Cross-Process Fan-Out** | Redis Pub/Sub (`github.com/redis/go-redis/v9`) via a dedicated `RealtimeBus` contract in `core/contract`, keeping the existing in-memory `EventBus` intact for in-process listeners. |
| **Subscription & Backpressure** | Dynamic `subscribe` / `unsubscribe` commands. Bounded per-client outbound buffer; slow clients whose buffer fills are disconnected. |
| **Initial State** | Delta-only on subscribe; clients hydrate initial state from existing REST endpoints. |
| **WebSocket Library & Origin** | `github.com/coder/websocket` with `Origin` validation against `ApiConfig.AllowedOrigins`. |
| **Limits** | Max **50 channels** per connection; max **5 concurrent connections** per authenticated user. |

---

## 2. Architecture & Data Flow

### Cross-Process Fan-Out Architecture

```mermaid
flowchart LR
    subgraph Producers["Event Producers"]
        AppCtrl["app controllers (orders, wallet, etc.)"]
        Poller["ExchangePoller (market ticks)"]
        Worker["worker (asynq jobs)"]
    end

    subgraph Redis["Redis"]
        TicketStore["Ticket Store (realtime:ticket:&lt;id&gt;)"]
        PubSub["Redis Pub/Sub (mogtrade:realtime:*)"]
    end

    subgraph AppNode["app Instance(s)"]
        RTCtrl["Realtime Controller (/realtime/ticket, /realtime/ws)"]
        RTHub["RealtimeHub (subscriptions, limits, backpressure)"]
    end

    Clients["Web / Mobile WS Clients"]

    AppCtrl -->|"Publish"| PubSub
    Poller -->|"Publish"| PubSub
    Worker -->|"Publish"| PubSub
    PubSub -->|"Subscribe"| RTHub
    RTHub <-->|"WS Frames"| RTCtrl
    RTCtrl <-->|"Upgrade &amp; Ticket Check"| TicketStore
    Clients <-->|"POST /realtime/ticket &amp; GET /realtime/ws"| RTCtrl
```

### Auth, Subscribe & Event Sequence

```mermaid
sequenceDiagram
    participant C as Client
    participant API as Realtime Controller (/realtime)
    participant R as Redis (Tickets & Pub/Sub)
    participant Hub as RealtimeHub

    opt Authenticated Session
        C->>API: POST /realtime/ticket (Authorization: Bearer JWT)
        API->>R: SET realtime:ticket:<token> = userID (EX 30)
        API-->>C: 200 { "ticket": "<token>", "expires_in": 30 }
    end

    C->>API: GET /realtime/ws (?ticket=<token> optional)
    alt Ticket Provided
        API->>R: GETDEL realtime:ticket:<token>
        alt Invalid or Expired
            API-->>C: 401 Unauthorized
        else Valid
            API->>Hub: Register(client, userID)
            API-->>C: 101 Switching Protocols
        end
    else No Ticket
        API->>Hub: Register(client, anonymous)
        API-->>C: 101 Switching Protocols
    end

    C->>Hub: {"op": "subscribe", "channels": ["ticker:BTC-USD", "orders"], "id": "1"}
    alt Anonymous subscribing to "orders"
        Hub-->>C: {"type": "error", "id": "1", "code": "unauthorized", "message": "..."}
    else Authorized
        Hub-->>C: {"type": "subscribed", "id": "1", "channels": ["ticker:BTC-USD", "orders"]}
    end

    R-->>Hub: Pub/Sub envelope (user-scoped or public)
    Hub-->>C: {"type": "event", "channel": "orders", "event": "order.matched", "ts": "...", "data": {...}}
```

---

## 3. Domain Model: Channels & Wire Protocol

### V1 Channel Catalog

| Channel | Scope | Events | Source |
| :--- | :--- | :--- | :--- |
| `ticker:<symbol>` (or `ticker:*`) | Public | `ticker.updated` | `ExchangePoller` / market feed |
| `trades:<symbol>` | Public | `trade.executed` | `matching.EventKeyExecutionFilled` |
| `orders` | Private (`userID`) | `order.placed`, `order.matched`, `order.filled`, `order.cancelled` | `orders` controller & `matching` engine |
| `wallet` | Private (`userID`) | `wallet.updated` | `wallet` controller / settlement |
| `portfolio` | Private (`userID`) | `portfolio.updated` | `holdings` / settlement |

### Wire Protocol

**Client → Server**

```json
{ "op": "subscribe", "channels": ["ticker:BTC-USD", "orders"], "id": "req-1" }
{ "op": "unsubscribe", "channels": ["ticker:BTC-USD"], "id": "req-2" }
{ "op": "ping", "id": "req-3" }
```

**Server → Client (Control)**

```json
{ "type": "subscribed", "id": "req-1", "channels": ["ticker:BTC-USD", "orders"] }
{ "type": "unsubscribed", "id": "req-2", "channels": ["ticker:BTC-USD"] }
{ "type": "pong", "id": "req-3" }
{ "type": "error", "id": "req-1", "code": "unauthorized", "message": "authentication required for private channel" }
```

**Server → Client (Event)**

```json
{
  "type": "event",
  "channel": "orders",
  "event": "order.matched",
  "ts": "2026-12-18T17:25:22Z",
  "data": {}
}
```

### Heartbeat & Connection Hygiene

- Server sends WebSocket protocol `Ping` every **30s** with a **60s** read deadline to reap dead connections.
- Application-level `{"op": "ping"}` → `{"type": "pong"}` supported for browser clients.
- Outbound channel buffer per client (e.g., 128–256 messages); if full, the client is unregistered and disconnected.

---

## 4. Module-by-Module Implementation Plan

1. **`core/contract` (`core/contract/realtime.go`)**
   - Define `RealtimeEnvelope`, `RealtimePublisher`, `RealtimeSubscriber` (or `RealtimeBus`), and `RealtimeTicketStore` interfaces.
   - Define channel parsing/validation helpers (public vs. private scope).
2. **`infra/events` (`infra/events/redis_realtime.go`, `infra/events/redis_ticket.go`)**
   - Implement `RealtimeBus` over Redis Pub/Sub using `github.com/redis/go-redis/v9` (`infra/go.mod`).
   - Implement `RealtimeTicketStore` with atomic `Set` (30s TTL) and `GetDel` in Redis.
3. **`services/market` / `services/realtime`**
   - Evolve `ExchangeHub` (`services/market/exchange-hub.go`) into a topic-routed `RealtimeHub` supporting public channels (`ticker:*`, `trades:*`) and user-scoped private channels (`orders`, `wallet`, `portfolio`), enforcing the 50-channel/conn and 5-conn/user limits.
   - Update `ExchangePoller` (`services/market/exchange-poller.go`) to publish ticks via `RealtimePublisher`.
4. **`app` (`app/controller/realtime.go`, `app/api/api.go`, `app/cmd/ioc.go`)**
   - Add `github.com/coder/websocket` to `app/go.mod`.
   - Create `Realtime` controller with `Mount(r *gin.RouterGroup)` mounted at root `/realtime` (outside `/v1`):
     - `POST /realtime/ticket` (JWT middleware)
     - `GET /realtime/ws` (origin check against `ApiConfig.AllowedOrigins`, optional `?ticket=...`)
   - Remove `/v1/market/feed` SSE from `app/controller/market.go` (and clean up unused SSE wiring).
   - Bridge existing domain event publishers (`orders`, `matching`, `wallet`, `holdings`) to `RealtimePublisher`.
   - Register Redis client, `RealtimeBus`, `RealtimeTicketStore`, `RealtimeHub`, and `Realtime` controller in `app/cmd/ioc.go` (and `RealtimePublisher` in `worker/` where needed).
5. **API Specs & Verification**
   - Add `POST /realtime/ticket` to `smithy/` and regenerate OpenAPI specs (`go run build_specs.go`).
   - Add unit tests for `RealtimeHub` (subscriptions, auth gating, per-user/per-channel limits, backpressure disconnect), Redis ticket store, and integration tests for `/realtime/ticket` + `/realtime/ws`.
