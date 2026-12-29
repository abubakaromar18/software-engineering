# 067 · Actor Model Chat (Elixir)

A **multi-room chat server built on OTP**. Every chat room is a `GenServer`,
every TCP connection is a `GenServer`, and a **supervision tree** restarts
whatever crashes. Kill a room process in the middle of a conversation and it
comes back within milliseconds with its history and member list intact:
the connected clients never notice and never have to re-join.

There are no external dependencies: Elixir/OTP standard library only.

## What it shows

| Concept | Where |
| --- | --- |
| **Actor model**: state owned by one process, changed only by messages, no locks | `ActorChat.Room`, `ActorChat.Session` |
| **Supervision trees** and restart strategies (`rest_for_one`, `one_for_one`) | `ActorChat.Application` |
| **Restart types**: `:transient` rooms, `:temporary` sessions | `Room`, `Session` |
| **Crash recovery** via state kept outside the crashing process (ETS stash) | `ActorChat.Stash`, `Room.init/1` |
| **Process monitors** for automatic cleanup of dead clients | `Room.handle_info({:DOWN, ...})` |
| **Name registries** for location transparency and unique nicks | `RoomRegistry`, `NickRegistry` |
| **Dynamic supervisors**: rooms started on demand | `Rooms.ensure_started/2` |
| **Back-pressure** with `active: :once` sockets | `ActorChat.Session` |
| **Idle shutdown** with GenServer timeouts | `Room.reply_state/1` |
| **Functional core, imperative shell**: pure protocol parsing/encoding | `ActorChat.Protocol`, `ActorChat.Message` |

## Architecture

```mermaid
graph TD
  S[ActorChat.Supervisor<br/>rest_for_one] --> ST[Stash<br/>ETS owner]
  S --> RR[RoomRegistry]
  S --> NR[NickRegistry]
  S --> RS[RoomSupervisor<br/>DynamicSupervisor]
  S --> SS[SessionSupervisor<br/>DynamicSupervisor]
  S --> L[Listener<br/>+ acceptor]
  RS --> R1[Room lobby]
  RS --> R2[Room dev]
  SS --> C1[Session ada]
  SS --> C2[Session bob]
  L -. starts .-> C1
  C1 -- "call {:post, ...}" --> R1
  R1 -- "send {:chat_event, ...}" --> C1
  R1 -- "send {:chat_event, ...}" --> C2
  R1 -. "put/get state" .-> ST
  R1 -. "monitors" .-> C1
```

Message flow for `/msg lobby hi`:

```
client ──tcp──▶ Session ──GenServer.call──▶ Room "lobby"
                                              │ validate, append history
                                              │ Stash.put(state)
                                              ├──send──▶ Session ada ──tcp──▶ client
                                              └──send──▶ Session bob ──tcp──▶ client
```

## Design decisions and trade-offs

**One process per room, one per connection.** Each room serialises its own
traffic, so there is no shared mutable state and no locking; independent
rooms run in parallel on all cores. The cost: a single very busy room is
bounded by one process's throughput. Sharding a hot room would need a
different design (for example `:pg` groups and a fan-out tree).

**Crash recovery through a stash.** A restarted GenServer normally starts
from scratch. Here each room copies its state (pids, nicks, history; never
monitor refs, which mean nothing to the next process) into an ETS table
owned by `ActorChat.Stash`, a process that does nothing else and so has no
reason to crash. `Room.init/1` reads it back and re-monitors the members.
A member that died during the outage produces an immediate `:DOWN` with
`:noproc` and is cleaned up.
*Trade-off:* if the bug is *in the state* (a "poison" value), restoring it
reproduces the crash. That risk is limited by storing only validated data
(`Message.new/5` runs before anything is stored), and if a room keeps
crashing, the supervisor's restart budget eventually gives up.

**`rest_for_one` at the top.** Children are ordered by dependency. If the
Stash or a Registry dies, everything started after it restarts too, so no
room is left pointing at a dead ETS table or registry.

**A bigger restart budget for rooms.** A `DynamicSupervisor` counts restarts
*across all its children*. With the OTP default (3 in 5s), a few unrelated
rooms crashing together would take down every room. `room_max_restarts`
is configurable (default 50 per 5s); the test suite checks a burst of 10
simultaneous crashes is absorbed.

**`:transient` rooms, `:temporary` sessions.** A room that crashes is
restarted; one that stops normally after its idle timeout stays stopped and
deletes its stash entry. A crashed session is not restarted, because the
socket is gone and the client must reconnect anyway; rooms drop it through
their monitors.

