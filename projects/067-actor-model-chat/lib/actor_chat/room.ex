defmodule ActorChat.Room do
  @moduledoc """
  One chat room, as one process.

  The room owns its member list and recent history; nobody else touches
  them, so there are no locks. Clients interact only by sending messages
  (`GenServer.call/2`), and the room pushes events back with plain `send/2`:

      {:chat_event, room, {:joined, nick}}
      {:chat_event, room, {:left, nick}}
      {:chat_event, room, {:message, %ActorChat.Message{}}}

  Members are *monitored*, so a client that dies is removed without having
  to say goodbye. After every change the state is copied to
  `ActorChat.Stash`; on restart `init/1` reads it back and re-monitors the
  members, so a crash is invisible to clients apart from a short pause.

  The child spec uses `restart: :transient`: a crash is restarted, but a
  room that stops normally (idle and empty) stays stopped.
  """
  use GenServer, restart: :transient

  alias ActorChat.{Message, Stash}

  @type event :: {:joined, String.t()} | {:left, String.t()} | {:message, Message.t()}

  def start_link(opts) do
    name = Keyword.fetch!(opts, :name)
    GenServer.start_link(__MODULE__, opts, name: via(name))
  end

  @doc "The Registry name under which the room `name` is registered."
  def via(name), do: {:via, Registry, {ActorChat.RoomRegistry, name}}

  def child_spec(opts) do
    %{super(opts) | id: {__MODULE__, Keyword.fetch!(opts, :name)}}
  end

  # --- Server -------------------------------------------------------------

  @impl true
  def init(opts) do
    name = Keyword.fetch!(opts, :name)
    saved = Stash.get(name) || %{members: %{}, history: [], next_id: 1}

    state = %{
      name: name,
      history_limit: Keyword.fetch!(opts, :history_limit),
      idle_timeout: Keyword.fetch!(opts, :idle_timeout),
      max_message_length: Keyword.fetch!(opts, :max_message_length),
      # Monitors are per process, so they are re-established after a restart.
      # A member that died meanwhile produces an immediate :DOWN (:noproc).
      members: Map.new(saved.members, fn {pid, nick} -> {pid, member(pid, nick)} end),
      history: saved.history,
      next_id: saved.next_id
    }

    {state, timeout} = reply_state(state)
    {:ok, state, timeout}
  end

  @impl true
  def handle_call({:join, pid, nick}, _from, state) do
    state =
      case state.members do
        %{^pid => existing} -> put_in(state.members[pid], %{existing | nick: nick})
        _ -> put_in(state.members[pid], member(pid, nick))
      end

    broadcast(state, {:joined, nick})
    reply({:ok, Enum.reverse(state.history)}, persist(state))
  end

  def handle_call({:leave, pid}, _from, state) do
    case Map.pop(state.members, pid) do
      {nil, _} ->
        reply({:error, :not_member}, state)

      {%{ref: ref, nick: nick}, members} ->
        Process.demonitor(ref, [:flush])
        state = persist(%{state | members: members})
        broadcast(state, {:left, nick})
        reply(:ok, state)
    end
  end

  def handle_call({:post, pid, text}, _from, state) do
    with %{nick: nick} <- Map.get(state.members, pid, {:error, :not_member}),
         {:ok, msg} <-
           Message.new(state.next_id, state.name, nick, text, state.max_message_length) do
      history = Enum.take([msg | state.history], state.history_limit)
      state = persist(%{state | history: history, next_id: state.next_id + 1})
      broadcast(state, {:message, msg})
      reply({:ok, msg}, state)
    else
      {:error, reason} -> reply({:error, reason}, state)
    end
  end

  def handle_call(:history, _from, state), do: reply(Enum.reverse(state.history), state)

  def handle_call(:members, _from, state) do
    reply(state.members |> Map.values() |> Enum.map(& &1.nick) |> Enum.sort(), state)
  end

  @impl true
  def handle_info({:DOWN, ref, :process, pid, _reason}, state) do
    case state.members do
      %{^pid => %{ref: ^ref, nick: nick}} ->
        state = persist(%{state | members: Map.delete(state.members, pid)})
        broadcast(state, {:left, nick})
        noreply(state)

      _ ->
        noreply(state)
    end
  end

  # Fired by the GenServer timeout set while the room is empty.
  def handle_info(:timeout, %{members: members} = state) when map_size(members) == 0 do
    Stash.delete(state.name)
    {:stop, :normal, state}
  end

  def handle_info(:timeout, state), do: noreply(state)

  # --- Helpers ------------------------------------------------------------

  defp member(pid, nick), do: %{nick: nick, ref: Process.monitor(pid)}

  defp broadcast(state, event) do
    for pid <- Map.keys(state.members), do: send(pid, {:chat_event, state.name, event})
    :ok
  end

  # Only plain data goes to the stash: pids and nicks, never monitor refs,
  # which mean nothing to the next incarnation of the room.
  defp persist(state) do
    Stash.put(state.name, %{
      members: Map.new(state.members, fn {pid, %{nick: nick}} -> {pid, nick} end),
      history: state.history,
      next_id: state.next_id
    })

    state
  end

  # An empty room arms its idle timer on every reply; any traffic resets it.
  defp reply_state(%{members: m} = state) when map_size(m) == 0, do: {state, state.idle_timeout}
  defp reply_state(state), do: {state, :infinity}

  defp reply(value, state) do
    {state, timeout} = reply_state(state)
    {:reply, value, state, timeout}
  end

  defp noreply(state) do
    {state, timeout} = reply_state(state)
    {:noreply, state, timeout}
  end
end
