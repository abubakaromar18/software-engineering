defmodule ActorChat.Session do
  @moduledoc """
  One TCP client, as one process.

  The session owns the socket, translates protocol lines into
  `ActorChat.Rooms` calls, and forwards room events back to the client.
  Its nickname is registered in `ActorChat.NickRegistry`, which enforces
  uniqueness and frees the name automatically when the process exits.

  The socket runs in `active: :once` mode: the VM delivers one line as a
  message, then waits until the session asks for the next. This gives
  back-pressure, since a client that floods the server cannot fill the
  session's mailbox faster than it is processed.

  Sessions are `:temporary`: a crashed connection is not restarted (the
  client would have to reconnect anyway), and rooms drop it via their
  monitors.
  """
  use GenServer, restart: :temporary

  alias ActorChat.{NickRegistry, Protocol, Rooms}

  def start_link(socket), do: GenServer.start_link(__MODULE__, socket)

  @doc "Called by the acceptor after handing socket ownership to `pid`."
  def activate(pid), do: GenServer.cast(pid, :activate)

  @impl true
  def init(socket), do: {:ok, %{socket: socket, nick: nil, rooms: MapSet.new()}}

  @impl true
  def handle_cast(:activate, state) do
    send_line(state, Protocol.ok("welcome; " <> Protocol.help()))
    {:noreply, next_line(state)}
  end

  @impl true
  def handle_info({:tcp, _socket, line}, state) do
    case Protocol.parse(line) do
      {:ok, :quit} ->
        send_line(state, Protocol.ok("bye"))
        {:stop, :normal, state}

      {:ok, command} ->
        {:noreply, command |> handle_command(state) |> next_line()}

      {:error, :empty_line} ->
        {:noreply, next_line(state)}

      {:error, reason} ->
        send_line(state, Protocol.error(reason))
        {:noreply, next_line(state)}
    end
  end

  def handle_info({:chat_event, room, event}, state) do
    send_line(state, Protocol.event(room, event))
    {:noreply, state}
  end

  def handle_info({:tcp_closed, _socket}, state), do: {:stop, :normal, state}
  def handle_info({:tcp_error, _socket, reason}, state), do: {:stop, {:shutdown, reason}, state}

  # --- Commands -----------------------------------------------------------

  defp handle_command({:nick, nick}, state) do
    case Registry.register(NickRegistry, nick, nil) do
      {:ok, _} ->
        if state.nick, do: Registry.unregister(NickRegistry, state.nick)
        # Re-joining updates the nick shown in rooms we are already in.
        Enum.each(state.rooms, &Rooms.join(&1, nick))
        send_line(state, Protocol.ok("nick " <> nick))
        %{state | nick: nick}

      {:error, {:already_registered, pid}} when pid == self() ->
        send_line(state, Protocol.ok("nick " <> nick))
        state

      {:error, {:already_registered, _}} ->
        send_line(state, Protocol.error(:nick_taken))
        state
    end
  end

  defp handle_command({:join, _room}, %{nick: nil} = state) do
    send_line(state, Protocol.error(:set_nick_first))
    state
  end

  defp handle_command({:join, room}, state) do
    case Rooms.join(room, state.nick) do
      {:ok, history} ->
        Enum.each(history, &send_line(state, Protocol.history(&1)))
        send_line(state, Protocol.ok("joined " <> room))
        %{state | rooms: MapSet.put(state.rooms, room)}

      {:error, reason} ->
        send_line(state, Protocol.error(reason))
        state
    end
  end

  defp handle_command({:leave, room}, state) do
    reply_result(state, Rooms.leave(room), "left " <> room)
    %{state | rooms: MapSet.delete(state.rooms, room)}
  end

  defp handle_command({:msg, room, text}, state) do
    # Success is acknowledged by the room's MSG broadcast, which we receive
    # as a member, so only errors get an explicit reply.
    case Rooms.post(room, text) do
      {:ok, _message} -> :ok
      {:error, reason} -> send_line(state, Protocol.error(reason))
    end

    state
  end

  defp handle_command({:who, room}, state) do
    case Rooms.members(room) do
      {:error, reason} -> send_line(state, Protocol.error(reason))
      nicks -> send_line(state, Protocol.who(room, nicks))
    end

    state
  end

  defp handle_command(:rooms, state) do
    send_line(state, Protocol.rooms(Rooms.list()))
    state
  end

  defp handle_command(:help, state) do
    send_line(state, Protocol.ok(Protocol.help()))
    state
  end

  # --- Socket helpers -----------------------------------------------------

  defp reply_result(state, :ok, detail), do: send_line(state, Protocol.ok(detail))
  defp reply_result(state, {:error, reason}, _), do: send_line(state, Protocol.error(reason))

  defp next_line(state) do
    :inet.setopts(state.socket, active: :once)
    state
  end

  # A failed send means the client is gone; :tcp_closed will stop us.
  defp send_line(state, iodata), do: :gen_tcp.send(state.socket, iodata)
end
