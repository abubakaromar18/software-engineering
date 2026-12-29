defmodule ActorChat.Stash do
  @moduledoc """
  Keeps a copy of each room's state outside the room process.

  A Room writes its state here after every change and reads it back in
  `init/1`, so when a room crashes and its supervisor restarts it, history
  and membership are restored instead of lost.

  This process does nothing but own the ETS table: an ETS table dies with
  its owner, so the owner must be a process that has no reason to crash.
  The table is `:public` so rooms write to it directly, without funnelling
  every write through this one process.
  """
  use GenServer

  @table __MODULE__

  def start_link(_opts), do: GenServer.start_link(__MODULE__, nil, name: __MODULE__)

  @doc "Stores the state of `room`, replacing any previous copy."
  @spec put(String.t(), map()) :: :ok
  def put(room, state) do
    :ets.insert(@table, {room, state})
    :ok
  end

  @doc "Returns the stored state of `room`, or `nil` if there is none."
  @spec get(String.t()) :: map() | nil
  def get(room) do
    case :ets.lookup(@table, room) do
      [{^room, state}] -> state
      [] -> nil
    end
  end

  @doc "Forgets `room`, used when a room shuts down on purpose."
  @spec delete(String.t()) :: :ok
  def delete(room) do
    :ets.delete(@table, room)
    :ok
  end

  @impl true
  def init(nil) do
    :ets.new(@table, [:named_table, :public, :set, read_concurrency: true])
    {:ok, nil}
  end
end