**Address by name, not pid.** Callers go through `ActorChat.Rooms`, which
looks rooms up in a `Registry`, so a restarted room (new pid) is found
transparently. A call that races a restart and finds no process (`:noproc`)
is retried briefly. A room that dies *while* handling a call is **not**
retried: it may already have applied the request, and retrying a post could
duplicate it, so delivery is at-most-once.

**Back-pressure.** Sockets run in `active: :once` mode, so a flooding
client cannot fill its session's mailbox faster than it is drained. Lines
are capped at 2 KiB by the socket buffer and messages at 500 characters.

**Ordering.** Each room delivers events to each member in the order it
processed them (Erlang guarantees ordering between a pair of processes).
A joining client sees `OK joined` before its own `JOIN` broadcast, because
the call's reply is handled before the queued event.

**Not included on purpose:** persistence across node restarts, auth, and
distribution across nodes. The stash is in-memory and per node.

## Protocol

Plain text, one line per command, so `nc` or `telnet` is a client.

| Client sends | Server replies |
| --- | --- |
| `/nick NAME` | `OK nick NAME` or `ERR nick_taken` / `ERR invalid_nick` |
| `/join ROOM` | `HIST ...` lines, `OK joined ROOM`, then `JOIN ROOM NAME` |
| `/msg ROOM TEXT` | `MSG ROOM NAME TEXT` to every member, sender included |
| `/leave ROOM` | `OK left ROOM`; others get `LEFT ROOM NAME` |
| `/who ROOM` | `WHO ROOM a,b` |
| `/rooms` | `ROOMS lobby,dev` |
| `/help`, `/quit` | `OK ...` |

Room names: 1–32 characters of `a-z 0-9 _ -`. Nicks: 1–16 of `A-Z a-z 0-9 _`.

## Build, run, test

Requires Elixir ≥ 1.14 (tested with Elixir 1.14 on OTP 25).

```sh
mix test            # 28 tests + 2 doctests
make check          # format check, warnings-as-errors compile, tests
mix run --no-halt   # server on 127.0.0.1:4040
```

Settings live in `config/config.exs` (port, history size, idle timeout,
message length, restart budget). The listener binds to `127.0.0.1` only.

## Example session

Two clients (`nc localhost 4040`):

```
ada> /nick ada
OK nick ada
ada> /join lobby
OK joined lobby
JOIN lobby ada
ada> /msg lobby hello, anyone here?
MSG lobby ada hello, anyone here?

bob> /nick bob
OK nick bob
bob> /join lobby
HIST lobby ada hello, anyone here?
OK joined lobby
JOIN lobby bob
bob> /msg lobby hi ada
MSG lobby bob hi ada
bob> /who lobby
WHO lobby ada,bob
```

Crash recovery from `iex -S mix`:

```elixir
iex> {:ok, _} = ActorChat.Rooms.join("lobby", "ada")
iex> {:ok, _} = ActorChat.Rooms.post("lobby", "before")
iex> old = ActorChat.Rooms.whereis("lobby")
iex> Process.exit(old, :kill)
iex> ActorChat.Rooms.whereis("lobby") == old
false
iex> ActorChat.Rooms.history("lobby") |> Enum.map(& &1.text)
["before"]
iex> ActorChat.Rooms.post("lobby", "after")   # still a member, no re-join
{:ok, %ActorChat.Message{id: 2, text: "after", ...}}
iex> flush()
{:chat_event, "lobby", {:message, %ActorChat.Message{text: "before", ...}}}
{:chat_event, "lobby", {:message, %ActorChat.Message{text: "after", ...}}}
```

## Tests

| File | Covers |
| --- | --- |
| `protocol_test.exs`, `message_test.exs` | parsing, encoding, validation (pure, plus doctests) |
| `room_test.exs` | join/leave/post, broadcast, bounded history, monitors, idle shutdown |
| `supervision_test.exs` | killed rooms restore state, members dying during an outage, isolation between rooms, restart races, crash bursts |
| `session_test.exs` | end-to-end over real localhost TCP: chat, history, unique nicks, errors, disconnects, a room crashing under a connected client |

Tests are `async` where they touch only their own uniquely named rooms;
socket tests start their own listener on an ephemeral port.

## Possible extensions

- Distribute rooms across nodes with `:pg` or Horde, and replicate the stash.
- Persist history to disk (DETS or Postgres) so it survives node restarts.
- Per-session rate limiting (token bucket in the session process).
- A Phoenix Channels or WebSocket front end over the same `Rooms` API.
- Property-based tests (StreamData) for the protocol parser.
