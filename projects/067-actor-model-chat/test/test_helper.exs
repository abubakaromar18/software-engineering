ExUnit.start()

defmodule ActorChat.TestHelpers do
  @moduledoc false

  @doc "A room name unique to this test run, so async tests never collide."
  def unique_room(prefix \\ "room"), do: "#{prefix}-#{System.unique_integer([:positive])}"

  @doc "Polls `fun` until it returns a truthy value, or fails after `timeout` ms."
  def eventually(fun, timeout \\ 1_000) do
    deadline = System.monotonic_time(:millisecond) + timeout
    do_eventually(fun, deadline)
  end

  defp do_eventually(fun, deadline) do
    case fun.() do
      result when result not in [nil, false] ->
        result

      _ ->
        if System.monotonic_time(:millisecond) > deadline do
          ExUnit.Assertions.flunk("condition not met in time")
        else
          Process.sleep(10)
          do_eventually(fun, deadline)
        end
    end
  end

  @doc "Spawns a process that joins `room` and forwards its chat events to the caller."
  def spawn_member(room, nick) do
    parent = self()

    pid =
      spawn(fn ->
        {:ok, _} = ActorChat.Rooms.join(room, nick)
        send(parent, {:member_ready, self()})
        relay(parent)
      end)

    receive do
      {:member_ready, ^pid} -> pid
    after
      1_000 -> ExUnit.Assertions.flunk("member did not join")
    end
  end

  defp relay(parent) do
    receive do
      {:chat_event, _, _} = event ->
        send(parent, {:relayed, self(), event})
        relay(parent)
    end
  end
end
