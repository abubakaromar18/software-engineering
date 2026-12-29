defmodule ActorChat.Rooms do
  @moduledoc """
  Public API for chat rooms. Callers never hold a room pid: they address
  rooms by name through `ActorChat.RoomRegistry`, so a restarted room (with
  a new pid) is found transparently.
  """

  alias ActorChat.{Room, RoomRegistry, RoomSupervisor}

  @room_name ~r/\A[a-z0-9_-]{1,32}\z/
  # A call that races a room restart may find no process registered; retry
  # briefly while the supervisor brings it back. Only :noproc is retried: a
  # room that dies *during* a call may already have applied it, so retrying
  # a post could duplicate it. Those callers get the exit (at-most-once).
  @retries 5
  @retry_delay_ms 20

  @type error :: {:error, atom()}

  @doc "Joins the calling process (or `pid`) to `room` as `nick`, starting the room if needed."
  @spec join(String.t(), String.t(), pid()) :: {:ok, [ActorChat.Message.t()]} | error()
  def join(room, nick, pid \\ self()) do
    with :ok <- validate_name(room),
         {:ok, _pid} <- ensure_started(room) do
      call(room, {:join, pid, nick})
    end
  end

  @doc "Removes `pid` from `room`."
  @spec leave(String.t(), pid()) :: :ok | error()
  def leave(room, pid \\ self()), do: call(room, {:leave, pid})

  @doc "Posts `text` to `room` on behalf of member `pid`."
  @spec post(String.t(), String.t(), pid()) :: {:ok, ActorChat.Message.t()} | error()
  def post(room, text, pid \\ self()), do: call(room, {:post, pid, text})

  @doc "The room's recent messages, oldest first."
  @spec history(String.t()) :: [ActorChat.Message.t()] | error()
  def history(room), do: call(room, :history)

  @doc "Sorted nicks of the room's members."
  @spec members(String.t()) :: [String.t()] | error()
  def members(room), do: call(room, :members)

  @doc "Sorted names of the rooms currently running."
  @spec list() :: [String.t()]
  def list do
    RoomRegistry
    |> Registry.select([{{:"$1", :_, :_}, [], [:"$1"]}])
    |> Enum.sort()
  end

  @doc "The pid of `room`, or `nil` if it is not running."
  @spec whereis(String.t()) :: pid() | nil
  def whereis(room) do
    case Registry.lookup(RoomRegistry, room) do
      [{pid, _}] -> pid
      [] -> nil
    end
  end

  @doc "Starts `room` under the room supervisor unless it is already running."
  @spec ensure_started(String.t(), keyword()) :: {:ok, pid()} | error()
  def ensure_started(room, overrides \\ []) do
    opts = Keyword.merge(defaults(), overrides) |> Keyword.put(:name, room)

    case DynamicSupervisor.start_child(RoomSupervisor, {Room, opts}) do
      {:ok, pid} -> {:ok, pid}
      {:error, {:already_started, pid}} -> {:ok, pid}
      {:error, reason} -> {:error, reason}
    end
  end

  @doc "Checks a room name: 1-32 chars of lowercase letters, digits, `_` or `-`."
  @spec validate_name(String.t()) :: :ok | {:error, :invalid_room_name}
  def validate_name(room) when is_binary(room) do
    if Regex.match?(@room_name, room), do: :ok, else: {:error, :invalid_room_name}
  end

  def validate_name(_), do: {:error, :invalid_room_name}

  defp defaults do
    env = Application.get_all_env(:actor_chat)
    Keyword.take(env, [:history_limit, :idle_timeout, :max_message_length])
  end

  defp call(room, request, attempt \\ 1) do
    GenServer.call(Room.via(room), request)
  catch
    :exit, {:noproc, _} when attempt < @retries ->
      Process.sleep(@retry_delay_ms)
      call(room, request, attempt + 1)

    :exit, {:noproc, _} ->
      {:error, :no_such_room}
  end
end
